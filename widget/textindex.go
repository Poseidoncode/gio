// SPDX-License-Identifier: Unlicense OR MIT

package widget

import (
	"bytes"
	"image"
	"io"
	"iter"
	"math"
	"slices"
	"sort"
	"unicode/utf8"

	"gioui.org/io/system"
	"gioui.org/text"
	"golang.org/x/image/math/fixed"
)

// textIndex is an index of the glyphs and caret positions of a text. It holds
// an index for every paragraph, with coordinates relative to the paragraph, so
// that a change to the text only needs the changed paragraphs to be laid out.
//
// Every paragraph except the last ends with a newline. The last paragraph never
// does, and is empty if the text is empty or ends with a newline.
type textIndex struct {
	paragraphs []*paragraph
	// spans holds the position in the text of every paragraph. It is separate
	// from paragraphs because every change moves all paragraphs after it.
	spans []paragraphSpan
	// text is the indexed text, without masking.
	text []byte
	// whole is set if the text is indexed as a single paragraph regardless of
	// its newlines.
	whole bool

	// params, shaper and mask are the values text was laid out with. The
	// parameters that only affect alignment are left out of params.
	params text.Parameters
	shaper *text.Shaper
	mask   rune
	// alignment and alignWidth are the values the lines are aligned with.
	alignment  text.Alignment
	alignWidth int

	// bounds is the logical bounding box of the text.
	bounds image.Rectangle

	// The remaining fields are kept to reuse their memory.
	scratchText  []byte
	scratchIndex glyphIndex
	newParas     []*paragraph
	graphemes    graphemeReader
	masked       maskReader
}

// paragraph is an index of a paragraph. Its runes, lines and bytes are counted
// from the start of the paragraph. The Y coordinates are relative to the first
// baseline and the X coordinates are relative to the start of the line, before
// alignment.
type paragraph struct {
	glyphIndex
	// aligned holds the alignment of every line in glyphIndex.lines.
	aligned []lineAlign
	// graphemes holds the grapheme cluster boundaries, in runes. It includes
	// both the start and the end of the paragraph, unless the paragraph is empty.
	graphemes []int
	// offsets is an index of rune index to byte offsets, filled on demand.
	offsets []offEntry
	// runes and bytes are the size of the paragraph.
	runes, bytes int
	// ascent is the ascent of the first line.
	ascent int
	// height is the distance to the first baseline from the baseline before it.
	height int
	// width is the width needed for the widest line.
	width int
	// atOrigin is set if the lines are at X coordinate 0 when aligned to the
	// start.
	atOrigin bool
	// minY and maxY are the vertical bounds.
	minY, maxY int
}

// lineAlign describes the alignment of a line.
type lineAlign struct {
	width     fixed.Int26_6
	direction system.TextDirection
	// x is the X coordinate of the line.
	x fixed.Int26_6
}

// paragraphSpan is the position of a paragraph in the text.
type paragraphSpan struct {
	// runes, bytes, lines and graphemes count what is before the paragraph.
	runes, bytes, lines, graphemes int
	// y is the coordinate of the first baseline.
	y int
	// width is a copy of paragraph.width.
	width int
	// minX and maxX are the horizontal bounds of the aligned paragraph.
	minX, maxX int
	// minY and maxY are copies of the paragraph fields.
	minY, maxY int
}

