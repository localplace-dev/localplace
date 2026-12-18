package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// look: the agent sees what it built. privvy loads each page in a hidden,
// clean window at phone, tablet or desktop size and returns a screenshot
// plus what's wrong: console errors, failed requests, content wider than
// the screen, small tap targets, broken images, tiny text.

// maxLookTargets is how many lanes or ports one look call covers; 0 means
// no limit. Free: 1. localplace Pro: every lane at once.
var maxLookTargets = 1

type lookSize struct {
	name          string
	width, height int
	mobile        bool
}

var lookSizes = map[string]lookSize{
	"phone":   {"phone", 390, 844, true},
	"tablet":  {"tablet", 820, 1180, false},
	"desktop": {"desktop", 1280, 800, false},
}

type lookReport struct {
	Title      string   `json:"title"`
	URL        string   `json:"url"`
	Status     int      `json:"status"`
	LoadError  string   `json:"loadError"`
	PageHeight int      `json:"pageHeight"`
	ShotHeight int      `json:"shotHeight"`
	Errors     []string `json:"errors"`
	Failed     []string `json:"failed"`
	Issues     []string `json:"issues"`
	Steps      []struct {
		OK    bool   `json:"ok"`
		Did   string `json:"did"`
		Error string `json:"error"`
	} `json:"steps"`
	Text string `json:"text"`
}

type lookShot struct {
	what string
	size lookSize
	rep  lookReport
	png  []byte
	err  error
	// repBytes is the size of privvy's full report (console, network,
	// layout checks) that the summary boils down.
	repBytes int
}

func (s *mcpServer) toolLook(args json.RawMessage) ([]map[string]any, error) {
	a, err := parse[struct {
		Target   string
		Targets  []string
		Path     string
		Sizes    []string
		FullPage bool `json:"full_page"`
	}](args)
	if err != nil {
		return nil, err
	}
	targets := a.Targets
	if a.Target != "" {
		targets = append([]string{a.Target}, targets...)
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("give a target (lane name or port) or targets")
	}
	if maxLookTargets := lookLimit(); maxLookTargets > 0 && len(targets) > maxLookTargets {
		return nil, fmt.Errorf("the free version looks at one lane or app at a time. localplace Pro looks at every lane at once: https://localplace.dev/pro/")
	}
	if len(a.Sizes) == 0 {
		a.Sizes = []string{"phone", "desktop"}
	}
	var sizes []lookSize
	for _, n := range a.Sizes {
		sz, ok := lookSizes[strings.ToLower(n)]
		if !ok {
			return nil, fmt.Errorf("size %q: use phone, tablet or desktop", n)
		}
		sizes = append(sizes, sz)
	}
	path := a.Path
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	pv := privvyPath()
	if pv == "" {
		return nil, fmt.Errorf("look uses privvy to take screenshots. %s", privvyMissing)
	}
	if !privvyAtLeast(pv, [3]int{0, 1, 4}) {
		return nil, fmt.Errorf("look needs privvy 0.1.4 or newer. Update it (one line): https://localplace.dev/privvy/")
	}
	type job struct {
		what string
		port int
		size lookSize
	}
	var jobs []job
	for _, t := range targets {
		port, what, err := s.resolve(t)
		if err != nil {
			return nil, err
		}
		for _, sz := range sizes {
			jobs = append(jobs, job{what, port, sz})
		}
	}
	dir, err := os.MkdirTemp("", "localplace-look-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	shots := make([]lookShot, len(jobs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 3) // a few hidden windows at a time
	for i, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			shots[i] = takeLook(pv, dir, i, j.what, fmt.Sprintf("http://localhost:%d%s", j.port, path), j.size, a.FullPage)
		}()
	}
	wg.Wait()

	var out []map[string]any
	for _, sh := range shots {
		s.meter.did("look", 1, int64(sh.repBytes))
		if l := s.lab.lane(strings.TrimPrefix(sh.what, "lane ")); l != nil && strings.HasPrefix(sh.what, "lane ") {
			n := l.note("look", path+" "+sh.size.name, sh.clean(), 0, sh.problems())
			if ts := tiles(sh.png, sh.size.height); len(ts) > 0 {
				l.keepShot(n, ts[0])
			}
		}
		if sh.png != nil {
			s.meter.readImage("look", sh.png)
		}
		out = append(out, map[string]any{"type": "text", "text": sh.summary(path)})
		for _, tile := range tiles(sh.png, sh.size.height) {
			out = append(out, map[string]any{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(tile)})
		}
	}
	return out, nil
}

