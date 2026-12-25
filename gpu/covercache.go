// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"image"
	"os"

	"gioui.org/gpu/internal/driver"
	"gioui.org/internal/f32"
)

// cacheCovers keeps the coverage of small clip paths in an atlas from one
// frame to the next, so a path that comes back unchanged, or moved by
// whole pixels, is not stenciled again. Set GIO_NOCOVERCACHE=1 to
// stencil every path every frame, for comparison.
var cacheCovers = os.Getenv("GIO_NOCOVERCACHE") == ""

const (
	// coverCacheBase is added to the page index of placements in the
	// coverage cache, to tell them from placements in the per frame
	// atlases.
	coverCacheBase = 1 << 16
	// coverCacheMax is the largest width and height of a cached path.
	// Larger paths are rare, and would fill the atlas quickly.
	coverCacheMax = 256
	// coverCachePage is the width and height of the cache atlas.
	coverCachePage = 2048
)

// coverCache is an atlas of path coverage that lasts between frames.
// Space is never reused while the atlas lives: when it is full, every
// entry is dropped and the atlas is cleared.
type coverCache struct {
	pages   []coverPage
	packer  packer
	entries map[coverKey]coverEntry
	// seen and lastSeen hold the paths drawn in this and the last frame
	// that are not cached yet. A path is cached the second frame in a
	// row it appears, so paths whose key changes every frame don't use
	// up the atlas.
	seen, lastSeen map[coverKey]struct{}
	// frame counts frames, and lastReset is the frame of the last reset.
	frame, lastReset int
	// pausedUntil stops new entries until that frame. When the paths of
	// a frame keep overflowing the atlas, caching only costs extra
	// clears.
	pausedUntil int
}

type coverEntry struct {
	place placement
	// used is set when the entry was drawn in the current frame.
	used bool
}

type coverPage struct {
	fbo FBO
	// clear is set while the page must be cleared before use.
	clear bool
}

// coverKey identifies the coverage of a path: the path and its transform,
// its offset relative to its clip area and the size of the clip area.
type coverKey struct {
	path opKey
	off  f32.Point
	size image.Point
}

// Path cache states.
const (
	coverNone = iota
	// coverHit marks a path whose coverage is already in the cache.
	coverHit
	// coverNew marks a path placed in the cache this frame, which must
	// be stenciled there.
	coverNew
)

func pathCoverKey(p *pathOp) coverKey {
	return coverKey{
		path: p.pathKey,
		off:  p.off.Sub(f32.Pt(float32(p.clip.Min.X), float32(p.clip.Min.Y))),
		size: p.clip.Size(),
	}
}

func (c *coverCache) fbo(idx int) FBO {
	return c.pages[idx-coverCacheBase].fbo
}

// reset drops every entry and schedules the pages for clearing.
func (c *coverCache) reset() {
	if c.lastReset > 0 && c.frame-c.lastReset <= 2 {
		// The atlas overflowed in frames close together: the frames
		// use more paths than it holds.
		c.pausedUntil = c.frame + 120
	}
	c.lastReset = c.frame
	clear(c.entries)
	c.packer.clear()
	for i := range c.pages {
		c.pages[i].clear = true
	}
}

// add allocates space for a path of size s, adding a page if there is
// room for none.
func (c *coverCache) add(ctx driver.Device, s image.Point) (placement, bool) {
	if c.packer.maxDims == (image.Point{}) {
		d := min(coverCachePage, ctx.Caps().MaxTextureSize)
		c.packer.maxDims = image.Pt(d, d)
	}
	if p, ok := c.packer.tryAdd(s); ok {
		p.Idx += coverCacheBase
		return p, true
	}
	// One page is enough for the paths of a typical frame.
	if len(c.packer.sizes) > 0 {
		return placement{}, false
	}
	c.packer.newPage()
	if len(c.pages) == 0 {
		d := c.packer.maxDims
		tex, err := ctx.NewTexture(driver.TextureFormatFloat, d.X, d.Y, driver.FilterNearest, driver.FilterNearest,
			driver.BufferBindingTexture|driver.BufferBindingFramebuffer)
		if err != nil {
			panic(err)
		}
		c.pages = append(c.pages, coverPage{fbo: FBO{size: d, tex: tex}, clear: true})
	}
	p, ok := c.packer.tryAdd(s)
	p.Idx += coverCacheBase
	return p, ok
}

func (c *coverCache) release() {
	for _, p := range c.pages {
		p.fbo.tex.Release()
	}
	c.pages = nil
	c.packer.clear()
	clear(c.entries)
}

// placeCovers looks up the paths of a frame in the coverage cache,
// and places paths that came back from the last frame in it. It marks
// each path with its cache state, and returns false for paths that must
// go in the per frame atlases.
func (r *renderer) placeCovers(ops []*pathOp) {
	c := &r.pather.stenciler.covers
	if c.entries == nil {
		c.entries = make(map[coverKey]coverEntry)
		c.seen = make(map[coverKey]struct{})
		c.lastSeen = make(map[coverKey]struct{})
	}
	c.seen, c.lastSeen = c.lastSeen, c.seen
	clear(c.seen)
	// Drop entries not drawn in the last frame, as Gio's path cache
	// drops their vertices. A key names an operation in an op.Ops by
	// address, position and version, so a new op.Ops can later reuse the
	// key of one that is gone.
	for k, e := range c.entries {
		if !e.used {
			delete(c.entries, k)
			continue
		}
		e.used = false
		c.entries[k] = e
	}
	c.frame++
	full := c.frame < c.pausedUntil
	for attempt := 0; attempt < 2; attempt++ {
		retry := false
		for _, p := range ops {
			p.cover = coverNone
			sz := p.clip.Size()
			if p.clip.Empty() || sz.X > coverCacheMax || sz.Y > coverCacheMax {
				continue
			}
			k := pathCoverKey(p)
			if e, ok := c.entries[k]; ok {
				e.used = true
				c.entries[k] = e
				p.place = e.place
				p.cover = coverHit
				continue
			}
			if _, ok := c.lastSeen[k]; !ok || full {
				c.seen[k] = struct{}{}
				continue
			}
			place, ok := c.add(r.ctx, sz)
			if !ok {
				if attempt == 0 {
					// Start over with an empty atlas.
					c.reset()
					retry = true
					break
				}
				full = true
				c.seen[k] = struct{}{}
				continue
			}
			c.entries[k] = coverEntry{place: place, used: true}
			p.place = place
			p.cover = coverNew
		}
		if !retry {
			return
		}
	}
}

// stencilCovers stencils the paths placed in the coverage cache this
// frame.
func (r *renderer) stencilCovers(pathCache *opCache, ops []*pathOp) {
	c := &r.pather.stenciler.covers
	for i := range c.pages {
		pg := &c.pages[i]
		idx := coverCacheBase + i
		begun := false
		for _, p := range ops {
			if p.cover != coverNew || p.place.Idx != idx {
				continue
			}
			if !begun {
				begun = true
				d := driver.LoadDesc{Action: driver.LoadActionKeep}
				if pg.clear {
					d.Action = driver.LoadActionClear
					pg.clear = false
				}
				r.ctx.BeginRenderPass(pg.fbo.tex, d)
				r.ctx.BindPipeline(r.pather.stenciler.pipeline.pipeline.pipeline)
				r.ctx.BindIndexBuffer(r.pather.stenciler.indexBuf)
			}
			v, _ := pathCache.get(p.pathKey)
			r.pather.stencilPath(p.clip, p.off, p.place.Pos, v.data)
		}
		if begun {
			r.ctx.EndRenderPass()
		}
	}
}
