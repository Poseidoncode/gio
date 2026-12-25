// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"image"
	"image/color"
	"testing"
)

// TestFBOShrink checks that a texture shrinks only after being much too large
// for many consecutive frames, and to the largest size needed in them.
func TestFBOShrink(t *testing.T) {
	f := FBO{size: image.Pt(1000, 1000)}
	small, large := image.Pt(100, 200), image.Pt(900, 900)
	for i := range 10 * fboShrinkFrames {
		sz := small
		if i%(fboShrinkFrames-1) == 0 {
			sz = large
		}
		if f.shouldShrink(sz) {
			t.Fatalf("shrunk in frame %d although the space was needed", i)
		}
	}
	f.shouldShrink(large)
	for i := range fboShrinkFrames {
		sz := small
		if i == 5 {
			sz = image.Pt(200, 100)
		}
		if got, want := f.shouldShrink(sz), i == fboShrinkFrames-1; got != want {
			t.Fatalf("frame %d: shrink is %v, expected %v", i, got, want)
		}
	}
	if want := image.Pt(200, 200); f.need != want {
		t.Errorf("shrunk to %v, expected %v", f.need, want)
	}
}

func TestFitImage(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 100, 4))
	red := color.RGBA{R: 0xff, A: 0xff}
	for y := range 4 {
		for x := 50; x < 100; x++ {
			src.SetRGBA(x, y, red)
		}
	}
	if fitImage(src, 100, filterLinear) != src {
		t.Error("an image that fits was copied")
	}
	for _, filter := range []byte{filterLinear, filterNearest} {
		dst := fitImage(src, 10, filter)
		if got, want := dst.Bounds(), image.Rect(0, 0, 10, 4); got != want {
			t.Fatalf("got bounds %v, expected %v", got, want)
		}
		if l, r := dst.RGBAAt(1, 1), dst.RGBAAt(8, 1); l != (color.RGBA{}) || r != red {
			t.Errorf("filter %d: got colors %v and %v", filter, l, r)
		}
	}
}

// TestPackNestedLayers checks that sibling layers share a texture.
func TestPackNestedLayers(t *testing.T) {
	r := new(renderer)
	r.layers.maxDims = image.Pt(4096, 4096)
	layers := []opacityLayer{{parent: -1, clip: image.Rect(0, 0, 100, 100)}}
	for range 50 {
		layers = append(layers, opacityLayer{parent: 0, depth: 1, clip: image.Rect(0, 0, 10, 10)})
	}
	layers = r.packLayers(layers)
	if n := len(r.layers.sizes); n != 2 {
		t.Errorf("layers use %d textures, expected 2", n)
	}
	if layers[0].place.Idx == layers[1].place.Idx {
		t.Error("a layer shares the texture of its parent")
	}
}
