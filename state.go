package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"
)

// state is what localplace remembers about one share: the pairing secret
// (the ?pp= in the QR link), the port, and every paired device. Devices hold
// their own credential, so the pairing secret can change without kicking them
// out, and one device can be forgotten without touching the others.
type state struct {
	path string // "" when not saved (--fresh)
	mu   sync.Mutex

	Target  string    `json:"target"`
	Port    int       `json:"port"`
	Pairing string    `json:"pairing"`
	Paired  time.Time `json:"pairing_issued"`
	Devices []*device `json:"devices"`

	// Extra holds settings that localplace Pro keeps per share.
	Extra map[string]string `json:"extra,omitempty"`
}

type device struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	IP       string    `json:"ip"`
	Relay    bool      `json:"relay,omitempty"`
	Hash     string    `json:"hash"`
	Issued   time.Time `json:"issued"`
	Added    time.Time `json:"added"`
	LastSeen time.Time `json:"last_seen"`

	// After a credential is rolled, the old one keeps working briefly so
	// requests already in flight don't fail.
	PrevHash  string    `json:"prev_hash,omitempty"`
	PrevUntil time.Time `json:"prev_until,omitempty"`
}

// rollGrace is how long a replaced credential still works.
const rollGrace = 2 * time.Minute

func configDir() string {
	if d := os.Getenv("LOCALPLACE_HOME"); d != "" {
		return d
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "localplace")
}

var unsafeChars = regexp.MustCompile(`[^a-zA-Z0-9-]+`)

func statePath(t target) string {
	name := unsafeChars.ReplaceAllString(t.scheme+"_"+t.hostport(), "_")
	return filepath.Join(configDir(), "shares", name+".json")
}

// loadState returns the saved state for a target, or a new one. With
// fresh, nothing is read or written.
func loadState(t target, fresh bool) *state {
	s := &state{Target: t.String()}
	if !fresh {
		s.path = statePath(t)
		if b, err := os.ReadFile(s.path); err == nil {
			if err := json.Unmarshal(b, s); err != nil {
				warn("Couldn't read %s (%v); starting fresh.", s.path, err)
				s = &state{Target: t.String(), path: s.path}
			}
		}
	}
	if s.Pairing == "" {
		s.Pairing, s.Paired = newToken(), time.Now()
	}
	return s
}

func (s *state) save() {
	if s.path == "" {
		return
	}
	s.mu.Lock()
	b, err := json.MarshalIndent(s, "", "  ")
	s.mu.Unlock()
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		warn("Couldn't save settings: %v", err)
		return
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err == nil {
		os.Rename(tmp, s.path)
	}
}

func hashCred(c string) string {
	sum := sha256.Sum256([]byte(c))
	return hex.EncodeToString(sum[:])
}

func (s *state) pairingSecret() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Pairing
}

// rotatePairing replaces the QR link. Paired devices are unaffected.
func (s *state) rotatePairing() string {
	s.mu.Lock()
	s.Pairing, s.Paired = newToken(), time.Now()
	p := s.Pairing
	s.mu.Unlock()
	s.save()
	return p
}

// addDevice pairs a new device and returns its credential.
func (s *state) addDevice(name, ip string, relay bool) (*device, string) {
	cred := newToken() + newToken()
	now := time.Now()
	d := &device{
		ID: newToken()[:6], Name: name, IP: ip, Relay: relay,
		Hash: hashCred(cred), Issued: now, Added: now, LastSeen: now,
	}
	s.mu.Lock()
	s.Devices = append(s.Devices, d)
	s.mu.Unlock()
	s.save()
	return d, cred
}

