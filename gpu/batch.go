// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"image"
	"os"

	"gioui.org/gpu/internal/driver"
	"gioui.org/internal/byteslice"
	"gioui.org/internal/f32"
	"gioui.org/internal/f32color"
)

// batchDraws merges consecutive draws that use the same pipeline,
// textures and uniforms into a single draw call. The merged draws carry
// their positions and texture coordinates in a vertex buffer that is
// filled once per pass, and the shaders run with identity transforms,
// so the shaders themselves are unchanged. Set GIO_NOBATCH=1 to draw
// every operation on its own, for comparison.
var batchDraws = os.Getenv("GIO_NOBATCH") == ""

// batcher holds the per frame state of draw call merging.
type batcher struct {
	verts []float32
	cmds  []batchCmd
	icmds []isectCmd
	bufs  []batchBuf
	// next is the first buffer in bufs not yet used this frame.
	next int
	// pass is the vertex buffer of the prepared pass.
	pass driver.Buffer
}

type batchBuf struct {
	buf  driver.Buffer
	size int
}

// batchKey describes everything a merged draw shares: the pipeline and
// the uniforms and textures it is drawn with.
type batchKey struct {
	cover    bool
	material materialType
	color    f32color.RGBA
	color1   f32color.RGBA
	color2   f32color.RGBA
	opacity  float32
	tex      driver.Texture
	coverTex driver.Texture
}

type batchCmd struct {
	// op is the index of an operation drawn on its own, or -1 for a
	// merged draw.
	op           int
	key          batchKey
	first, count int
	// bounds covers every pixel the command draws.
	bounds image.Rectangle
	// verts are the vertices of a merged draw.
	verts []float32
}

// batchLookback is how many draws back an operation may move to join a
// draw with the same pipeline, textures and uniforms, as long as it
// overlaps none of the draws it moves past. Draws that don't overlap
// blend the same in any order.
const batchLookback = 32

type isectCmd struct {
	fbo          int
	tex          driver.Texture
	first, count int
}

// vertsPerQuad is the number of vertices a quad adds to a triangle strip
// of quads: its four corners and two repeated vertices that join it to
// the quad before with empty triangles.
const vertsPerQuad = 6

func (b *batcher) beginFrame() {
	b.next = 0
}

// upload copies the collected vertices to a vertex buffer that is not
// otherwise used this frame.
func (b *batcher) upload(ctx driver.Device) driver.Buffer {
	data := byteslice.Slice(b.verts)
	if b.next == len(b.bufs) {
		b.bufs = append(b.bufs, batchBuf{})
	}
	bb := &b.bufs[b.next]
	b.next++
	if bb.size < len(data) {
		if bb.buf != nil {
			bb.buf.Release()
		}
		size := 64 * 1024
		for size < len(data) {
			size *= 2
		}
		buf, err := ctx.NewBuffer(driver.BufferBindingVertices, size)
		if err != nil {
			panic(err)
		}
		bb.buf, bb.size = buf, size
	}
	bb.buf.Upload(data)
	return bb.buf
}

func (b *batcher) release() {
	for _, bb := range b.bufs {
		bb.buf.Release()
	}
	b.bufs = nil
}

// quad adds a quad to the triangle strip of the last command. pos maps
// the unit quad corners (-1, -1)-(+1, +1) to clip space, and uv maps the
// texture coordinates (0, 0)-(1, 1), as the uniforms would otherwise do
// in the vertex shaders.
func quad(verts *[]float32, count *int, scale, off f32.Point, uv [6]float32) {
	corners := [4][2]float32{{-1, -1}, {+1, -1}, {-1, +1}, {+1, +1}}
	var vs [4][4]float32
	for i, c := range corners {
		u, v := (c[0]+1)*.5, (c[1]+1)*.5
		vs[i] = [4]float32{
			c[0]*scale.X + off.X,
			c[1]*scale.Y + off.Y,
			uv[0]*u + uv[1]*v + uv[2],
			uv[3]*u + uv[4]*v + uv[5],
		}
	}
	if *count > 0 {
		// Join with empty triangles: repeat the last vertex of the strip
		// and the first vertex of the new quad.
		n := len(*verts)
		*verts = append(*verts, (*verts)[n-4:n]...)
		*verts = append(*verts, vs[0][:]...)
		*count += 2
	}
	for _, v := range vs {
		*verts = append(*verts, v[:]...)
	}
	*count += 4
}

