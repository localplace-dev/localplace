package main

import (
	"image"
	"image/color"
	"testing"
)

func TestPixelDiff(t *testing.T) {
	a := image.NewRGBA(image.Rect(0, 0, 100, 200))
	b := image.NewRGBA(image.Rect(0, 0, 100, 210)) // different heights: compared on the common part
	for y := 0; y < 210; y++ {
		for x := 0; x < 100; x++ {
			if y < 200 {
				a.Set(x, y, color.White)
			}
			b.Set(x, y, color.White)
		}
	}
	if _, frac, bands := pixelDiff(a, b); frac != 0 || len(bands) != 0 {
		t.Fatalf("identical: %v %v", frac, bands)
	}
	for y := 50; y < 60; y++ { // a 10px band changes
		for x := 0; x < 100; x++ {
			b.Set(x, y, color.Black)
		}
	}
	b.Set(5, 150, color.RGBA{0xfc, 0xfc, 0xfc, 0xff}) // anti-aliasing-sized change: ignored
	out, frac, bands := pixelDiff(a, b)
	if frac < 0.049 || frac > 0.051 {
		t.Fatalf("changed fraction %v, want 0.05", frac)
	}
	if len(bands) != 1 || bands[0][0] != 50 || bands[0][1] != 60 {
		t.Fatalf("bands %v", bands)
	}
	if r, _, _, _ := out.At(0, 55).RGBA(); r>>8 != 230 {
		t.Fatal("changed pixels should be red")
	}
}
