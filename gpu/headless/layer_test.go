// SPDX-License-Identifier: Unlicense OR MIT

package headless

import (
	"image"
	"image/color"
	"testing"

	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

// TestFillAfterOpacityLayer checks that an opacity layer covered by an
// opaque fill of the whole window doesn't affect what is drawn after it.
func TestFillAfterOpacityLayer(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()

	red := color.NRGBA{R: 0xff, A: 0xff}
	green := color.NRGBA{G: 0xff, A: 0xff}
	blue := color.NRGBA{B: 0xff, A: 0xff}

	var ops op.Ops
	o := paint.PushOpacity(&ops, .5)
	paint.FillShape(&ops, red, clip.Rect(image.Rect(0, 0, 30, 30)).Op())
	o.Pop()
	paint.Fill(&ops, blue)
	paint.FillShape(&ops, green, clip.Rect(image.Rect(10, 10, 50, 50)).Op())
	paint.FillShape(&ops, red, clip.Rect(image.Rect(60, 60, 90, 90)).Op())
	if err := w.Frame(&ops); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rectangle{Max: w.Size()})
	if err := w.Screenshot(img); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		p    image.Point
		want color.NRGBA
	}{
		{image.Pt(5, 5), blue},
		{image.Pt(20, 20), green},
		{image.Pt(40, 40), green},
		{image.Pt(75, 75), red},
		{image.Pt(95, 95), blue},
	} {
		want := color.RGBA(c.want) // Opaque, so premultiplication is a no-op.
		if got := img.RGBAAt(c.p.X, c.p.Y); got != want {
			t.Errorf("pixel at %v is %v, want %v", c.p, got, want)
		}
	}
}