// prepareBatch merges the operations of a pass that draws ops and
// uploads the vertices of the merged draws. It must be called outside
// render passes, before drawBatched with the same arguments.
func (r *renderer) prepareBatch(isFBO bool, opOff, viewport image.Point, ops []imageOp) {
	b := &r.batch
	b.verts = b.verts[:0]
	b.cmds = b.cmds[:0]
	// newCmd adds a command, reusing the vertex memory of the command
	// that had its place in an earlier pass.
	newCmd := func(c batchCmd) *batchCmd {
		n := len(b.cmds)
		if n < cap(b.cmds) {
			b.cmds = b.cmds[:n+1]
			c.verts = b.cmds[n].verts[:0]
			b.cmds[n] = c
		} else {
			b.cmds = append(b.cmds, c)
		}
		return &b.cmds[n]
	}
	for i := 0; i < len(ops); i++ {
		img := ops[i]
		idx := i
		i += img.layerOps
		m := img.material
		drc := img.clip.Add(opOff)
		scale, off := clipSpaceTransform(drc, viewport)
		k := batchKey{material: m.material, opacity: m.opacity}
		var uv [6]float32
		switch img.clipType {
		case clipTypeNone:
			switch m.material {
			case materialColor:
				k.color = m.color
			case materialLinearGradient:
				k.color1, k.color2 = m.color1, m.color2
			case materialTexture:
				k.tex = m.tex
			}
			if m.material != materialColor {
				t1, t2, t3, t4, t5, t6 := m.uvTrans.Elems()
				uv = [6]float32{t1, t2, t3, t4, t5, t6}
			}
		default:
			if m.material != materialColor {
				// Texture and gradient covers need two sets of texture
				// coordinates, and are drawn on their own.
				newCmd(batchCmd{op: idx, bounds: drc})
				continue
			}
			var fbo FBO
			if img.clipType == clipTypePath {
				fbo = r.pather.stenciler.cover(img.place.Idx)
			} else {
				fbo = r.pather.stenciler.intersections.fbos[img.place.Idx]
			}
			k.cover = true
			k.color = m.color
			k.coverTex = fbo.tex
			cuv := image.Rectangle{
				Min: img.place.Pos,
				Max: img.place.Pos.Add(drc.Size()),
			}
			cs, co := texSpaceTransform(f32.FRect(cuv), fbo.size)
			uv = [6]float32{cs.X, 0, co.X, 0, cs.Y, co.Y}
		}
		// Find a draw to join, moving back past draws that don't overlap.
		var c *batchCmd
		for j := len(b.cmds) - 1; j >= max(0, len(b.cmds)-batchLookback); j-- {
			cj := &b.cmds[j]
			if cj.op == -1 && cj.key == k {
				c = cj
				break
			}
			if cj.bounds.Overlaps(drc) {
				break
			}
		}
		if c == nil {
			c = newCmd(batchCmd{op: -1, key: k})
		}
		c.bounds = c.bounds.Union(drc)
		quad(&c.verts, &c.count, scale, off, uv)
	}
	for i := range b.cmds {
		c := &b.cmds[i]
		if c.op == -1 {
			c.first = len(b.verts) / 4
			b.verts = append(b.verts, c.verts...)
		}
	}
	b.pass = nil
	if len(b.verts) > 0 {
		b.pass = b.upload(r.ctx)
	}
}

