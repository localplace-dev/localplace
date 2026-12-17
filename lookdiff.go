package main

// look_diff: the same page in two versions, with what changed highlighted.
// Both screenshots come from privvy (like look); the diff marks every pixel
// that differs in red over a dimmed copy of the second version, and reports
// how much of the screen changed and where.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
)

// pixelDiff compares two screenshots (cropped to their common size). It
// returns the highlight image, the share of pixels that differ, and the
// bands of rows (top..bottom, in px) where they do.
func pixelDiff(a, b image.Image) (*image.RGBA, float64, [][2]int) {
	w := min(a.Bounds().Dx(), b.Bounds().Dx())
	h := min(a.Bounds().Dy(), b.Bounds().Dy())
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	changed := 0
	rowChanged := make([]bool, h)
	ab, bb := a.Bounds().Min, b.Bounds().Min
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r1, g1, b1, _ := a.At(ab.X+x, ab.Y+y).RGBA()
			r2, g2, b2, _ := b.At(bb.X+x, bb.Y+y).RGBA()
			d := absDiff(r1, r2) + absDiff(g1, g2) + absDiff(b1, b2)
			if d > 3*0x0a00 { // ignore anti-aliasing noise (~4% per channel)
				changed++
				rowChanged[y] = true
				out.Set(x, y, color.RGBA{230, 30, 40, 255})
				continue
			}
			// Unchanged: the second version, faded, for context.
			out.Set(x, y, color.RGBA{uint8(0xff - (0xff-r2>>8)/4), uint8(0xff - (0xff-g2>>8)/4), uint8(0xff - (0xff-b2>>8)/4), 255})
		}
	}
	var bands [][2]int
	for y := 0; y < h; y++ {
		if !rowChanged[y] {
			continue
		}
		start := y
		for y < h && (rowChanged[y] || y+8 < h && anyTrue(rowChanged[y:y+8])) {
			y++
		}
		bands = append(bands, [2]int{start, y})
	}
	if w*h == 0 {
		return out, 0, nil
	}
	return out, float64(changed) / float64(w*h), bands
}

func absDiff(a, b uint32) uint32 {
	if a > b {
		return a - b
	}
	return b - a
}

func anyTrue(v []bool) bool {
	for _, x := range v {
		if x {
			return true
		}
	}
	return false
}

func (s *mcpServer) toolLookDiff(args json.RawMessage) ([]map[string]any, error) {
	a, err := parse[struct{ A, B, Path, Size string }](args)
	if err != nil {
		return nil, err
	}
	if a.Size == "" {
		a.Size = "phone"
	}
	sz, ok := lookSizes[strings.ToLower(a.Size)]
	if !ok {
		return nil, fmt.Errorf("size %q: use phone, tablet or desktop", a.Size)
	}
	if a.Path == "" {
		a.Path = "/"
	}
	if !strings.HasPrefix(a.Path, "/") {
		a.Path = "/" + a.Path
	}
	pv := privvyPath()
	if pv == "" {
		return nil, fmt.Errorf("look_diff uses privvy to take screenshots. %s", privvyMissing)
	}
	if !privvyAtLeast(pv, [3]int{0, 1, 4}) {
		return nil, fmt.Errorf("look_diff needs privvy 0.1.4 or newer. Update it (one line): https://localplace.dev/privvy/")
	}
	dir, err := os.MkdirTemp("", "localplace-diff-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	var shots [2]lookShot
	for i, t := range []string{a.A, a.B} {
		port, what, err := s.resolve(t)
		if err != nil {
			return nil, err
		}
		shots[i] = takeLook(pv, dir, i, what, fmt.Sprintf("http://localhost:%d%s", port, a.Path), sz, false)
		if shots[i].png == nil {
			return nil, fmt.Errorf("couldn't take the screenshot of %s: %v", what, shots[i].err)
		}
	}
	ia, err1 := png.Decode(bytes.NewReader(shots[0].png))
	ib, err2 := png.Decode(bytes.NewReader(shots[1].png))
	if err1 != nil || err2 != nil {
		return nil, fmt.Errorf("couldn't read the screenshots")
	}
	diff, frac, bands := pixelDiff(ia, ib)
	s.meter.did("look_diff", 2, int64(shots[0].repBytes+shots[1].repBytes))
	var b strings.Builder
	fmt.Fprintf(&b, "%s vs %s at %s, %s size: ", shots[0].what, shots[1].what, a.Path, sz.name)
	if frac == 0 {
		b.WriteString("no visible difference on the first screen.")
		return []map[string]any{{"type": "text", "text": b.String()}}, nil
	}
	fmt.Fprintf(&b, "%.1f%% of the screen changed", frac*100)
	if len(bands) > 0 {
		var parts []string
		for i, r := range bands {
			if i == 6 {
				parts = append(parts, "…")
				break
			}
			parts = append(parts, fmt.Sprintf("%d–%dpx", r[0], r[1]))
		}
		fmt.Fprintf(&b, " (rows %s from the top)", strings.Join(parts, ", "))
	}
	b.WriteString(". The image shows the second version faded, with every changed pixel in red.")
	if len(bands) > 2 {
		b.WriteString(" A change that makes something taller or shorter pushes everything below it, so that shows as changed too: the first band is usually the real change.")
	}
	for i, sh := range shots {
		if n := len(sh.rep.Errors) + len(sh.rep.Failed) + len(sh.rep.Issues); n > 0 {
			fmt.Fprintf(&b, "\n%s also has %d problem(s): %s", []string{a.A, a.B}[i], n, sh.problems())
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, diff)
	return []map[string]any{
		{"type": "text", "text": b.String()},
		{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(buf.Bytes())},
	}, nil
}
