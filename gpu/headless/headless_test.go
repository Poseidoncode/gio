// SPDX-License-Identifier: Unlicense OR MIT

package headless

import (
	"image"
	"image/color"
	"math"
	"testing"

	"gioui.org/f32"
	"gioui.org/internal/f32color"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

func TestHeadless(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()

	sz := w.size
	col := color.NRGBA{A: 0xff, R: 0xca, G: 0xfe}
	var ops op.Ops
	paint.ColorOp{Color: col}.Add(&ops)
	// Paint only part of the screen to avoid the glClear optimization.
	paint.FillShape(&ops, col, clip.Rect(image.Rect(0, 0, sz.X-100, sz.Y-100)).Op())
	if err := w.Frame(&ops); err != nil {
		t.Fatal(err)
	}

	img := image.NewRGBA(image.Rectangle{Max: w.Size()})
	err := w.Screenshot(img)
	if err != nil {
		t.Fatal(err)
	}
	if isz := img.Bounds().Size(); isz != sz {
		t.Errorf("got %v screenshot, expected %v", isz, sz)
	}
	if got := img.RGBAAt(0, 0); got != f32color.NRGBAToRGBA(col) {
		t.Errorf("got color %v, expected %v", got, f32color.NRGBAToRGBA(col))
	}
}

func TestClipping(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()

	col := color.NRGBA{A: 0xff, R: 0xca, G: 0xfe}
	col2 := color.NRGBA{A: 0xff, R: 0x00, G: 0xfe}
	var ops op.Ops
	paint.ColorOp{Color: col}.Add(&ops)
	clip.RRect{
		Rect: image.Rect(50, 50, 250, 250),
		SE:   75,
	}.Push(&ops)
	paint.PaintOp{}.Add(&ops)
	paint.ColorOp{Color: col2}.Add(&ops)
	clip.RRect{
		Rect: image.Rect(100, 100, 350, 350),
		NW:   75,
	}.Push(&ops)
	paint.PaintOp{}.Add(&ops)
	if err := w.Frame(&ops); err != nil {
		t.Fatal(err)
	}

	img := image.NewRGBA(image.Rectangle{Max: w.Size()})
	err := w.Screenshot(img)
	if err != nil {
		t.Fatal(err)
	}
	if *dumpImages {
		if err := saveImage("clip.png", img); err != nil {
			t.Fatal(err)
		}
	}
	var bg color.NRGBA
	tests := []struct {
		x, y  int
		color color.NRGBA
	}{
		{120, 120, col},
		{130, 130, col2},
		{210, 210, col2},
		{230, 230, bg},
	}
	for _, test := range tests {
		if got := img.RGBAAt(test.x, test.y); got != f32color.NRGBAToRGBA(test.color) {
			t.Errorf("(%d,%d): got color %v, expected %v", test.x, test.y, got, f32color.NRGBAToRGBA(test.color))
		}
	}
}

func TestDepth(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()
	var ops op.Ops

	blue := color.NRGBA{B: 0xFF, A: 0xFF}
	paint.FillShape(&ops, blue, clip.Rect(image.Rect(0, 0, 50, 100)).Op())
	red := color.NRGBA{R: 0xFF, A: 0xFF}
	paint.FillShape(&ops, red, clip.Rect(image.Rect(0, 0, 100, 50)).Op())
	if err := w.Frame(&ops); err != nil {
		t.Fatal(err)
	}

	img := image.NewRGBA(image.Rectangle{Max: w.Size()})
	err := w.Screenshot(img)
	if err != nil {
		t.Fatal(err)
	}
	if *dumpImages {
		if err := saveImage("depth.png", img); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		x, y  int
		color color.NRGBA
	}{
		{25, 25, red},
		{75, 25, red},
		{25, 75, blue},
	}
	for _, test := range tests {
		if got := img.RGBAAt(test.x, test.y); got != f32color.NRGBAToRGBA(test.color) {
			t.Errorf("(%d,%d): got color %v, expected %v", test.x, test.y, got, f32color.NRGBAToRGBA(test.color))
		}
	}
}

func TestNoOps(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()
	if err := w.Frame(nil); err != nil {
		t.Error(err)
	}
}

// TestNaNOpacity checks that an opacity that is not a number neither hangs
// the renderer nor affects operations outside the layer.
func TestNaNOpacity(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()

	red := color.NRGBA{R: 0xff, A: 0xff}
	green := color.NRGBA{G: 0xff, A: 0xff}
	blue := color.NRGBA{B: 0xff, A: 0xff}
	var ops op.Ops
	paint.Fill(&ops, red)
	layer := paint.PushOpacity(&ops, float32(math.NaN()))
	paint.FillShape(&ops, green, clip.Rect(image.Rect(0, 0, 10, 10)).Op())
	layer.Pop()
	paint.FillShape(&ops, blue, clip.Rect(image.Rect(20, 20, 40, 40)).Op())
	if err := w.Frame(&ops); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rectangle{Max: w.Size()})
	if err := w.Screenshot(img); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		pos  image.Point
		want color.NRGBA
	}{
		{image.Pt(5, 5), green},
		{image.Pt(30, 30), blue},
		{image.Pt(60, 60), red},
	} {
		if got := img.RGBAAt(c.pos.X, c.pos.Y); got != f32color.NRGBAToRGBA(c.want) {
			t.Errorf("got color %v at %v, expected %v", got, c.pos, c.want)
		}
	}
}

// TestRotatedImageSizes checks that a paint operation replayed with the same
// rotation but a different image size covers the area of its own image.
func TestRotatedImageSizes(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()

	var ops op.Ops
	macro := op.Record(&ops)
	paint.PaintOp{}.Add(&ops)
	call := macro.Stop()
	col := color.NRGBA{B: 0xff, A: 0xff}
	for _, size := range []int{10, 60} {
		img := image.NewNRGBA(image.Rect(0, 0, size, size))
		for y := range size {
			for x := range size {
				img.SetNRGBA(x, y, col)
			}
		}
		rot := f32.AffineId().Rotate(f32.Point{}, math.Pi/4).Offset(f32.Pt(100, 10))
		trans := op.Affine(rot).Push(&ops)
		paint.NewImageOp(img).Add(&ops)
		call.Add(&ops)
		trans.Pop()
	}
	if err := w.Frame(&ops); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rectangle{Max: w.Size()})
	if err := w.Screenshot(img); err != nil {
		t.Fatal(err)
	}
	// Inside the large image, outside the small one.
	if got := img.RGBAAt(100, 60); got != f32color.NRGBAToRGBA(col) {
		t.Errorf("got color %v, expected %v", got, col)
	}
}

func newTestWindow(t *testing.T) (*Window, func()) {
	t.Helper()
	sz := image.Point{X: 800, Y: 600}
	w, err := NewWindow(sz.X, sz.Y)
	if err != nil {
		t.Skipf("headless windows not supported: %v", err)
	}
	return w, func() {
		w.Release()
	}
}