// layout indexes the text of src. It reuses the paragraphs that are the same as
// in the text indexed before.
func (t *textIndex) layout(lt *text.Shaper, params text.Parameters, mask rune, src textSource) {
	newText := readSource(src, t.scratchText)
	alignment, minWidth := params.Alignment, params.MinWidth
	key := params
	key.Alignment, key.MinWidth = 0, 0
	// The number of lines before a paragraph determines whether it is
	// truncated.
	whole := lt == nil || params.MaxLines > 0
	reuse := len(t.paragraphs) > 0 && !whole && !t.whole &&
		lt == t.shaper && key == t.params && mask == t.mask
	// Replace the paragraphs [first,last) with those of the bytes [start,end)
	// of the new text.
	first, last := 0, len(t.paragraphs)
	start, end := 0, len(newText)
	if reuse {
		first, last, start, end = t.diff(newText)
	}
	t.scratchText, t.text = t.text, newText
	t.shaper, t.params, t.mask, t.whole = lt, key, mask, whole

	paras := t.newParas[:0]
	if start < end || last == len(t.paragraphs) {
		paras = t.layoutParagraphs(paras, t.paragraphs[first:last], params, newText[start:end], end == len(newText))
	}
	realign := !reuse || alignment != t.alignment
	t.alignment = alignment
	t.splice(first, last, paras)
	clear(paras)
	t.newParas = paras[:0]

	alignWidth := minWidth
	for i := range t.spans {
		alignWidth = max(alignWidth, t.spans[i].width)
	}
	realign = realign || alignWidth != t.alignWidth
	t.alignWidth = alignWidth
	if realign {
		t.align(0, len(t.paragraphs))
	} else {
		t.align(first, first+len(paras))
	}
	// The origin is always part of the bounds.
	t.bounds = image.Rectangle{}
	for i := range t.spans {
		s := &t.spans[i]
		t.bounds.Min.X = min(t.bounds.Min.X, s.minX)
		t.bounds.Max.X = max(t.bounds.Max.X, s.maxX)
		t.bounds.Min.Y = min(t.bounds.Min.Y, s.y+s.minY)
		t.bounds.Max.Y = max(t.bounds.Max.Y, s.y+s.maxY)
	}
}

// readSource reads all of src, using the memory of buf if it is large enough.
func readSource(src textSource, buf []byte) []byte {
	size := int(src.Size())
	buf = slices.Grow(buf[:0], size)[:size]
	n, _ := io.ReadFull(io.NewSectionReader(src, 0, int64(size)), buf)
	return buf[:n]
}

// diff compares the indexed text with newText. It returns the range of
// paragraphs to replace, and the range of bytes in newText to replace them with.
func (t *textIndex) diff(newText []byte) (first, last, start, end int) {
	prefix := commonPrefix(t.text, newText)
	suffix := commonSuffix(t.text[prefix:], newText[prefix:])

	// Keep the paragraphs that end within the prefix. The last paragraph has no
	// newline, so it may not be a complete paragraph of the new text.
	final := len(t.paragraphs) - 1
	first = sort.Search(final, func(i int) bool {
		return t.spans[i+1].bytes > prefix
	})
	start = t.spans[first].bytes

	// Keep the paragraphs that start within the suffix, if they start a
	// paragraph of the new text as well.
	delta := len(newText) - len(t.text)
	last = first + sort.Search(len(t.spans)-first, func(i int) bool {
		return t.spans[first+i].bytes >= len(t.text)-suffix
	})
	if last < len(t.spans) {
		if off := t.spans[last].bytes + delta; off < start || off > 0 && newText[off-1] != '\n' {
			last++
		}
	}
	// The metrics of an empty last paragraph are those of the paragraph before
	// it, so it can't be kept unless that is kept too.
	if last >= final && t.paragraphs[final].bytes == 0 {
		last = final + 1
	}
	if last <= final {
		return first, last, start, t.spans[last].bytes + delta
	}
	last = final + 1
	if start == len(newText) && first > 0 {
		first--
		start = t.spans[first].bytes
	}
	return first, last, start, len(newText)
}

// diffBlock is the number of bytes compared at once.
const diffBlock = 1024

