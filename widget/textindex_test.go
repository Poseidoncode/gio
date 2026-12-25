// SPDX-License-Identifier: Unlicense OR MIT

package widget

import (
	"image"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
)

// TestTextIndexIncremental checks that an index updated after every edit is
// the same as one built from scratch.
func TestTextIndexIncremental(t *testing.T) {
	shaper := text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection()))
	alphabet := []string{
		"a", "b", " ", " ", "\n", "\n", "\r\n", "\u2029", "\u2028", "\t", "-",
		"é", "e\u0301", "\u0301", "א", "ב", "👨\u200d👩", "wordwithoutbreaks",
	}
	alignments := []text.Alignment{text.Start, text.End, text.Middle}
	for seed := range 60 {
		r := rand.New(rand.NewSource(int64(seed)))
		random := func(n int) string {
			var b strings.Builder
			for range n {
				b.WriteString(alphabet[r.Intn(len(alphabet))])
			}
			return b.String()
		}
		e := &Editor{Alignment: alignments[r.Intn(len(alignments))]}
		if r.Intn(8) == 0 {
			e.Mask = '*'
		}
		gtx := layout.Context{
			Ops:         new(op.Ops),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Max: image.Pt(40+r.Intn(160), 100)},
		}
		e.SetText(random(r.Intn(80)))
		for step := range 40 {
			switch r.Intn(4) {
			case 0:
				e.Insert(random(1 + r.Intn(4)))
			case 1:
				e.Delete(r.Intn(9) - 4)
			case 2:
				e.SetCaret(r.Intn(e.Len()+1), r.Intn(e.Len()+1))
				e.Insert(random(r.Intn(3)))
			case 3:
				e.SetCaret(r.Intn(e.Len()+1), r.Intn(e.Len()+1))
			}
			gtx.Ops.Reset()
			e.Layout(gtx, shaper, font.Font{}, 10, op.CallOp{}, op.CallOp{})

			got := &e.text.index
			var want textIndex
			want.layout(shaper, e.text.params, e.Mask, e.text.rr)
			fail := func(what string, got, want any) {
				t.Helper()
				t.Fatalf("seed %d step %d %q: %s is %v, want %v", seed, step, e.Text(), what, got, want)
			}
			if got.bounds != want.bounds {
				fail("bounds", got.bounds, want.bounds)
			}
			if got.baseline() != want.baseline() {
				fail("baseline", got.baseline(), want.baseline())
			}
			if got.lineCount() != want.lineCount() {
				fail("line count", got.lineCount(), want.lineCount())
			}
			for i := range want.lineCount() {
				if g, w := got.line(i), want.line(i); g != w {
					fail("line", g, w)
				}
			}
			for i := range e.Len() + 1 {
				g, _ := got.closestToRune(i)
				w, _ := want.closestToRune(i)
				if g != w {
					fail("position", g, w)
				}
				if g, w := got.byteOffset(i), want.byteOffset(i); g != w {
					fail("byte offset", g, w)
				}
				if g, w := got.moveByGraphemes(i, 1), want.moveByGraphemes(i, 1); g != w {
					fail("next grapheme", g, w)
				}
			}
			if g, w := slices.Collect(got.glyphsFrom(0)), slices.Collect(want.glyphsFrom(0)); !slices.Equal(g, w) {
				fail("glyphs", g, w)
			}
		}
	}
}
