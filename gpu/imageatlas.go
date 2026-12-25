// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"image"
	"math"
	"os"

	"gioui.org/gpu/internal/driver"
	"gioui.org/internal/f32"
)

// atlasImages puts small images, such as icons, side by side in a shared
// texture, so that draws of different images can be merged into one draw
// call. Set GIO_NOIMAGEATLAS=1 to give every image its own texture, for
// comparison.
var atlasImages = os.Getenv("GIO_NOIMAGEATLAS") == ""

const (
	// imageAtlasMax is the largest width and height of an image in the
	// atlas.
	imageAtlasMax = 128
	// imageAtlasPage is the width and height of the atlas texture.
	imageAtlasPage = 1024
)

// imageAtlas is a texture that holds small images. Every image has a
// border of copied edge pixels, so sampling near its edge gives the same
// colors as a texture of its own, which repeats its edge. Space is never
// reused while the atlas lives: when it is full, every entry is dropped
// and the atlas is filled again.
//
// The atlas has no mipmaps, so it serves only draws that don't shrink
// the image; those never use the mipmaps of an image's own texture.
type imageAtlas struct {
	tex     driver.Texture
	size    image.Point
	packer  packer
	entries map[textureCacheKey]image.Point
	// frame counts frames, and lastReset is the frame of the last reset.
	frame, lastReset int
	// pausedUntil stops new entries until that frame, after resets in
	// frames close together.
	pausedUntil int
	// use holds, for every operation of the frame, the position of its
	// image in the atlas, or (-1, -1).
	use []image.Point
	tmp *image.RGBA
}

func (a *imageAtlas) release() {
	if a.tex != nil {
		a.tex.Release()
		a.tex = nil
	}
	a.packer.clear()
	clear(a.entries)
}

func (a *imageAtlas) reset() {
	if a.lastReset > 0 && a.frame-a.lastReset <= 2 {
		a.pausedUntil = a.frame + 120
	}
	a.lastReset = a.frame
	a.packer.clear()
	clear(a.entries)
}

// add uploads src to the atlas and returns the position of its top left
// pixel.
func (a *imageAtlas) add(ctx driver.Device, key textureCacheKey, src *image.RGBA) (image.Point, bool) {
	if a.tex == nil {
		d := min(imageAtlasPage, ctx.Caps().MaxTextureSize)
		tex, err := ctx.NewTexture(driver.TextureFormatSRGBA, d, d, driver.FilterLinear, driver.FilterLinear, driver.BufferBindingTexture)
		if err != nil {
			panic(err)
		}
		a.tex, a.size = tex, image.Pt(d, d)
		a.packer.maxDims = a.size
	}
	sz := src.Bounds().Size()
	if len(a.packer.sizes) == 0 {
		a.packer.newPage()
	}
	place, ok := a.packer.tryAdd(sz.Add(image.Pt(2, 2)))
	if !ok {
		return image.Point{}, false
	}
	// Copy src with a border of its edge pixels.
	b := image.Rectangle{Max: sz.Add(image.Pt(2, 2))}
	if a.tmp == nil || a.tmp.Rect.Dx() < b.Dx() || a.tmp.Rect.Dy() < b.Dy() {
		a.tmp = image.NewRGBA(image.Rectangle{Max: image.Pt(imageAtlasMax+2, imageAtlasMax+2)})
	}
	tmp := a.tmp.SubImage(b).(*image.RGBA)
	o := src.Bounds().Min
	for y := 0; y < b.Dy(); y++ {
		sy := min(max(y-1, 0), sz.Y-1)
		for x := 0; x < b.Dx(); x++ {
			sx := min(max(x-1, 0), sz.X-1)
			copy(tmp.Pix[tmp.PixOffset(x, y):][:4], src.Pix[src.PixOffset(o.X+sx, o.Y+sy):][:4])
		}
	}
	driver.UploadImage(a.tex, place.Pos, tmp)
	pos := place.Pos.Add(image.Pt(1, 1))
	a.entries[key] = pos
	return pos, true
}

// atlasable reports whether the image of img can be drawn from the atlas.
func atlasable(img *imageOp) bool {
	m := &img.material
	if m.material != materialTexture || m.data.filter != filterLinear {
		return false
	}
	sz := m.data.src.Bounds().Size()
	if sz.X > imageAtlasMax || sz.Y > imageAtlasMax || img.clip.Empty() {
		return false
	}
	// Texels per pixel along the clip area's x and y axes. The image's
	// own texture would only use its mipmaps above one.
	a, b, _, d, e, _ := m.uvTrans.Elems()
	cw, ch := float64(img.clip.Dx()), float64(img.clip.Dy())
	sx, sy := float64(sz.X), float64(sz.Y)
	tx := math.Hypot(float64(a)*sx/cw, float64(d)*sy/cw)
	ty := math.Hypot(float64(b)*sx/ch, float64(e)*sy/ch)
	return tx <= 1.001 && ty <= 1.001
}

// uploadImagesAtlas is uploadImages with small images in the atlas.
func (r *renderer) uploadImagesAtlas(cache *textureCache, ops []imageOp) {
	a := &r.images
	if a.entries == nil {
		a.entries = make(map[textureCacheKey]image.Point)
	}
	a.frame++
	paused := a.frame < a.pausedUntil
	a.use = a.use[:0]
	for range ops {
		a.use = append(a.use, image.Pt(-1, -1))
	}
	for attempt := 0; attempt < 2; attempt++ {
		retry := false
		for i := range ops {
			img := &ops[i]
			a.use[i] = image.Pt(-1, -1)
			if !atlasable(img) {
				continue
			}
			key := textureCacheKey{filter: img.material.data.filter, handle: img.material.data.handle}
			if pos, ok := a.entries[key]; ok {
				a.use[i] = pos
				continue
			}
			if paused {
				continue
			}
			pos, ok := a.add(r.ctx, key, img.material.data.src)
			if !ok {
				if attempt == 0 {
					a.reset()
					retry = true
					break
				}
				paused = true
				continue
			}
			a.use[i] = pos
		}
		if !retry {
			break
		}
	}
	as := f32.Pt(float32(a.size.X), float32(a.size.Y))
	for i := range ops {
		img := &ops[i]
		if img.material.material != materialTexture {
			continue
		}
		pos := a.use[i]
		if pos.X < 0 {
			img.material.tex = r.texHandle(cache, img.material.data)
			continue
		}
		sz := img.material.data.src.Bounds().Size()
		// Map the image's texture coordinates to its place in the atlas.
		toAtlas := f32.AffineId().
			Scale(f32.Point{}, f32.Pt(float32(sz.X)/as.X, float32(sz.Y)/as.Y)).
			Offset(f32.Pt(float32(pos.X)/as.X, float32(pos.Y)/as.Y))
		img.material.tex = a.tex
		img.material.uvTrans = toAtlas.Mul(img.material.uvTrans)
	}
}
