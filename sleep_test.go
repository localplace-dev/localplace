package main

import (
	"net/http"
	"testing"
	"time"
)

const sleepLog = `2026-12-21 14:00:00 -0500 Sleep               	Entering Sleep state due to 'Clamshell Sleep':TCPKeepAlive=active Using Batt (Charge:41%) 60 secs
2026-12-21 14:01:00 -0500 Wake                	Wake from Deep Idle [CDNVA] : due to lid
2026-12-21 15:29:36 -0500 Sleep               	Entering Sleep state due to 'Clamshell Sleep':TCPKeepAlive=active Using Batt (Charge:39%) 236 secs
2026-12-21 15:29:37 -0500 Wake Requests       	[process=dasd request=SleepService deltaSecs=1071]
2026-12-21 15:33:32 -0500 DarkWake            	DarkWake from Deep Idle [CDNP] : due to wifibt Using BATT (Charge:39%) 45 secs
2026-12-21 15:33:32 -0500 WakeDetails         	DriverReason:smc.sysState.Wake
2026-12-21 15:34:17 -0500 Sleep               	Entering Sleep state due to 'Maintenance Sleep':TCPKeepAlive=active Using Batt (Charge:39%) 226 secs
`

func TestSleepLog(t *testing.T) {
	if s, awake := parseSleepLog(sleepLog); awake || !s.From.IsZero() {
		t.Fatalf("still asleep, and a one-minute nap isn't worth a note: %v %v", s, awake)
	}
	s, awake := parseSleepLog(sleepLog + "2026-12-22 09:31:32 -0500 Wake                \tWake from Deep Idle [CDNVA] : due to lid\n")
	if !awake || s.From.Format("Jan 2 15:04") != "Dec 21 15:29" || s.To.Format("Jan 2 15:04") != "Dec 22 09:31" {
		t.Fatalf("background wakes should not split it: %v %v", s, awake)
	}
}

func TestBattery(t *testing.T) {
	l, b, p := parseBattery("Now drawing from 'Battery Power'\n -InternalBattery-0 (id=23134307)\t30%; discharging; 2:48 remaining present: true")
	if !l || !b || p != 30 {
		t.Fatal(l, b, p)
	}
	if l, b, _ := parseBattery("Now drawing from 'AC Power'\n -InternalBattery-0 (id=1)\t100%; charged; 0:00 remaining present: true"); !l || b {
		t.Fatal("plugged in", l, b)
	}
	if l, _, _ := parseBattery("Now drawing from 'AC Power'"); l {
		t.Fatal("a desktop has no lid")
	}
}

// The note shows after a sleep, goes when dismissed, and stays gone.
func TestSleepNote(t *testing.T) {
	_, cl, base := runCenter(t)
	now := time.Now()
	set := func(s sleepSpan) { power.Lock(); power.slept = s; power.Unlock() }
	t.Cleanup(func() { set(sleepSpan{}) })
	set(sleepSpan{now.Add(-3 * time.Hour), now.Add(-time.Hour)})
	if powerNow(now).SleptTo == 0 {
		t.Fatal("no note after a sleep")
	}
	if powerNow(now.Add(sleepNoteFor)).SleptTo != 0 {
		t.Fatal("an old sleep is still shown")
	}
	if r, _ := post(t, cl, base+"/api/sleep-seen", map[string]any{}, nil); r.StatusCode != http.StatusOK {
		t.Fatal(r.Status)
	}
	if powerNow(now).SleptTo != 0 {
		t.Fatal("dismissed, but still shown")
	}
	set(sleepSpan{now.Add(-30 * time.Minute), now.Add(-time.Minute)})
	if powerNow(now).SleptTo == 0 {
		t.Fatal("a new sleep should show again")
	}
}
