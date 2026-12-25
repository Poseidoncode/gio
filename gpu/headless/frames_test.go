// SPDX-License-Identifier: Unlicense OR MIT

package headless

import (
	"image"
	"image/color"
	"math"
	"testing"

	"gioui.org/f32"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

// TestFramesMatchFreshRenderer draws a scene that changes from frame to
// frame, with shapes recorded once and moved by whole and fractional
// pixels, shapes that come and go, and frames with enough distinct
// shapes to overflow the renderer's caches. Every frame must look like
// the same frame drawn by a new renderer with nothing cached.
func TestFramesMatchFreshRenderer(t *testing.T) {
	sz := image.Pt(400, 300)

	// Shapes recorded once, so their keys stay the same across frames.
	var shapes op.Ops
	var calls []op.CallOp
	for i := 0; i < 24; i++ {
		m := op.Record(&shapes)
		r := image.Rect(0, 0, 10+i*3, 8+i*2)
		paint.FillShape(&shapes, color.NRGBA{R: uint8(40 * i), G: 0x80, B: 0xc0, A: 0xff},
			clip.RRect{Rect: r, SE: i, NW: i / 2, NE: 3, SW: 1}.Op(&shapes))
		calls = append(calls, m.Stop())
	}
	// A large shape that slides under a small fixed window.
	slideM := op.Record(&shapes)
	paint.FillShape(&shapes, color.NRGBA{R: 0xff, A: 0xff}, clip.Ellipse(image.Rect(0, 0, 200, 200)).Op(&shapes))
	slide := slideM.Stop()
	// More lasting shapes than the renderer's caches hold.
	var many []op.CallOp
	for i := 0; i < 160; i++ {
		m := op.Record(&shapes)
		r := image.Rect(0, 0, 180, 140)
		paint.FillShape(&shapes, color.NRGBA{B: 0xff, A: 0x10},
			clip.RRect{Rect: r, SE: i % 70, NW: i / 3}.Op(&shapes))
		many = append(many, m.Stop())
	}
	// Images: small ones, one drawn larger and one smaller than its
	// size, and more of them than an atlas of small images holds.
	newImage := func(w, h, seed int) paint.ImageOp {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				img.Set(x, y, color.RGBA{R: uint8(x * 255 / w), G: uint8(y * 255 / h), B: uint8(seed * 37), A: 0xff})
			}
		}
		return paint.NewImageOp(img)
	}
	var icons []paint.ImageOp
	for i := 0; i < 6; i++ {
		icons = append(icons, newImage(16+i*4, 16+i*3, i))
	}
	// A checkerboard shows whether a shrunk image uses mipmaps.
	checker := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			if (x/3+y/3)%2 == 0 {
				checker.Set(x, y, color.RGBA{A: 0xff})
			} else {
				checker.Set(x, y, color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff})
			}
		}
	}
	checkerOp := paint.NewImageOp(checker)
	var bigImages []paint.ImageOp
	for i := 0; i < 90; i++ {
		bigImages = append(bigImages, newImage(120, 110, i))
	}
	drawImage := func(ops *op.Ops, img paint.ImageOp, at f32.Point, scale float32) {
		st := op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(scale, scale)).Offset(at)).Push(ops)
		img.Add(ops)
		paint.PaintOp{}.Add(ops)
		st.Pop()
	}
	build := func(ops *op.Ops, frame int) {
		ops.Reset()
		paint.Fill(ops, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff})
		for i, c := range calls {
			// Some shapes skip frames.
			if (i+frame)%7 == 0 {
				continue
			}
			x := float32(10 + (i%6)*48 + frame%5)
			y := float32(10 + (i/6)*40)
			if i%3 == 0 {
				// Fractional movement.
				x += float32(frame) * 0.25
			}
			st := op.Affine(f32.AffineId().Offset(f32.Pt(x, y))).Push(ops)
			c.Add(ops)
			st.Pop()
		}
		win := clip.Rect(image.Rect(255, 155, 315, 215)).Push(ops)
		st := op.Offset(image.Pt(250+frame%5, 150+frame%3)).Push(ops)
		slide.Add(ops)
		st.Pop()
		win.Pop()
		for i, img := range icons {
			if (i+frame)%5 == 0 {
				continue
			}
			drawImage(ops, img, f32.Pt(float32(10+i*30+frame%3), 250), 1)
		}
		drawImage(ops, icons[2], f32.Pt(220, 230), 2.5)
		drawImage(ops, icons[5], f32.Pt(300, 250), 0.5)
		drawImage(ops, checkerOp, f32.Pt(340, 250), 0.31)
		if frame >= 30 && frame < 34 {
			for i, img := range bigImages {
				drawImage(ops, img, f32.Pt(float32(i%10*25), float32(i/10*20)), 1)
			}
		}
		if frame >= 10 && frame < 18 {
			for i, c := range many {
				st := op.Offset(image.Pt(i%20*10, i/20*15)).Push(ops)
				c.Add(ops)
				st.Pop()
			}
		}
		if frame >= 20 && frame < 26 {
			// Many shapes that exist for one frame only.
			for j := 0; j < 300; j++ {
				r := image.Rect(j%30*10, j/30*12, j%30*10+9+frame, j/30*12+11)
				paint.FillShape(ops, color.NRGBA{G: 0xff, A: 0x80}, clip.Ellipse(r).Op(ops))
			}
		}
	}
	const frames = 40
	// Draw every frame with a new renderer first, then all frames with
	// one renderer.
	var want []*image.RGBA
	for frame := 0; frame < frames; frame++ {
		fresh, err := NewWindow(sz.X, sz.Y)
		if err != nil {
			t.Skipf("headless windows not supported: %v", err)
		}
		var ops op.Ops
		build(&ops, frame)
		if err := fresh.Frame(&ops); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rectangle{Max: sz})
		if err := fresh.Screenshot(img); err != nil {
			t.Fatal(err)
		}
		fresh.Release()
		want = append(want, img)
	}
	w, err := NewWindow(sz.X, sz.Y)
	if err != nil {
		t.Skipf("headless windows not supported: %v", err)
	}
	defer w.Release()
	var ops op.Ops
	for frame := 0; frame < frames; frame++ {
		build(&ops, frame)
		if err := w.Frame(&ops); err != nil {
			t.Fatal(err)
		}
		got := image.NewRGBA(image.Rectangle{Max: sz})
		if err := w.Screenshot(got); err != nil {
			t.Fatal(err)
		}
		// The atlas layout changes rounding at antialiased edges by a
		// few levels, also without caches; anything more is a bug.
		worst := 0
		for i := range got.Pix {
			worst = max(worst, int(math.Abs(float64(got.Pix[i])-float64(want[frame].Pix[i]))))
		}
		if worst > 8 {
			t.Fatalf("frame %d differs from a fresh renderer by %d levels", frame, worst)
		}
	}
}
