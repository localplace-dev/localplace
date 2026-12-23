package main

// The phone switch: which apps you've turned on for your phone in the
// localplace app. Kept in phone-on.json so they come back on by themselves
// when the app starts again (after a restart, or at login). Quitting the app
// stops sharing but leaves the switches as they were; only turning one off
// does that.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
)

var phoneOnMu sync.Mutex

func phoneOnPath() string { return filepath.Join(configDir(), "phone-on.json") }

type phoneOnFile struct {
	Ports []int `json:"ports"`
	Home  bool  `json:"home,omitempty"` // the phone's own page (phonehome.go)
}

// phoneOnPorts are the apps whose switch is on, by port.
func phoneOnPorts() []int {
	phoneOnMu.Lock()
	defer phoneOnMu.Unlock()
	return readPhoneOn()
}

func readPhoneOn() []int { return loadPhoneOn().Ports }

func loadPhoneOn() phoneOnFile {
	var f phoneOnFile
	if b, err := os.ReadFile(phoneOnPath()); err == nil {
		json.Unmarshal(b, &f)
	}
	return f
}

// setPhoneOn flips one app's switch.
func setPhoneOn(port int, on bool) {
	phoneOnMu.Lock()
	defer phoneOnMu.Unlock()
	keep, f := []int{}, loadPhoneOn()
	for _, p := range f.Ports {
		if p != port {
			keep = append(keep, p)
		}
	}
	if on {
		keep = append(keep, port)
	}
	sort.Ints(keep)
	f.Ports = keep
	savePhoneOn(f)
}

// phoneApp is one app with a phone switch: on now, on before, or shown on a
// phone at some point (it has a saved share).
type phoneApp struct {
	Port    int    `json:"port"`
	Target  string `json:"target"`
	On      bool   `json:"on"`
	AppUp   bool   `json:"appUp"`
	Devices int    `json:"devices"` // phones paired to it
}

// phoneApps lists the apps you've shown on a phone (saved shares on this
// computer's ports) plus any switched on, for the menu bar and the app.
// Apps on other computers are left out: their switch is the share itself.
func (c *center) phoneApps() []phoneApp {
	byPort := map[int]*phoneApp{}
	add := func(port int) *phoneApp {
		if byPort[port] == nil {
			byPort[port] = &phoneApp{Port: port, Target: "localhost:" + strconv.Itoa(port)}
		}
		return byPort[port]
	}
	for _, st := range savedShares() {
		t, err := parseTarget(st.Target)
		if err != nil || !t.local() {
			continue
		}
		a := add(t.port)
		a.Devices += len(st.Devices)
	}
	for _, p := range phoneOnPorts() {
		add(p)
	}
	c.mu.Lock()
	for p := range c.shares {
		add(p).On = true
	}
	c.mu.Unlock()
	out := make([]phoneApp, 0, len(byPort))
	for _, a := range byPort {
		if t, err := parseTarget(strconv.Itoa(a.Port)); err == nil {
			a.AppUp = t.up()
		}
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}

// switchPhone is the switch itself: on starts sharing the app and keeps it
// on across restarts; off stops it and keeps it off.
func (c *center) switchPhone(port int, on bool) error {
	if on {
		if err := c.start(port); err != nil {
			return err
		}
	} else {
		c.stop(port)
	}
	setPhoneOn(port, on)
	return nil
}

// restorePhones turns back on every app whose switch was on. An app that
// isn't running yet is shared anyway: the phone shows "starting" until it is.
func (c *center) restorePhones() {
	for _, p := range phoneOnPorts() {
		if err := c.start(p); err != nil {
			warn("could not turn localhost:%d back on for your phone: %v", p, err)
		}
	}
	if phoneHomeOn() { // after the apps, so they keep their usual ports
		if err := c.startPhoneHome(); err != nil {
			warn("could not turn your phone's page back on: %v", err)
		}
	}
}