// check finds the device holding cred. If rollEvery > 0 and the credential
// is older than that, it is replaced: renewed is the new credential to hand
// back, and the old one keeps working for rollGrace.
func (s *state) check(cred string, ip string, rollEvery time.Duration) (d *device, renewed string) {
	if cred == "" {
		return nil, ""
	}
	h := hashCred(cred)
	now := time.Now()
	s.mu.Lock()
	for _, dev := range s.Devices {
		cur := equal(dev.Hash, h)
		prev := dev.PrevHash != "" && now.Before(dev.PrevUntil) && equal(dev.PrevHash, h)
		if !cur && !prev {
			continue
		}
		dev.LastSeen, dev.IP = now, ip
		if cur && rollEvery > 0 && now.Sub(dev.Issued) >= rollEvery {
			renewed = newToken() + newToken()
			dev.PrevHash, dev.PrevUntil = dev.Hash, now.Add(rollGrace)
			dev.Hash, dev.Issued = hashCred(renewed), now
		}
		s.mu.Unlock()
		if renewed != "" {
			s.save()
		}
		return dev, renewed
	}
	s.mu.Unlock()
	return nil, ""
}

// forget removes a device by id, or every device with "all".
func (s *state) forget(id string) int {
	s.mu.Lock()
	kept := s.Devices[:0]
	n := 0
	for _, d := range s.Devices {
		if id == "all" || d.ID == id {
			n++
			continue
		}
		kept = append(kept, d)
	}
	s.Devices = kept
	s.mu.Unlock()
	if n > 0 {
		s.save()
	}
	return n
}

// extra reads a Pro setting saved with this share.
func (s *state) extra(k string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Extra[k]
}

// setExtra saves a Pro setting with this share.
func (s *state) setExtra(k, v string) {
	s.mu.Lock()
	changed := s.Extra[k] != v
	if s.Extra == nil {
		s.Extra = map[string]string{}
	}
	if v == "" {
		delete(s.Extra, k)
	} else {
		s.Extra[k] = v
	}
	s.mu.Unlock()
	if changed {
		s.save()
	}
}

// devices returns a copy of the paired phones and computers, most recent first.
func (s *state) devices() []device {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []device{}
	for _, d := range s.Devices {
		if !d.Relay {
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen.After(out[j].LastSeen) })
	return out
}

// deviceCount counts paired phones and computers (not localplace relays).
func (s *state) deviceCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, d := range s.Devices {
		if !d.Relay {
			n++
		}
	}
	return n
}

// ---------------------------------------------------------------- commands

func savedShares() []*state {
	files, _ := filepath.Glob(filepath.Join(configDir(), "shares", "*.json"))
	var out []*state
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		s := &state{path: f}
		if json.Unmarshal(b, s) == nil {
			out = append(out, s)
		}
	}
	return out
}

func cmdDevices() {
	shares := savedShares()
	if len(shares) == 0 {
		fmt.Println("No saved shares yet. Run localplace <port> and pair a phone.")
		return
	}
	for _, s := range shares {
		fmt.Printf("\n%s  (port %d)\n", s.Target, s.Port)
		if len(s.Devices) == 0 {
			fmt.Println("  no paired devices")
		}
		sort.Slice(s.Devices, func(i, j int) bool { return s.Devices[i].LastSeen.After(s.Devices[j].LastSeen) })
		for _, d := range s.Devices {
			kind := d.Name
			if d.Relay {
				kind = "localplace relay"
			}
			fmt.Printf("  %s  %-18s %-15s last seen %s\n", d.ID, kind, d.IP, d.LastSeen.Format("Jan 2 15:04"))
		}
	}
	fmt.Println("\nRemove one with:  localplace forget <id>")
	fmt.Println("Remove all (new links everywhere):  localplace forget all")
	fmt.Println("Stop localplace before forgetting, or restart it after.")
}

func cmdForget(id string) {
	if id == "" {
		fatal("say which device: localplace forget <id>, or localplace forget all")
	}
	if id == "all" {
		os.RemoveAll(filepath.Join(configDir(), "shares"))
		fmt.Println("Forgot every device and link. Next run makes new links.")
		return
	}
	n := 0
	for _, s := range savedShares() {
		n += s.forget(id)
	}
	if n == 0 {
		fatal("no device with id %q. See: localplace devices", id)
	}
	fmt.Printf("Forgot device %s. It will need to scan the QR code again.\n", id)
}
