// SPDX-License-Identifier: Unlicense OR MIT

package text

import (
	"strconv"
	"strings"
	"testing"

	"gioui.org/font/opentype"
	"gioui.org/op/clip"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"
)

func TestLayoutLRU(t *testing.T) {
	c := new(layoutCache)
	put := func(i int) {
		c.Put(layoutKey{str: strconv.Itoa(i)}, document{})
	}
	get := func(i int) bool {
		_, ok := c.Get(layoutKey{str: strconv.Itoa(i)})
		return ok
	}
	testLRU(t, put, get)
}

func TestPathLRU(t *testing.T) {
	c := new(pathCache)
	shaped := []Glyph{{ID: 1}}
	put := func(i int) {
		c.Put(uint64(i), shaped, clip.PathSpec{})
	}
	get := func(i int) bool {
		_, ok := c.Get(uint64(i), shaped)
		return ok
	}
	testLRU(t, put, get)
}

func testLRU(t *testing.T, put func(i int), get func(i int) bool) {
	for i := range maxSize {
		put(i)
	}
	for i := range maxSize {
		if !get(i) {
			t.Fatalf("key %d was evicted", i)
		}
	}
	put(maxSize)
	for i := 1; i < maxSize+1; i++ {
		if !get(i) {
			t.Fatalf("key %d was evicted", i)
		}
	}
	if i := 0; get(i) {
		t.Fatalf("key %d was not evicted", i)
	}
}

// TestLayoutLRULongDocument checks that the layout cache holds every
// paragraph of a document longer than the cache, and that it shrinks when
// the document is no longer in use.
func TestLayoutLRULongDocument(t *testing.T) {
	const paragraphs = 3 * maxSize
	var doc strings.Builder
	for i := range paragraphs {
		doc.WriteString(strconv.Itoa(i))
		doc.WriteByte('\n')
	}
	ltrFace, _ := opentype.Parse(goregular.TTF)
	shaper := NewShaper(NoSystemFonts(), WithCollection([]FontFace{{Face: ltrFace}}))
	params := Parameters{PxPerEm: fixed.I(10), MaxWidth: 200, Locale: english}
	cached := func() int {
		n := 0
		for k := range shaper.layoutCache.m {
			if strings.HasSuffix(k.str, "\n") {
				n++
			}
		}
		return n
	}

	shaper.LayoutString(params, doc.String())
	if got := cached(); got != paragraphs {
		t.Errorf("%d of %d paragraphs are cached", got, paragraphs)
	}
	// Changing the width replaces every paragraph.
	params.MaxWidth = 300
	shaper.LayoutString(params, doc.String())
	got := 0
	for k := range shaper.layoutCache.m {
		if k.maxWidth == params.MaxWidth {
			got++
		}
	}
	if got != paragraphs {
		t.Errorf("%d of %d paragraphs are cached after a resize", got, paragraphs)
	}
	for i := range paragraphs + maxSize {
		shaper.LayoutString(params, "label "+strconv.Itoa(i))
	}
	if got := cached(); got != 0 {
		t.Errorf("%d paragraphs are cached after the document fell out of use", got)
	}
	if got := len(shaper.layoutCache.m); got > maxSize+1 {
		t.Errorf("cache has %d entries, expected at most %d", got, maxSize+1)
	}
}