// drawBatched draws the operations that prepareBatch merged.
func (r *renderer) drawBatched(isFBO bool, opOff, viewport image.Point, ops []imageOp) {
	fboIdx := 0
	if isFBO {
		fboIdx = 1
	}
	var coverTex driver.Texture
	id := f32.AffineId()
	for _, c := range r.batch.cmds {
		if c.op != -1 {
			r.drawOp(isFBO, opOff, viewport, ops[c.op], &coverTex)
			continue
		}
		k := c.key
		if k.material == materialTexture {
			r.ctx.BindTexture(0, k.tex)
		}
		if !k.cover {
			p := r.blitter.pipelines[fboIdx][k.material]
			r.ctx.BindPipeline(p.pipeline)
			r.ctx.BindVertexBuffer(r.batch.pass, 0)
			r.blitter.blitVerts(k.material, isFBO, k.color, k.color1, k.color2, f32.Pt(1, 1), f32.Point{}, k.opacity, id, c.first, c.count)
			continue
		}
		if coverTex != k.coverTex {
			coverTex = k.coverTex
			r.ctx.BindTexture(1, coverTex)
		}
		p := r.pather.coverer.pipelines[fboIdx][k.material]
		r.ctx.BindPipeline(p.pipeline)
		r.ctx.BindVertexBuffer(r.batch.pass, 0)
		r.pather.coverer.coverVerts(k.material, isFBO, k.color, k.color1, k.color2, f32.Pt(1, 1), f32.Point{}, id, f32.Pt(1, 1), f32.Point{}, c.first, c.count)
	}
}

// intersectBatched draws the intersections of clip paths with as few
// draw calls as possible: one for every run of operations that share an
// intersection atlas and a path atlas.
func (r *renderer) intersectBatched(ops []imageOp) {
	b := &r.batch
	b.verts = b.verts[:0]
	b.icmds = b.icmds[:0]
	for _, img := range ops {
		if img.clipType != clipTypeIntersection {
			continue
		}
		f := r.pather.stenciler.intersections.fbos[img.place.Idx]
		dst := image.Rectangle{Min: img.place.Pos, Max: img.place.Pos.Add(img.clip.Size())}
		scale, off := clipSpaceTransform(dst, f.size)
		for p := img.path; p != nil; p = p.parent {
			if !p.path {
				continue
			}
			uv := image.Rectangle{
				Min: p.place.Pos,
				Max: p.place.Pos.Add(p.clip.Size()),
			}
			o := img.clip.Min.Sub(p.clip.Min)
			sub := image.Rectangle{
				Min: o,
				Max: o.Add(img.clip.Size()),
			}
			cover := r.pather.stenciler.cover(p.place.Idx)
			cs, co := texSpaceTransform(f32.FRect(uv), cover.size)
			ss, so := texSpaceTransform(f32.FRect(sub), p.clip.Size())
			// vUV = (uv*ss + so)*cs + co.
			t := [6]float32{ss.X * cs.X, 0, so.X*cs.X + co.X, 0, ss.Y * cs.Y, so.Y*cs.Y + co.Y}
			n := len(b.icmds)
			if n == 0 || b.icmds[n-1].fbo != img.place.Idx || b.icmds[n-1].tex != cover.tex {
				b.icmds = append(b.icmds, isectCmd{fbo: img.place.Idx, tex: cover.tex, first: len(b.verts) / 4})
			}
			c := &b.icmds[len(b.icmds)-1]
			quad(&b.verts, &c.count, scale, off, t)
		}
	}
	if len(b.icmds) == 0 {
		return
	}
	buf := b.upload(r.ctx)
	st := r.pather.stenciler
	st.ipipeline.uniforms.vert.uvTransform = [4]float32{1, 1, 0, 0}
	st.ipipeline.uniforms.vert.subUVTransform = [4]float32{1, 1, 0, 0}
	fbo := -1
	for _, c := range b.icmds {
		if fbo != c.fbo {
			if fbo != -1 {
				r.ctx.EndRenderPass()
			}
			fbo = c.fbo
			f := st.intersections.fbos[fbo]
			d := driver.LoadDesc{Action: driver.LoadActionClear}
			d.ClearColor.R = 1.0
			r.ctx.BeginRenderPass(f.tex, d)
			r.ctx.BindPipeline(st.ipipeline.pipeline.pipeline)
			r.ctx.BindVertexBuffer(buf, 0)
			r.ctx.Viewport(0, 0, f.size.X, f.size.Y)
		}
		r.ctx.BindTexture(0, c.tex)
		st.ipipeline.pipeline.UploadUniforms(r.ctx)
		r.ctx.DrawArrays(c.first, c.count)
	}
	r.ctx.EndRenderPass()
}
