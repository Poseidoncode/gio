// SPDX-License-Identifier: Unlicense OR MIT

package headless

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"testing"

	"gioui.org/f32"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

// TestInvalidTransform checks that operations with a transformation that is not
// finite draw nothing, and don't affect other operations.
func TestInvalidTransform(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()

	red := color.NRGBA{R: 0xff, A: 0xff}
	green := color.NRGBA{G: 0xff, A: 0xff}
	blue := color.NRGBA{B: 0xff, A: 0xff}
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	r := image.Rect(0, 0, 50, 50)
	shapes := map[string]func(ops *op.Ops){
		"fill": func(ops *op.Ops) { paint.Fill(ops, red) },
		"rect": func(ops *op.Ops) { paint.FillShape(ops, red, clip.Rect(r).Op()) },
		"path": func(ops *op.Ops) { paint.FillShape(ops, red, clip.Ellipse(r).Op(ops)) },
		"stroke": func(ops *op.Ops) {
			paint.FillShape(ops, red, clip.Stroke{Path: clip.Ellipse(r).Path(ops), Width: 3}.Op())
		},
		"nested": func(ops *op.Ops) {
			defer clip.Ellipse(r).Push(ops).Pop()
			defer paint.PushOpacity(ops, .5).Pop()
			paint.FillShape(ops, red, clip.Rect(r).Op())
		},
	}
	for name, draw := range shapes {
		for _, v := range []float32{nan, inf, -inf} {
			for kind, tr := range map[string]f32.Affine2D{
				"offset": f32.AffineId().Offset(f32.Pt(v, 0)),
				"scale":  f32.AffineId().Scale(f32.Point{}, f32.Pt(v, v)),
			} {
				t.Run(fmt.Sprintf("%s %s %v", name, kind, v), func(t *testing.T) {
					// Draw more than once, because paths are cached.
					for range 3 {
						var ops op.Ops
						paint.Fill(&ops, blue)
						s := op.Affine(tr).Push(&ops)
						draw(&ops)
						s.Pop()
						paint.FillShape(&ops, green, clip.Rect(image.Rect(60, 60, 90, 90)).Op())
						if err := w.Frame(&ops); err != nil {
							t.Fatal(err)
						}
						img := image.NewRGBA(image.Rectangle{Max: w.Size()})
						if err := w.Screenshot(img); err != nil {
							t.Fatal(err)
						}
						for p, want := range map[image.Point]color.NRGBA{
							image.Pt(25, 25): blue,
							image.Pt(75, 75): green,
						} {
							if got := img.RGBAAt(p.X, p.Y); got != color.RGBA(want) {
								t.Errorf("%v: got color %v, expected %v", p, got, want)
							}
						}
					}
				})
			}
		}
	}
}

// TestLargeImage checks that an image larger than the maximum texture size is
// drawn in the right place.
func TestLargeImage(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()

	red := color.RGBA{R: 0xff, A: 0xff}
	blue := color.RGBA{B: 0xff, A: 0xff}
	const width = 40000
	src := image.NewRGBA(image.Rect(0, 0, width, 2))
	for y := range 2 {
		for x := range width {
			c := red
			if x >= width/2 {
				c = blue
			}
			src.SetRGBA(x, y, c)
		}
	}
	for _, filter := range []paint.ImageFilter{paint.FilterLinear, paint.FilterNearest} {
		var ops op.Ops
		s := op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(400./width, 50))).Push(&ops)
		img := paint.NewImageOp(src)
		img.Filter = filter
		img.Add(&ops)
		paint.PaintOp{}.Add(&ops)
		s.Pop()
		if err := w.Frame(&ops); err != nil {
			t.Fatal(err)
		}
		shot := image.NewRGBA(image.Rectangle{Max: w.Size()})
		if err := w.Screenshot(shot); err != nil {
			t.Fatal(err)
		}
		for x, want := range map[int]color.RGBA{10: red, 190: red, 210: blue, 390: blue, 410: {}} {
			if got := shot.RGBAAt(x, 50); got != want {
				t.Errorf("filter %v, x %d: got color %v, expected %v", filter, x, got, want)
			}
		}
	}
}