func takeLook(privvy, dir string, i int, what, url string, sz lookSize, full bool, extra ...string) lookShot {
	sh := lookShot{what: what, size: sz}
	pngPath := filepath.Join(dir, fmt.Sprintf("shot%d.png", i))
	args := []string{"--snapshot", pngPath, "--size", fmt.Sprintf("%dx%d", sz.width, sz.height)}
	if sz.mobile {
		args = append(args, "--mobile")
	}
	if full {
		args = append(args, "--full-page")
	}
	args = append(args, extra...)
	cmd := exec.Command(privvy, append(args, url)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		sh.err = err
		return sh
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			sh.err = fmt.Errorf("%v %s", err, strings.TrimSpace(stderr.String()))
		}
	case <-time.After(map[bool]time.Duration{false: 45 * time.Second, true: 80 * time.Second}[len(extra) > 0]):
		cmd.Process.Kill()
		sh.err = fmt.Errorf("privvy took too long")
	}
	if b, err := os.ReadFile(strings.TrimSuffix(pngPath, ".png") + ".json"); err == nil {
		json.Unmarshal(b, &sh.rep)
		sh.repBytes = len(b)
	}
	sh.png, _ = os.ReadFile(pngPath)
	if sh.png != nil {
		sh.err = nil // got a picture: report what it shows
	}
	return sh
}

func (sh lookShot) summary(path string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s at %s size (%dx%d)", sh.what, path, sh.size.name, sh.size.width, sh.size.height)
	if sh.err != nil {
		fmt.Fprintf(&b, ": couldn't take the screenshot: %v", sh.err)
		return b.String()
	}
	r := sh.rep
	fmt.Fprintf(&b, ": HTTP %d", r.Status)
	if r.Title != "" {
		fmt.Fprintf(&b, ", title %q", r.Title)
	}
	if r.PageHeight > sh.size.height {
		if r.ShotHeight > sh.size.height {
			fmt.Fprintf(&b, ", page %dpx tall (shot covers %dpx)", r.PageHeight, r.ShotHeight)
		} else {
			fmt.Fprintf(&b, ", page %dpx tall (shot shows the first screen; full_page for all of it)", r.PageHeight)
		}
	}
	if r.LoadError != "" {
		fmt.Fprintf(&b, "\nLoad problem: %s", r.LoadError)
	}
	list := func(title string, items []string) {
		if len(items) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n%s:", title)
		for _, it := range items {
			fmt.Fprintf(&b, "\n  - %s", it)
		}
	}
	list("Console errors", r.Errors)
	list("Failed requests", r.Failed)
	list("Layout problems", r.Issues)
	if len(r.Errors)+len(r.Failed)+len(r.Issues) == 0 && r.LoadError == "" {
		b.WriteString("\nNo console errors, failed requests or layout problems found.")
	}
	return b.String()
}

// tiles cuts a tall full-page screenshot into screen-sized pieces (at most
// 6) so each stays readable; a normal screenshot comes back as is.
func tiles(pngData []byte, screenH int) [][]byte {
	if len(pngData) == 0 {
		return nil
	}
	img, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		return [][]byte{pngData}
	}
	b := img.Bounds()
	tileH := max(screenH*3/2, 1200)
	if b.Dy() <= tileH {
		return [][]byte{pngData}
	}
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return [][]byte{pngData}
	}
	var out [][]byte
	for y := b.Min.Y; y < b.Max.Y && len(out) < 6; y += tileH {
		var buf bytes.Buffer
		png.Encode(&buf, sub.SubImage(image.Rect(b.Min.X, y, b.Max.X, min(y+tileH, b.Max.Y))))
		out = append(out, buf.Bytes())
	}
	return out
}

// clean reports whether the page loaded with nothing wrong found.
func (sh lookShot) clean() bool {
	r := sh.rep
	return sh.err == nil && r.LoadError == "" && len(r.Errors)+len(r.Failed)+len(r.Issues) == 0
}

// problems is a one-line count of what look found, for the test record.
func (sh lookShot) problems() string {
	if sh.err != nil {
		return clip(sh.err.Error(), 120)
	}
	r := sh.rep
	var parts []string
	add := func(n int, what string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, what))
		}
	}
	add(len(r.Errors), "console errors")
	add(len(r.Failed), "failed loads")
	add(len(r.Issues), "layout problems")
	if r.LoadError != "" {
		parts = append(parts, "load error")
	}
	if len(parts) == 0 {
		return fmt.Sprintf("HTTP %d, clean", r.Status)
	}
	first := ""
	for _, l := range [][]string{r.Errors, r.Failed, r.Issues} {
		if len(l) > 0 {
			first = clip(l[0], 90)
			break
		}
	}
	return strings.Join(parts, ", ") + "; first: " + first
}
