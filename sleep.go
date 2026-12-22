package main

// While this computer sleeps, phones can't reach its apps. The Phone tab says
// so before it happens (a laptop's lid) and after (how long it was asleep).
//
// On a Mac the times come from the system's own sleep log, which tells a real
// wake from the short background ones a sleeping Mac makes every few minutes.
// Elsewhere they come from the gap in this program's own clock.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	sleepTick    = 5 * time.Second
	sleepGap     = 30 * time.Second // a tick this late means it slept
	sleepWorth   = 5 * time.Minute  // shorter sleeps aren't mentioned
	sleepNoteFor = 12 * time.Hour   // after waking, how long the note stays
)

// sleepSpan is one stretch asleep.
type sleepSpan struct{ From, To time.Time }

// powerInfo is what the Phone tab says about this computer sleeping.
type powerInfo struct {
	Laptop    bool  `json:"laptop"`    // has a lid to close (Macs only)
	OnBattery bool  `json:"onBattery"` // not plugged in
	Percent   int   `json:"percent"`
	SleptFrom int64 `json:"sleptFrom"` // Unix ms, 0 when there's nothing to say
	SleptTo   int64 `json:"sleptTo"`
}

var power struct {
	sync.Mutex
	laptop, onBattery bool
	percent           int
	slept             sleepSpan
}

func powerNow(now time.Time) powerInfo {
	power.Lock()
	defer power.Unlock()
	p := powerInfo{Laptop: power.laptop, OnBattery: power.onBattery, Percent: power.percent}
	s := power.slept
	if s.To.Sub(s.From) >= sleepWorth && now.Sub(s.To) < sleepNoteFor && s.To.UnixMilli() > sleepSeen() {
		p.SleptFrom, p.SleptTo = s.From.UnixMilli(), s.To.UnixMilli()
	}
	return p
}

// The note you dismissed last, by when that sleep ended.
func sleepSeenPath() string { return filepath.Join(configDir(), "sleep-seen.json") }

func sleepSeen() (ms int64) {
	if b, err := os.ReadFile(sleepSeenPath()); err == nil {
		json.Unmarshal(b, &ms)
	}
	return ms
}

// dismissSleep hides the note about the last sleep, for good.
func dismissSleep() error {
	power.Lock()
	to := power.slept.To
	power.Unlock()
	if to.IsZero() {
		return nil
	}
	os.MkdirAll(configDir(), 0o700)
	return os.WriteFile(sleepSeenPath(), []byte(strconv.FormatInt(to.UnixMilli(), 10)), 0o600)
}

// watchSleep keeps power up to date until quit closes.
func watchSleep(quit <-chan struct{}) {
	mac := runtime.GOOS == "darwin"
	unread := mac // sleep not looked up in the log yet, including any before this started
	var lastRead, lastBatt time.Time
	// Round(0) drops the monotonic clock, which stops while a Mac sleeps.
	prev := time.Now().Round(0)
	t := time.NewTicker(sleepTick)
	defer t.Stop()
	for {
		now := time.Now().Round(0)
		if now.Sub(prev) > sleepGap {
			if mac {
				unread, lastRead, lastBatt = true, time.Time{}, time.Time{}
			} else {
				setSlept(sleepSpan{prev, now})
			}
		}
		if mac && now.Sub(lastBatt) >= time.Minute {
			lastBatt = now
			if out, err := runQuiet("", 5*time.Second, "pmset", "-g", "batt"); err == nil {
				l, b, p := parseBattery(out)
				power.Lock()
				power.laptop, power.onBattery, power.percent = l, b, p
				power.Unlock()
			}
		}
		// Reading the log takes a couple of seconds of work, so not while the
		// lid is shut (a background wake), and not on every tick.
		if unread && now.Sub(lastRead) >= 30*time.Second && !lidShut() {
			lastRead = now
			if out, err := runQuiet("", 20*time.Second, "pmset", "-g", "log"); err == nil {
				s, awake := parseSleepLog(out)
				setSlept(s)
				unread = !awake
			}
		}
		// After the work above, so a slow command isn't taken for sleep.
		prev = time.Now().Round(0)
		select {
		case <-quit:
			return
		case <-t.C:
		}
	}
}

func setSlept(s sleepSpan) {
	if s.To.Sub(s.From) < sleepWorth {
		return
	}
	power.Lock()
	power.slept = s
	power.Unlock()
}

func lidShut() bool {
	out, err := runQuiet("", 5*time.Second, "ioreg", "-r", "-k", "AppleClamshellState", "-d", "1")
	return err == nil && regexp.MustCompile(`"AppleClamshellState" = Yes`).MatchString(out)
}

var batteryRe = regexp.MustCompile(`-InternalBattery-\d+[^\n]*?(\d+)%`)

// parseBattery reads "pmset -g batt". Only laptops have an internal battery.
func parseBattery(out string) (laptop, onBattery bool, percent int) {
	m := batteryRe.FindStringSubmatch(out)
	if m == nil {
		return false, false, 0
	}
	percent, _ = strconv.Atoi(m[1])
	return true, strings.Contains(out, "'Battery Power'"), percent
}

var sleepLineRe = regexp.MustCompile(`^(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d [+-]\d{4}) (Sleep|Wake|DarkWake)\s*\t(.*)`)

// parseSleepLog reads "pmset -g log": the last stretch asleep worth
// mentioning, from first falling asleep to the next full wake. DarkWakes in
// between are the Mac's background wakes, with the screen off, so they don't
// end it. awake is false when the log ends without a full wake.
func parseSleepLog(out string) (last sleepSpan, awake bool) {
	var from time.Time
	awake = true
	for _, line := range strings.Split(out, "\n") {
		m := sleepLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		at, err := time.Parse("2006-01-02 15:04:05 -0700", m[1])
		if err != nil {
			continue
		}
		switch {
		case m[2] == "Sleep" && strings.HasPrefix(m[3], "Entering Sleep"):
			if from.IsZero() {
				from = at
			}
			awake = false
		case m[2] == "Wake":
			if !from.IsZero() && at.Sub(from) >= sleepWorth {
				last = sleepSpan{from, at}
			}
			from, awake = time.Time{}, true
		}
	}
	return last, awake
}
