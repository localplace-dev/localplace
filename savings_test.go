package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"
)

func pngOf(w, h int) []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

func TestSavingsMeter(t *testing.T) {
	if got := imageTokens(pngOf(750, 100)); got != 100 {
		t.Fatalf("750x100 image = %d tokens, want 100", got)
	}
	if got := imageTokens(pngOf(1568*2, 750*2)); got != 1568 {
		t.Fatalf("big image should be scaled to a 1568 long edge: %d", got)
	}

	t.Setenv("LOCALPLACE_HOME", t.TempDir())
	m := newMeter()
	// lanes_run over 3 lanes: 40KB of build output read, a short table sent.
	m.did("lanes_run", 3, 40_000)
	m.call("lanes_run", []map[string]any{{"type": "text", "text": strings.Repeat("x", 2000)}})
	shot := pngOf(390, 844)
	m.call("look", []map[string]any{{"type": "text", "text": "ok"}, {"type": "image", "data": base64.StdEncoding.EncodeToString(shot)}})
	lr := m.tools["lanes_run"]
	if lr.Calls != 1 || lr.Actions != 3 || lr.Read != 10_000 || lr.Sent != 500 || lr.held() != 9500 {
		t.Fatalf("lanes_run meter: %+v", *lr)
	}
	if lk := m.tools["look"]; lk.Sent != 1+imageTokens(shot) {
		t.Fatalf("look sent %d", lk.Sent)
	}
	m.save()
	time.Sleep(time.Millisecond) // a different start time
	m2 := newMeter()
	m2.did("lane_run", 1, 4000)
	m2.call("lane_run", []map[string]any{{"type": "text", "text": "done"}})
	// No save: the agent killed the server. The receipt is already on disk.

	recs, err := loadSavings()
	if err != nil || len(recs) != 2 {
		t.Fatalf("receipt file: %d records, %v", len(recs), err)
	}
	r := receipt("test", 1, m.tools)
	if !strings.Contains(r, "3 actions in 2 calls: 1 fewer round trips") || !strings.Contains(r, "9.5K tokens localplace read") {
		t.Fatalf("receipt:\n%s", r)
	}
	if empty := newMeter(); true {
		empty.save() // nothing recorded: nothing written
		if recs, _ := loadSavings(); len(recs) != 2 {
			t.Fatal("an unused session should not be recorded")
		}
	}
}