// commonPrefix returns the length of the longest common prefix of a and b.
func commonPrefix(a, b []byte) int {
	n := min(len(a), len(b))
	i := 0
	for i+diffBlock <= n && bytes.Equal(a[i:i+diffBlock], b[i:i+diffBlock]) {
		i += diffBlock
	}
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

// commonSuffix returns the length of the longest common suffix of a and b.
func commonSuffix(a, b []byte) int {
	n := min(len(a), len(b))
	a, b = a[len(a)-n:], b[len(b)-n:]
	i := n
	for i >= diffBlock && bytes.Equal(a[i-diffBlock:i], b[i-diffBlock:i]) {
		i -= diffBlock
	}
	for i > 0 && a[i-1] == b[i-1] {
		i--
	}
	return n - i
}

// layoutParagraphs lays out txt and appends its paragraphs to dst. The memory of
// the paragraphs in old is reused. If final is not set, txt is followed by more
// paragraphs.
func (t *textIndex) layoutParagraphs(dst, old []*paragraph, params text.Parameters, txt []byte, final bool) []*paragraph {
	idx := &t.scratchIndex
	idx.reset()
	t.graphemes.SetSource(bytes.NewReader(txt))
	// runes and bytes are the start of the current paragraph in txt.
	runes, off := 0, 0
	add := func(p *paragraph) {
		p.glyphs = append(p.glyphs[:0], idx.glyphs...)
		p.positions = append(p.positions[:0], idx.positions...)
		p.lines = append(p.lines[:0], idx.lines...)
		p.truncated = idx.truncated
		p.runes = idx.pos.runes
		p.offsets = p.offsets[:0]
		p.graphemes = p.graphemes[:0]
		for g := t.graphemes.Graphemes(); len(g) > 0; g = t.graphemes.Graphemes() {
			if len(p.graphemes) > 0 {
				// The start is the end of the paragraph before.
				g = g[1:]
			}
			for _, r := range g {
				p.graphemes = append(p.graphemes, r-runes)
			}
			if !t.whole {
				break
			}
		}
		p.bytes = len(txt) - off
		if !t.whole {
			if i := bytes.IndexByte(txt[off:], '\n'); i != -1 {
				p.bytes = i + 1
			}
		}
		runes += p.runes
		off += p.bytes
		dst = append(dst, p)
		idx.reset()
	}
	next := func() *paragraph {
		if n := len(dst); n < len(old) {
			p := old[n]
			*p = paragraph{
				glyphIndex: p.glyphIndex,
				aligned:    p.aligned[:0],
				graphemes:  p.graphemes,
				offsets:    p.offsets,
				atOrigin:   true,
			}
			return p
		}
		return &paragraph{atOrigin: true}
	}
	p := next()
	if t.shaper == nil {
		// Make a fake glyph for every rune.
		for range utf8.RuneCount(txt) {
			idx.Glyph(text.Glyph{Runes: 1, Flags: text.FlagClusterBreak})
		}
		add(p)
		return dst
	}

	var r io.Reader = bytes.NewReader(txt)
	if t.mask != 0 {
		t.masked.Reset(r, t.mask)
		r = &t.masked
	}
	t.shaper.Layout(params, r)
	var line lineAlign
	var x fixed.Int26_6
	baseline, nlines, height := 0, 0, 0
	startOfLine := true
	for {
		g, ok := t.shaper.NextGlyph()
		if !ok {
			break
		}
		if startOfLine {
			startOfLine = false
			m, ok := t.shaper.LineMetrics(nlines)
			if !ok {
				if !final {
					// The line belongs to the paragraph that follows txt.
					return dst
				}
				// This is the empty line after a newline.
				m = text.LineMetrics{X: g.X, Height: height, Direction: line.direction}
			}
			nlines++
			x, height = m.X, m.Height
			line = lineAlign{width: m.Width, direction: m.Direction}
			if len(p.aligned) == 0 {
				baseline = int(g.Y)
				p.height = height
				p.ascent = g.Ascent.Ceil()
			}
			p.aligned = append(p.aligned, line)
			p.width = max(p.width, m.Width.Ceil())
			p.atOrigin = p.atOrigin && m.Direction.Progression() == system.FromOrigin
		}
		// The flag depends on the text before the paragraph, and the
		// paragraph may be reused where that differs. Nothing reads it.
		g.Flags &^= text.FlagParagraphStart
		g.X -= x
		g.Y -= int32(baseline)
		p.minY = min(p.minY, int(g.Y)-g.Ascent.Ceil())
		p.maxY = max(p.maxY, int(g.Y)+g.Descent.Ceil())
		idx.Glyph(g)
		startOfLine = g.Flags&text.FlagLineBreak != 0
		if g.Flags&text.FlagParagraphBreak != 0 && !t.whole {
			add(p)
			p = next()
		}
	}
	if len(idx.glyphs) > 0 {
		add(p)
	}
	return dst
}

// splice replaces the paragraphs [first,last) and moves those after them.
func (t *textIndex) splice(first, last int, paras []*paragraph) {
	t.paragraphs = slices.Replace(t.paragraphs, first, last, paras...)
	if n := len(paras) - (last - first); n > 0 {
		t.spans = slices.Insert(t.spans, last, make([]paragraphSpan, n)...)
	} else {
		t.spans = slices.Delete(t.spans, last+n, last)
	}
	next := first + len(paras)
	for i := first; i < next; i++ {
		p := t.paragraphs[i]
		t.spans[i] = t.spanAfter(i)
		t.spans[i].width, t.spans[i].minY, t.spans[i].maxY = p.width, p.minY, p.maxY
	}
	if next == len(t.spans) {
		return
	}
	d, old := t.spanAfter(next), t.spans[next]
	d.runes -= old.runes
	d.bytes -= old.bytes
	d.lines -= old.lines
	d.graphemes -= old.graphemes
	d.y -= old.y
	if d == (paragraphSpan{}) {
		return
	}
	for i := next; i < len(t.spans); i++ {
		s := &t.spans[i]
		s.runes += d.runes
		s.bytes += d.bytes
		s.lines += d.lines
		s.graphemes += d.graphemes
		s.y += d.y
	}
}

// spanAfter returns the position of paragraph i, computed from the paragraph
// before it. The other fields of the span are zero.
func (t *textIndex) spanAfter(i int) paragraphSpan {
	if i == 0 {
		return paragraphSpan{y: t.paragraphs[0].ascent}
	}
	s, p := t.spans[i-1], t.paragraphs[i-1]
	y := s.y + t.paragraphs[i].height
	if n := len(p.lines); n > 0 {
		y += p.lines[n-1].yOff
	}
	return paragraphSpan{
		runes: s.runes + p.runes,
		bytes: s.bytes + p.bytes,
		lines: s.lines + len(p.lines),
		// The end of a paragraph is the start of the next.
		graphemes: s.graphemes + max(len(p.graphemes)-1, 0),
		y:         y,
	}
}

// align aligns the lines of the paragraphs [first,last).
func (t *textIndex) align(first, last int) {
	for i := first; i < last; i++ {
		p, s := t.paragraphs[i], &t.spans[i]
		s.minX, s.maxX = 0, 0
		glyphs := p.glyphs
		for i, l := range p.lines {
			var x fixed.Int26_6
			if !p.atOrigin || t.alignment != text.Start {
				a := &p.aligned[i]
				a.x = t.alignment.Align(a.direction, a.width, t.alignWidth)
				x = a.x
			} else {
				p.aligned[i].x = 0
			}
			minX := (x + l.xOff).Floor()
			if minX < s.minX {
				// Glyphs entirely to the left of the origin are not visible.
				minX = 0
				for _, g := range glyphs[:l.glyphs] {
					if (x + g.X + g.Advance).Ceil() >= 0 {
						minX = min(minX, (x + g.X).Floor())
					}
				}
			}
			s.minX = min(s.minX, minX)
			s.maxX = max(s.maxX, (x + l.getLineEnd()).Ceil())
			glyphs = glyphs[l.glyphs:]
		}
	}
}

// baseline returns the Y coordinate of the first baseline.
func (t *textIndex) baseline() int {
	if len(t.spans) == 0 {
		return 0
	}
	return t.spans[0].y
}

// isTruncated reports whether the shaper truncated the text.
func (t *textIndex) isTruncated() bool {
	return t.whole && len(t.paragraphs) > 0 && t.paragraphs[0].truncated
}

// lineCount returns the number of lines.
func (t *textIndex) lineCount() int {
	n := len(t.spans)
	if n == 0 {
		return 0
	}
	return t.spans[n-1].lines + len(t.paragraphs[n-1].lines)
}

// line returns the metrics of a line.
func (t *textIndex) line(line int) lineInfo {
	i := t.paragraphAtLine(line)
	s, p := &t.spans[i], t.paragraphs[i]
	l := p.lines[line-s.lines]
	l.xOff += p.aligned[line-s.lines].x
	l.yOff += s.y
	return l
}

// indexPos identifies a position in a textIndex.
type indexPos struct {
	paragraph, position int
}

// at returns the position at i, in the coordinates of the text.
func (t *textIndex) at(i indexPos) combinedPos {
	s, p := &t.spans[i.paragraph], t.paragraphs[i.paragraph]
	pos := p.positions[i.position]
	if line := pos.lineCol.line; line < len(p.aligned) {
		pos.x += p.aligned[line].x
	}
	pos.runes += s.runes
	pos.lineCol.line += s.lines
	pos.y += s.y
	return pos
}

// next returns the position after i, if any.
func (t *textIndex) next(i indexPos) (indexPos, bool) {
	if i.position+1 < len(t.paragraphs[i.paragraph].positions) {
		i.position++
		return i, true
	}
	if i.paragraph+1 < len(t.paragraphs) {
		return indexPos{paragraph: i.paragraph + 1}, true
	}
	return i, false
}

// end returns the last position. The text must not be empty.
func (t *textIndex) end() indexPos {
	n := len(t.paragraphs) - 1
	return indexPos{paragraph: n, position: len(t.paragraphs[n].positions) - 1}
}

// empty reports whether there are no positions, which is the case for an empty
// text without a shaper.
func (t *textIndex) empty() bool {
	return len(t.paragraphs) == 0 || len(t.paragraphs[0].positions) == 0
}

// lastSpan returns the last paragraph for which before is true, or the first
// paragraph.
func (t *textIndex) lastSpan(before func(s *paragraphSpan) bool) int {
	i := sort.Search(len(t.spans), func(i int) bool {
		return !before(&t.spans[i])
	})
	return max(i-1, 0)
}

func (t *textIndex) paragraphAtLine(line int) int {
	return t.lastSpan(func(s *paragraphSpan) bool { return s.lines <= line })
}

func (t *textIndex) paragraphAtRune(r int) int {
	return t.lastSpan(func(s *paragraphSpan) bool { return s.runes <= r })
}

// closestToRune returns the first position at or after a rune, or the last
// position if there is none.
func (t *textIndex) closestToRune(runeIdx int) (combinedPos, indexPos) {
	if t.empty() {
		return combinedPos{}, indexPos{}
	}
	i := t.paragraphAtRune(runeIdx)
	runeIdx -= t.spans[i].runes
	pos, j := t.paragraphs[i].closestToRune(runeIdx)
	idx := indexPos{paragraph: i, position: j}
	if pos.runes < runeIdx {
		idx, _ = t.next(idx)
	}
	return t.at(idx), idx
}

// incrementPosition returns the next position after pos (if any). Pos _must_ be
// an unmodified position acquired from one of the closest* methods. If eof is
// true, there was no next position.
func (t *textIndex) incrementPosition(pos combinedPos) (next combinedPos, eof bool) {
	candidate, idx := t.closestToRune(pos.runes)
	for candidate != pos {
		var ok bool
		if idx, ok = t.next(idx); !ok {
			break
		}
		candidate = t.at(idx)
	}
	idx, ok := t.next(idx)
	if !ok {
		return candidate, true
	}
	return t.at(idx), false
}

// closestToLineCol returns the first position at or after a line and column. If
// the line is too short, it returns the last position of the line, moved to the
// end of the line.
func (t *textIndex) closestToLineCol(lineCol screenPos) combinedPos {
	if t.empty() {
		return combinedPos{}
	}
	i := t.paragraphAtLine(lineCol.line)
	p := t.paragraphs[i]
	local := lineCol
	local.line -= t.spans[i].lines
	j := sort.Search(len(p.positions), func(j int) bool {
		pos := p.positions[j].lineCol
		return pos.line > local.line || (pos.line == local.line && pos.col >= local.col)
	})
	if j == len(p.positions) && i == len(t.paragraphs)-1 {
		return t.at(t.end())
	}
	if j == len(p.positions) || p.positions[j].lineCol.line > local.line {
		if i > 0 || j > 0 {
			if j == 0 {
				// Not reached for valid lines.
				return t.at(indexPos{paragraph: i})
			}
			prior := t.at(indexPos{paragraph: i, position: j - 1})
			prior.x = t.line(lineCol.line).getLineEnd()
			return prior
		}
	}
	return t.at(indexPos{paragraph: i, position: j})
}

// closestToXY returns the position closest to a point. If the end of the line is
// closer than any position, it returns the start of the next line and true.
func (t *textIndex) closestToXY(x fixed.Int26_6, y int) (pos combinedPos, atEndOfLine bool) {
	if t.empty() {
		return combinedPos{}, false
	}
	reaches := func(s *paragraphSpan, pos *combinedPos) bool {
		return s.y+pos.y+pos.descent.Round() >= y
	}
	i := sort.Search(len(t.paragraphs), func(i int) bool {
		positions := t.paragraphs[i].positions
		return reaches(&t.spans[i], &positions[len(positions)-1])
	})
	// If the text is too short, return the last position.
	if i == len(t.paragraphs) {
		return t.at(t.end()), false
	}
	p := t.paragraphs[i]
	j := sort.Search(len(p.positions), func(j int) bool {
		return reaches(&t.spans[i], &p.positions[j])
	})
	// Find the best X coordinate.
	line := p.positions[j].lineCol.line
	if line < len(p.aligned) {
		x -= p.aligned[line].x
	}
	closest := j
	closestDist := dist(p.positions[j].x, x)
	// NOTE(whereswaldon): there isn't a simple way to accelerate this. Bidi text means that the x coordinates
	// for positions have no fixed relationship. In the future, we can consider sorting the positions
	// on a line by their x coordinate and caching that. It'll be a one-time O(nlogn) per line, but
	// subsequent uses of this function for that line become O(logn). Right now it's always O(n).
	for j := j + 1; j < len(p.positions) && p.positions[j].lineCol.line == line; j++ {
		distance := dist(p.positions[j].x, x)
		// If we are *really* close to the current position candidate, just choose it.
		if distance.Round() == 0 {
			return t.at(indexPos{paragraph: i, position: j}), false
		}
		if distance < closestDist {
			closestDist = distance
			closest = j
		}
	}
	idx := indexPos{paragraph: i, position: closest}
	if next, ok := t.next(idx); ok {
		lastOfLine := next.paragraph != i || p.positions[next.position].lineCol.line > line
		if lastOfLine && dist(p.lines[line].getLineEnd(), x) < closestDist {
			return t.at(next), true
		}
	}
	return t.at(idx), false
}

// lineAtY returns the first line that reaches y.
func (t *textIndex) lineAtY(y int) int {
	reaches := func(s *paragraphSpan, l *lineInfo) bool {
		return l.descent.Ceil()+l.yOff+s.y >= y
	}
	i := sort.Search(len(t.paragraphs), func(i int) bool {
		lines := t.paragraphs[i].lines
		return len(lines) > 0 && reaches(&t.spans[i], &lines[len(lines)-1])
	})
	if i == len(t.paragraphs) {
		return t.lineCount()
	}
	lines := t.paragraphs[i].lines
	return t.spans[i].lines + sort.Search(len(lines), func(j int) bool {
		return reaches(&t.spans[i], &lines[j])
	})
}

// glyphsFrom iterates over the glyphs from the start of a line to the end of the
// text.
func (t *textIndex) glyphsFrom(line int) iter.Seq[text.Glyph] {
	return func(yield func(text.Glyph) bool) {
		if line >= t.lineCount() {
			return
		}
		for i := t.paragraphAtLine(line); i < len(t.paragraphs); i++ {
			s, p := &t.spans[i], t.paragraphs[i]
			glyphs := p.glyphs
			for j, l := range p.lines {
				if s.lines+j >= line {
					for _, g := range glyphs[:l.glyphs] {
						g.X += p.aligned[j].x
						g.Y += int32(s.y)
						if !yield(g) {
							return
						}
					}
				}
				glyphs = glyphs[l.glyphs:]
			}
		}
	}
}

// moveByGraphemes returns the grapheme cluster boundary that is a number of
// clusters away from the first boundary at or after a rune.
func (t *textIndex) moveByGraphemes(runeIdx, clusters int) int {
	n := len(t.spans)
	if n == 0 {
		return runeIdx
	}
	// last is the index of the boundary at the end of the text.
	last := t.spans[n-1].graphemes + max(len(t.paragraphs[n-1].graphemes)-1, 0)
	if last == 0 {
		return runeIdx
	}
	i := t.paragraphAtRune(runeIdx)
	p := t.paragraphs[i]
	g, _ := slices.BinarySearch(p.graphemes, runeIdx-t.spans[i].runes)
	g = min(max(t.spans[i].graphemes+g+clusters, 0), last)
	i = t.lastSpan(func(s *paragraphSpan) bool { return s.graphemes <= g })
	for i > 0 && len(t.paragraphs[i].graphemes) == 0 {
		// The boundary is the end of the paragraph before.
		i--
	}
	return t.spans[i].runes + t.paragraphs[i].graphemes[g-t.spans[i].graphemes]
}

// byteOffset returns the byte offset of a rune, limited to the size of the text.
func (t *textIndex) byteOffset(r int) int {
	if len(t.spans) == 0 {
		return 0
	}
	i := t.paragraphAtRune(r)
	s, p := &t.spans[i], t.paragraphs[i]
	r = max(r-s.runes, 0)
	const runesPerIndexEntry = 50
	if len(p.offsets) == 0 {
		p.offsets = append(p.offsets, offEntry{})
	}
	entry := p.offsets[min(r/runesPerIndexEntry, len(p.offsets)-1)]
	txt := t.text[s.bytes : s.bytes+p.bytes]
	for entry.runes < r && entry.bytes < len(txt) {
		_, n := utf8.DecodeRune(txt[entry.bytes:])
		entry.bytes += n
		entry.runes++
		if entry.runes == len(p.offsets)*runesPerIndexEntry {
			p.offsets = append(p.offsets, entry)
		}
	}
	return s.bytes + entry.bytes
}

// locate returns highlight regions covering the glyphs that represent the runes in
// [startRune,endRune). If the rects parameter is non-nil, locate will use it to
// return results instead of allocating, provided that there is enough capacity.
// The returned regions have their Bounds specified relative to the provided
// viewport.
func (t *textIndex) locate(viewport image.Rectangle, startRune, endRune int, rects []Region) []Region {
	if startRune > endRune {
		startRune, endRune = endRune, startRune
	}
	rects = rects[:0]
	caretStart, _ := t.closestToRune(startRune)
	caretEnd, _ := t.closestToRune(endRune)

	lines := t.lineCount()
	// Skip the lines above the viewport.
	for lineIdx := max(caretStart.lineCol.line, t.lineAtY(viewport.Min.Y)); lineIdx < lines; lineIdx++ {
		if lineIdx > caretEnd.lineCol.line {
			break
		}
		pos := t.closestToLineCol(screenPos{line: lineIdx})
		if int(pos.y)+pos.descent.Ceil() < viewport.Min.Y {
			continue
		}
		if int(pos.y)-pos.ascent.Ceil() > viewport.Max.Y {
			break
		}
		line := t.line(lineIdx)
		if lineIdx > caretStart.lineCol.line && lineIdx < caretEnd.lineCol.line {
			startX := line.xOff
			endX := startX + line.width
			// The entire line is selected.
			rects = append(rects, makeRegion(line, pos.y, startX, endX))
			continue
		}
		selectionStart := caretStart
		selectionEnd := caretEnd
		if lineIdx != caretStart.lineCol.line {
			// This line does not contain the beginning of the selection.
			selectionStart = t.closestToLineCol(screenPos{line: lineIdx})
		}
		if lineIdx != caretEnd.lineCol.line {
			// This line does not contain the end of the selection.
			selectionEnd = t.closestToLineCol(screenPos{line: lineIdx, col: math.MaxInt})
		}

		var (
			startX, endX fixed.Int26_6
			eof          bool
		)
	lineLoop:
		for !eof {
			startX = selectionStart.x
			if selectionStart.runIndex == selectionEnd.runIndex {
				// Commit selection.
				endX = selectionEnd.x
				rects = append(rects, makeRegion(line, pos.y, startX, endX))
				break
			} else {
				currentDirection := selectionStart.towardOrigin
				previous := selectionStart
			runLoop:
				for !eof {
					// Increment the start position until the next logical run.
					for startRun := selectionStart.runIndex; selectionStart.runIndex == startRun; {
						previous = selectionStart
						selectionStart, eof = t.incrementPosition(selectionStart)
						if eof {
							endX = selectionStart.x
							rects = append(rects, makeRegion(line, pos.y, startX, endX))
							break runLoop
						}
					}
					if selectionStart.towardOrigin != currentDirection {
						endX = previous.x
						rects = append(rects, makeRegion(line, pos.y, startX, endX))
						break
					}
					if selectionStart.runIndex == selectionEnd.runIndex {
						// Commit selection.
						endX = selectionEnd.x
						rects = append(rects, makeRegion(line, pos.y, startX, endX))
						break lineLoop
					}
				}
			}
		}
	}
	for i := range rects {
		rects[i].Bounds = rects[i].Bounds.Sub(viewport.Min)
	}
	return rects
}
