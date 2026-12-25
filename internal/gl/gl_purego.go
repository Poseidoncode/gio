// SPDX-License-Identifier: Unlicense OR MIT

//go:build linux && !android && !cgo

// This file is gl_windows.go with purego in place of the Windows DLL
// calls, so programs build with CGO_ENABLED=0.

package gl

import (
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

func loadGLESv2Procs() error {
	var gles uintptr
	var err error
	for _, name := range []string{"libGLESv2.so.2", "libGLESv2.so.3.0", "libGLESv2.so"} {
		if gles, err = purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_GLOBAL); err == nil {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("gl: no OpenGL ES library could be loaded: %v", err)
	}
	procs := map[string]*uintptr{
		"glActiveTexture":                       &_glActiveTexture,
		"glAttachShader":                        &_glAttachShader,
		"glBeginQuery":                          &_glBeginQuery,
		"glBindAttribLocation":                  &_glBindAttribLocation,
		"glBindBuffer":                          &_glBindBuffer,
		"glBindBufferBase":                      &_glBindBufferBase,
		"glBindFramebuffer":                     &_glBindFramebuffer,
		"glBindRenderbuffer":                    &_glBindRenderbuffer,
		"glBindTexture":                         &_glBindTexture,
		"glBindVertexArray":                     &_glBindVertexArray,
		"glBlendEquation":                       &_glBlendEquation,
		"glBlendFuncSeparate":                   &_glBlendFuncSeparate,
		"glBufferData":                          &_glBufferData,
		"glBufferSubData":                       &_glBufferSubData,
		"glCheckFramebufferStatus":              &_glCheckFramebufferStatus,
		"glClear":                               &_glClear,
		"glClearColor":                          &_glClearColor,
		"glClearDepthf":                         &_glClearDepthf,
		"glDeleteQueries":                       &_glDeleteQueries,
		"glDeleteVertexArrays":                  &_glDeleteVertexArrays,
		"glCompileShader":                       &_glCompileShader,
		"glCopyTexSubImage2D":                   &_glCopyTexSubImage2D,
		"glGenerateMipmap":                      &_glGenerateMipmap,
		"glGenBuffers":                          &_glGenBuffers,
		"glGenFramebuffers":                     &_glGenFramebuffers,
		"glGenVertexArrays":                     &_glGenVertexArrays,
		"glGetUniformBlockIndex":                &_glGetUniformBlockIndex,
		"glCreateProgram":                       &_glCreateProgram,
		"glGenRenderbuffers":                    &_glGenRenderbuffers,
		"glCreateShader":                        &_glCreateShader,
		"glGenTextures":                         &_glGenTextures,
		"glDeleteBuffers":                       &_glDeleteBuffers,
		"glDeleteFramebuffers":                  &_glDeleteFramebuffers,
		"glDeleteProgram":                       &_glDeleteProgram,
		"glDeleteShader":                        &_glDeleteShader,
		"glDeleteRenderbuffers":                 &_glDeleteRenderbuffers,
		"glDeleteTextures":                      &_glDeleteTextures,
		"glDepthFunc":                           &_glDepthFunc,
		"glDepthMask":                           &_glDepthMask,
		"glDisableVertexAttribArray":            &_glDisableVertexAttribArray,
		"glDisable":                             &_glDisable,
		"glDrawArrays":                          &_glDrawArrays,
		"glDrawElements":                        &_glDrawElements,
		"glEnable":                              &_glEnable,
		"glEnableVertexAttribArray":             &_glEnableVertexAttribArray,
		"glEndQuery":                            &_glEndQuery,
		"glFinish":                              &_glFinish,
		"glFlush":                               &_glFlush,
		"glFramebufferRenderbuffer":             &_glFramebufferRenderbuffer,
		"glFramebufferTexture2D":                &_glFramebufferTexture2D,
		"glGenQueries":                          &_glGenQueries,
		"glGetError":                            &_glGetError,
		"glGetRenderbufferParameteriv":          &_glGetRenderbufferParameteriv,
		"glGetFloatv":                           &_glGetFloatv,
		"glGetFramebufferAttachmentParameteriv": &_glGetFramebufferAttachmentParameteriv,
		"glGetIntegerv":                         &_glGetIntegerv,
		"glGetIntegeri_v":                       &_glGetIntegeri_v,
		"glGetProgramiv":                        &_glGetProgramiv,
		"glGetProgramInfoLog":                   &_glGetProgramInfoLog,
		"glGetQueryObjectuiv":                   &_glGetQueryObjectuiv,
		"glGetShaderiv":                         &_glGetShaderiv,
		"glGetShaderInfoLog":                    &_glGetShaderInfoLog,
		"glGetString":                           &_glGetString,
		"glGetUniformLocation":                  &_glGetUniformLocation,
		"glGetVertexAttribiv":                   &_glGetVertexAttribiv,
		"glGetVertexAttribPointerv":             &_glGetVertexAttribPointerv,
		"glInvalidateFramebuffer":               &_glInvalidateFramebuffer,
		"glIsEnabled":                           &_glIsEnabled,
		"glLinkProgram":                         &_glLinkProgram,
		"glPixelStorei":                         &_glPixelStorei,
		"glReadPixels":                          &_glReadPixels,
		"glRenderbufferStorage":                 &_glRenderbufferStorage,
		"glScissor":                             &_glScissor,
		"glShaderSource":                        &_glShaderSource,
		"glTexImage2D":                          &_glTexImage2D,
		"glTexStorage2D":                        &_glTexStorage2D,
		"glTexSubImage2D":                       &_glTexSubImage2D,
		"glTexParameteri":                       &_glTexParameteri,
		"glUniformBlockBinding":                 &_glUniformBlockBinding,
		"glUniform1f":                           &_glUniform1f,
		"glUniform1i":                           &_glUniform1i,
		"glUniform2f":                           &_glUniform2f,
		"glUniform3f":                           &_glUniform3f,
		"glUniform4f":                           &_glUniform4f,
		"glUseProgram":                          &_glUseProgram,
		"glVertexAttribPointer":                 &_glVertexAttribPointer,
		"glViewport":                            &_glViewport,
	}
	for name, proc := range procs {
		p, err := purego.Dlsym(gles, name)
		if err != nil {
			// OpenGL ES 3 functions and extensions are optional, as in
			// gl_unix.go; the backend checks the version before using them.
			if !requiredProcs[name] {
				p, err = purego.Dlsym(gles, name+"EXT")
			}
			if err != nil && requiredProcs[name] {
				return fmt.Errorf("gl: failed to locate %s: %w", name, err)
			}
		}
		*proc = p
	}
	if _glInvalidateFramebuffer == 0 {
		_glInvalidateFramebuffer, _ = purego.Dlsym(gles, "glDiscardFramebufferEXT")
	}
	floatFuncs()
	return nil
}

// requiredProcs are the OpenGL ES 2.0 functions; the rest may be missing.
var requiredProcs = map[string]bool{
	"glActiveTexture":                       true,
	"glAttachShader":                        true,
	"glBindAttribLocation":                  true,
	"glBindBuffer":                          true,
	"glBindFramebuffer":                     true,
	"glBindRenderbuffer":                    true,
	"glBindTexture":                         true,
	"glBlendEquation":                       true,
	"glBlendFuncSeparate":                   true,
	"glBufferData":                          true,
	"glBufferSubData":                       true,
	"glCheckFramebufferStatus":              true,
	"glClear":                               true,
	"glClearColor":                          true,
	"glClearDepthf":                         true,
	"glCompileShader":                       true,
	"glCopyTexSubImage2D":                   true,
	"glCreateProgram":                       true,
	"glCreateShader":                        true,
	"glDeleteBuffers":                       true,
	"glDeleteFramebuffers":                  true,
	"glDeleteProgram":                       true,
	"glDeleteRenderbuffers":                 true,
	"glDeleteShader":                        true,
	"glDeleteTextures":                      true,
	"glDepthFunc":                           true,
	"glDepthMask":                           true,
	"glDisable":                             true,
	"glDisableVertexAttribArray":            true,
	"glDrawArrays":                          true,
	"glDrawElements":                        true,
	"glEnable":                              true,
	"glEnableVertexAttribArray":             true,
	"glFinish":                              true,
	"glFlush":                               true,
	"glFramebufferRenderbuffer":             true,
	"glFramebufferTexture2D":                true,
	"glGenBuffers":                          true,
	"glGenerateMipmap":                      true,
	"glGenFramebuffers":                     true,
	"glGenRenderbuffers":                    true,
	"glGenTextures":                         true,
	"glGetError":                            true,
	"glGetFramebufferAttachmentParameteriv": true,
	"glGetIntegerv":                         true,
	"glGetFloatv":                           true,
	"glGetProgramiv":                        true,
	"glGetProgramInfoLog":                   true,
	"glGetRenderbufferParameteriv":          true,
	"glGetShaderiv":                         true,
	"glGetShaderInfoLog":                    true,
	"glGetString":                           true,
	"glGetUniformLocation":                  true,
	"glGetVertexAttribiv":                   true,
	"glGetVertexAttribPointerv":             true,
	"glIsEnabled":                           true,
	"glLinkProgram":                         true,
	"glPixelStorei":                         true,
	"glReadPixels":                          true,
	"glRenderbufferStorage":                 true,
	"glScissor":                             true,
	"glShaderSource":                        true,
	"glTexImage2D":                          true,
	"glTexParameteri":                       true,
	"glTexSubImage2D":                       true,
	"glUniform1f":                           true,
	"glUniform1i":                           true,
	"glUniform2f":                           true,
	"glUniform3f":                           true,
	"glUniform4f":                           true,
	"glUseProgram":                          true,
	"glVertexAttribPointer":                 true,
	"glViewport":                            true,
}

var (
	glInitOnce                             sync.Once
	_glActiveTexture                       uintptr
	_glAttachShader                        uintptr
	_glBeginQuery                          uintptr
	_glBindAttribLocation                  uintptr
	_glBindBuffer                          uintptr
	_glBindBufferBase                      uintptr
	_glBindFramebuffer                     uintptr
	_glBindRenderbuffer                    uintptr
	_glBindTexture                         uintptr
	_glBindVertexArray                     uintptr
	_glBlendEquation                       uintptr
	_glBlendFuncSeparate                   uintptr
	_glBufferData                          uintptr
	_glBufferSubData                       uintptr
	_glCheckFramebufferStatus              uintptr
	_glClear                               uintptr
	_glClearColor                          uintptr
	_glClearDepthf                         uintptr
	_glDeleteQueries                       uintptr
	_glDeleteVertexArrays                  uintptr
	_glCompileShader                       uintptr
	_glCopyTexSubImage2D                   uintptr
	_glGenerateMipmap                      uintptr
	_glGenBuffers                          uintptr
	_glGenFramebuffers                     uintptr
	_glGenVertexArrays                     uintptr
	_glGetUniformBlockIndex                uintptr
	_glCreateProgram                       uintptr
	_glGenRenderbuffers                    uintptr
	_glCreateShader                        uintptr
	_glGenTextures                         uintptr
	_glDeleteBuffers                       uintptr
	_glDeleteFramebuffers                  uintptr
	_glDeleteProgram                       uintptr
	_glDeleteShader                        uintptr
	_glDeleteRenderbuffers                 uintptr
	_glDeleteTextures                      uintptr
	_glDepthFunc                           uintptr
	_glDepthMask                           uintptr
	_glDisableVertexAttribArray            uintptr
	_glDisable                             uintptr
	_glDrawArrays                          uintptr
	_glDrawElements                        uintptr
	_glEnable                              uintptr
	_glEnableVertexAttribArray             uintptr
	_glEndQuery                            uintptr
	_glFinish                              uintptr
	_glFlush                               uintptr
	_glFramebufferRenderbuffer             uintptr
	_glFramebufferTexture2D                uintptr
	_glGenQueries                          uintptr
	_glGetError                            uintptr
	_glGetRenderbufferParameteriv          uintptr
	_glGetFloatv                           uintptr
	_glGetFramebufferAttachmentParameteriv uintptr
	_glGetIntegerv                         uintptr
	_glGetIntegeri_v                       uintptr
	_glGetProgramiv                        uintptr
	_glGetProgramInfoLog                   uintptr
	_glGetQueryObjectuiv                   uintptr
	_glGetShaderiv                         uintptr
	_glGetShaderInfoLog                    uintptr
	_glGetString                           uintptr
	_glGetUniformLocation                  uintptr
	_glGetVertexAttribiv                   uintptr
	_glGetVertexAttribPointerv             uintptr
	_glInvalidateFramebuffer               uintptr
	_glIsEnabled                           uintptr
	_glLinkProgram                         uintptr
	_glPixelStorei                         uintptr
	_glReadPixels                          uintptr
	_glRenderbufferStorage                 uintptr
	_glScissor                             uintptr
	_glShaderSource                        uintptr
	_glTexImage2D                          uintptr
	_glTexStorage2D                        uintptr
	_glTexSubImage2D                       uintptr
	_glTexParameteri                       uintptr
	_glUniformBlockBinding                 uintptr
	_glUniform1f                           uintptr
	_glUniform1i                           uintptr
	_glUniform2f                           uintptr
	_glUniform3f                           uintptr
	_glUniform4f                           uintptr
	_glUseProgram                          uintptr
	_glVertexAttribPointer                 uintptr
	_glViewport                            uintptr
)

type Functions struct {
	// Query caches.
	int32s   [100]int32
	float32s [100]float32
	uintptrs [100]uintptr
}

type Context any

func NewFunctions(ctx Context, forceES bool) (*Functions, error) {
	if ctx != nil {
		panic("non-nil context")
	}
	var err error
	glInitOnce.Do(func() {
		err = loadGLESv2Procs()
	})
	return new(Functions), err
}

func (c *Functions) ActiveTexture(t Enum) {
	purego.SyscallN(_glActiveTexture, uintptr(t))
}

func (c *Functions) AttachShader(p Program, s Shader) {
	purego.SyscallN(_glAttachShader, uintptr(p.V), uintptr(s.V))
}

func (f *Functions) BeginQuery(target Enum, query Query) {
	purego.SyscallN(_glBeginQuery, uintptr(target), uintptr(query.V))
}

func (c *Functions) BindAttribLocation(p Program, a Attrib, name string) {
	cname := cString(name)
	c0 := &cname[0]
	purego.SyscallN(_glBindAttribLocation, uintptr(p.V), uintptr(a), uintptr(unsafe.Pointer(c0)))
	issue34474KeepAlive(c)
}

func (c *Functions) BindBuffer(target Enum, b Buffer) {
	purego.SyscallN(_glBindBuffer, uintptr(target), uintptr(b.V))
}

func (c *Functions) BindBufferBase(target Enum, index int, b Buffer) {
	purego.SyscallN(_glBindBufferBase, uintptr(target), uintptr(index), uintptr(b.V))
}

func (c *Functions) BindFramebuffer(target Enum, fb Framebuffer) {
	purego.SyscallN(_glBindFramebuffer, uintptr(target), uintptr(fb.V))
}

func (c *Functions) BindRenderbuffer(target Enum, rb Renderbuffer) {
	purego.SyscallN(_glBindRenderbuffer, uintptr(target), uintptr(rb.V))
}

func (f *Functions) BindImageTexture(unit int, t Texture, level int, layered bool, layer int, access, format Enum) {
	panic("not implemented")
}

func (c *Functions) BindTexture(target Enum, t Texture) {
	purego.SyscallN(_glBindTexture, uintptr(target), uintptr(t.V))
}

func (c *Functions) BindVertexArray(a VertexArray) {
	purego.SyscallN(_glBindVertexArray, uintptr(a.V))
}

func (c *Functions) BlendEquation(mode Enum) {
	purego.SyscallN(_glBlendEquation, uintptr(mode))
}

func (c *Functions) BlendFuncSeparate(srcRGB, dstRGB, srcA, dstA Enum) {
	purego.SyscallN(_glBlendFuncSeparate, uintptr(srcRGB), uintptr(dstRGB), uintptr(srcA), uintptr(dstA))
}

func (c *Functions) BufferData(target Enum, size int, usage Enum, data []byte) {
	purego.SyscallN(_glBufferData, uintptr(target), uintptr(size), uintptr(unsafe.Pointer(unsafe.SliceData(data))), uintptr(usage))
}

func (f *Functions) BufferSubData(target Enum, offset int, src []byte) {
	if n := len(src); n > 0 {
		s0 := &src[0]
		purego.SyscallN(_glBufferSubData, uintptr(target), uintptr(offset), uintptr(n), uintptr(unsafe.Pointer(s0)))
		issue34474KeepAlive(s0)
	}
}

func (c *Functions) CheckFramebufferStatus(target Enum) Enum {
	s, _, _ := purego.SyscallN(_glCheckFramebufferStatus, uintptr(target))
	return Enum(s)
}

func (c *Functions) Clear(mask Enum) {
	purego.SyscallN(_glClear, uintptr(mask))
}

func (c *Functions) ClearColor(red, green, blue, alpha float32) {
	_glClearColorF(red, green, blue, alpha)
}

func (c *Functions) ClearDepthf(d float32) {
	_glClearDepthfF(d)
}

func (c *Functions) CompileShader(s Shader) {
	purego.SyscallN(_glCompileShader, uintptr(s.V))
}

func (f *Functions) CopyTexSubImage2D(target Enum, level, xoffset, yoffset, x, y, width, height int) {
	purego.SyscallN(_glCopyTexSubImage2D, uintptr(target), uintptr(level), uintptr(xoffset), uintptr(yoffset), uintptr(x), uintptr(y), uintptr(width), uintptr(height))
}

func (f *Functions) GenerateMipmap(target Enum) {
	purego.SyscallN(_glGenerateMipmap, uintptr(target))
}

func (c *Functions) CreateBuffer() Buffer {
	var buf uintptr
	purego.SyscallN(_glGenBuffers, 1, uintptr(unsafe.Pointer(&buf)))
	return Buffer{uint(buf)}
}

func (c *Functions) CreateFramebuffer() Framebuffer {
	var fb uintptr
	purego.SyscallN(_glGenFramebuffers, 1, uintptr(unsafe.Pointer(&fb)))
	return Framebuffer{uint(fb)}
}

func (c *Functions) CreateProgram() Program {
	p, _, _ := purego.SyscallN(_glCreateProgram)
	return Program{uint(p)}
}

func (f *Functions) CreateQuery() Query {
	var q uintptr
	purego.SyscallN(_glGenQueries, 1, uintptr(unsafe.Pointer(&q)))
	return Query{uint(q)}
}

func (c *Functions) CreateRenderbuffer() Renderbuffer {
	var rb uintptr
	purego.SyscallN(_glGenRenderbuffers, 1, uintptr(unsafe.Pointer(&rb)))
	return Renderbuffer{uint(rb)}
}

func (c *Functions) CreateShader(ty Enum) Shader {
	s, _, _ := purego.SyscallN(_glCreateShader, uintptr(ty))
	return Shader{uint(s)}
}

func (c *Functions) CreateTexture() Texture {
	var t uintptr
	purego.SyscallN(_glGenTextures, 1, uintptr(unsafe.Pointer(&t)))
	return Texture{uint(t)}
}

func (c *Functions) CreateVertexArray() VertexArray {
	var t uintptr
	purego.SyscallN(_glGenVertexArrays, 1, uintptr(unsafe.Pointer(&t)))
	return VertexArray{uint(t)}
}

func (c *Functions) DeleteBuffer(v Buffer) {
	purego.SyscallN(_glDeleteBuffers, 1, uintptr(unsafe.Pointer(&v)))
}

func (c *Functions) DeleteFramebuffer(v Framebuffer) {
	purego.SyscallN(_glDeleteFramebuffers, 1, uintptr(unsafe.Pointer(&v.V)))
}

func (c *Functions) DeleteProgram(p Program) {
	purego.SyscallN(_glDeleteProgram, uintptr(p.V))
}

func (f *Functions) DeleteQuery(query Query) {
	purego.SyscallN(_glDeleteQueries, 1, uintptr(unsafe.Pointer(&query.V)))
}

func (c *Functions) DeleteShader(s Shader) {
	purego.SyscallN(_glDeleteShader, uintptr(s.V))
}

func (c *Functions) DeleteRenderbuffer(v Renderbuffer) {
	purego.SyscallN(_glDeleteRenderbuffers, 1, uintptr(unsafe.Pointer(&v.V)))
}

func (c *Functions) DeleteTexture(v Texture) {
	purego.SyscallN(_glDeleteTextures, 1, uintptr(unsafe.Pointer(&v.V)))
}

func (f *Functions) DeleteVertexArray(array VertexArray) {
	purego.SyscallN(_glDeleteVertexArrays, 1, uintptr(unsafe.Pointer(&array.V)))
}

func (c *Functions) DepthFunc(f Enum) {
	purego.SyscallN(_glDepthFunc, uintptr(f))
}

func (c *Functions) DepthMask(mask bool) {
	var m uintptr
	if mask {
		m = 1
	}
	purego.SyscallN(_glDepthMask, m)
}

func (c *Functions) DisableVertexAttribArray(a Attrib) {
	purego.SyscallN(_glDisableVertexAttribArray, uintptr(a))
}

func (c *Functions) Disable(cap Enum) {
	purego.SyscallN(_glDisable, uintptr(cap))
}

func (c *Functions) DrawArrays(mode Enum, first, count int) {
	purego.SyscallN(_glDrawArrays, uintptr(mode), uintptr(first), uintptr(count))
}

func (c *Functions) DrawElements(mode Enum, count int, ty Enum, offset int) {
	purego.SyscallN(_glDrawElements, uintptr(mode), uintptr(count), uintptr(ty), uintptr(offset))
}

func (f *Functions) DispatchCompute(x, y, z int) {
	panic("not implemented")
}

func (c *Functions) Enable(cap Enum) {
	purego.SyscallN(_glEnable, uintptr(cap))
}

func (c *Functions) EnableVertexAttribArray(a Attrib) {
	purego.SyscallN(_glEnableVertexAttribArray, uintptr(a))
}

func (f *Functions) EndQuery(target Enum) {
	purego.SyscallN(_glEndQuery, uintptr(target))
}

func (c *Functions) Finish() {
	purego.SyscallN(_glFinish)
}

func (c *Functions) Flush() {
	purego.SyscallN(_glFlush)
}

func (c *Functions) FramebufferRenderbuffer(target, attachment, renderbuffertarget Enum, renderbuffer Renderbuffer) {
	purego.SyscallN(_glFramebufferRenderbuffer, uintptr(target), uintptr(attachment), uintptr(renderbuffertarget), uintptr(renderbuffer.V))
}

func (c *Functions) FramebufferTexture2D(target, attachment, texTarget Enum, t Texture, level int) {
	purego.SyscallN(_glFramebufferTexture2D, uintptr(target), uintptr(attachment), uintptr(texTarget), uintptr(t.V), uintptr(level))
}

func (f *Functions) GetUniformBlockIndex(p Program, name string) uint {
	cname := cString(name)
	c0 := &cname[0]
	u, _, _ := purego.SyscallN(_glGetUniformBlockIndex, uintptr(p.V), uintptr(unsafe.Pointer(c0)))
	issue34474KeepAlive(c0)
	return uint(u)
}

func (c *Functions) GetBinding(pname Enum) Object {
	return Object{uint(c.GetInteger(pname))}
}

func (c *Functions) GetBindingi(pname Enum, idx int) Object {
	return Object{uint(c.GetIntegeri(pname, idx))}
}

func (c *Functions) GetError() Enum {
	e, _, _ := purego.SyscallN(_glGetError)
	return Enum(e)
}

func (c *Functions) GetRenderbufferParameteri(target, pname Enum) int {
	purego.SyscallN(_glGetRenderbufferParameteriv, uintptr(target), uintptr(pname), uintptr(unsafe.Pointer(&c.int32s[0])))
	return int(c.int32s[0])
}

func (c *Functions) GetFramebufferAttachmentParameteri(target, attachment, pname Enum) int {
	purego.SyscallN(_glGetFramebufferAttachmentParameteriv, uintptr(target), uintptr(attachment), uintptr(pname), uintptr(unsafe.Pointer(&c.int32s[0])))
	return int(c.int32s[0])
}

func (c *Functions) GetInteger4(pname Enum) [4]int {
	purego.SyscallN(_glGetIntegerv, uintptr(pname), uintptr(unsafe.Pointer(&c.int32s[0])))
	var r [4]int
	for i := range r {
		r[i] = int(c.int32s[i])
	}
	return r
}

func (c *Functions) GetInteger(pname Enum) int {
	purego.SyscallN(_glGetIntegerv, uintptr(pname), uintptr(unsafe.Pointer(&c.int32s[0])))
	return int(c.int32s[0])
}

func (c *Functions) GetIntegeri(pname Enum, idx int) int {
	purego.SyscallN(_glGetIntegeri_v, uintptr(pname), uintptr(idx), uintptr(unsafe.Pointer(&c.int32s[0])))
	return int(c.int32s[0])
}

func (c *Functions) GetFloat(pname Enum) float32 {
	purego.SyscallN(_glGetFloatv, uintptr(pname), uintptr(unsafe.Pointer(&c.float32s[0])))
	return c.float32s[0]
}

func (c *Functions) GetFloat4(pname Enum) [4]float32 {
	purego.SyscallN(_glGetFloatv, uintptr(pname), uintptr(unsafe.Pointer(&c.float32s[0])))
	var r [4]float32
	copy(r[:], c.float32s[:])
	return r
}

func (c *Functions) GetProgrami(p Program, pname Enum) int {
	purego.SyscallN(_glGetProgramiv, uintptr(p.V), uintptr(pname), uintptr(unsafe.Pointer(&c.int32s[0])))
	return int(c.int32s[0])
}

func (c *Functions) GetProgramInfoLog(p Program) string {
	n := c.GetProgrami(p, INFO_LOG_LENGTH)
	buf := make([]byte, n)
	purego.SyscallN(_glGetProgramInfoLog, uintptr(p.V), uintptr(len(buf)), 0, uintptr(unsafe.Pointer(unsafe.SliceData(buf))))
	return string(buf)
}

func (c *Functions) GetQueryObjectuiv(query Query, pname Enum) uint {
	purego.SyscallN(_glGetQueryObjectuiv, uintptr(query.V), uintptr(pname), uintptr(unsafe.Pointer(&c.int32s[0])))
	return uint(c.int32s[0])
}

func (c *Functions) GetShaderi(s Shader, pname Enum) int {
	purego.SyscallN(_glGetShaderiv, uintptr(s.V), uintptr(pname), uintptr(unsafe.Pointer(&c.int32s[0])))
	return int(c.int32s[0])
}

func (c *Functions) GetShaderInfoLog(s Shader) string {
	n := c.GetShaderi(s, INFO_LOG_LENGTH)
	buf := make([]byte, n)
	purego.SyscallN(_glGetShaderInfoLog, uintptr(s.V), uintptr(len(buf)), 0, uintptr(unsafe.Pointer(unsafe.SliceData(buf))))
	return string(buf)
}

func (c *Functions) GetString(pname Enum) string {
	s, _, _ := purego.SyscallN(_glGetString, uintptr(pname))
	return goString(s)
}

func (c *Functions) GetUniformLocation(p Program, name string) Uniform {
	cname := cString(name)
	c0 := &cname[0]
	u, _, _ := purego.SyscallN(_glGetUniformLocation, uintptr(p.V), uintptr(unsafe.Pointer(c0)))
	issue34474KeepAlive(c0)
	return Uniform{int(u)}
}

func (c *Functions) GetVertexAttrib(index int, pname Enum) int {
	purego.SyscallN(_glGetVertexAttribiv, uintptr(index), uintptr(pname), uintptr(unsafe.Pointer(&c.int32s[0])))
	return int(c.int32s[0])
}

func (c *Functions) GetVertexAttribBinding(index int, pname Enum) Object {
	return Object{uint(c.GetVertexAttrib(index, pname))}
}

func (c *Functions) GetVertexAttribPointer(index int, pname Enum) uintptr {
	purego.SyscallN(_glGetVertexAttribPointerv, uintptr(index), uintptr(pname), uintptr(unsafe.Pointer(&c.uintptrs[0])))
	return c.uintptrs[0]
}

func (c *Functions) InvalidateFramebuffer(target, attachment Enum) {
	addr := _glInvalidateFramebuffer
	if addr == 0 {
		// InvalidateFramebuffer is just a hint. Skip it if not supported.
		return
	}
	purego.SyscallN(addr, uintptr(target), 1, uintptr(unsafe.Pointer(&attachment)))
}

func (f *Functions) IsEnabled(cap Enum) bool {
	u, _, _ := purego.SyscallN(_glIsEnabled, uintptr(cap))
	return u == TRUE
}

func (c *Functions) LinkProgram(p Program) {
	purego.SyscallN(_glLinkProgram, uintptr(p.V))
}

func (c *Functions) PixelStorei(pname Enum, param int) {
	purego.SyscallN(_glPixelStorei, uintptr(pname), uintptr(param))
}

func (f *Functions) MemoryBarrier(barriers Enum) {
	panic("not implemented")
}

func (f *Functions) MapBufferRange(target Enum, offset, length int, access Enum) []byte {
	panic("not implemented")
}

func (f *Functions) ReadPixels(x, y, width, height int, format, ty Enum, data []byte) {
	d0 := &data[0]
	purego.SyscallN(_glReadPixels, uintptr(x), uintptr(y), uintptr(width), uintptr(height), uintptr(format), uintptr(ty), uintptr(unsafe.Pointer(d0)))
	issue34474KeepAlive(d0)
}

func (c *Functions) RenderbufferStorage(target, internalformat Enum, width, height int) {
	purego.SyscallN(_glRenderbufferStorage, uintptr(target), uintptr(internalformat), uintptr(width), uintptr(height))
}

func (c *Functions) Scissor(x, y, width, height int32) {
	purego.SyscallN(_glScissor, uintptr(x), uintptr(y), uintptr(width), uintptr(height))
}

func (c *Functions) ShaderSource(s Shader, src string) {
	n := uintptr(len(src))
	psrc := unsafe.StringData(src)
	purego.SyscallN(_glShaderSource, uintptr(s.V), 1, uintptr(unsafe.Pointer(&psrc)), uintptr(unsafe.Pointer(&n)))
	issue34474KeepAlive(psrc)
}

func (f *Functions) TexImage2D(target Enum, level int, internalFormat Enum, width int, height int, format Enum, ty Enum) {
	purego.SyscallN(_glTexImage2D, uintptr(target), uintptr(level), uintptr(internalFormat), uintptr(width), uintptr(height), 0, uintptr(format), uintptr(ty), 0)
}

func (f *Functions) TexStorage2D(target Enum, levels int, internalFormat Enum, width, height int) {
	purego.SyscallN(_glTexStorage2D, uintptr(target), uintptr(levels), uintptr(internalFormat), uintptr(width), uintptr(height))
}

func (c *Functions) TexSubImage2D(target Enum, level int, x, y, width, height int, format, ty Enum, data []byte) {
	d0 := &data[0]
	purego.SyscallN(_glTexSubImage2D, uintptr(target), uintptr(level), uintptr(x), uintptr(y), uintptr(width), uintptr(height), uintptr(format), uintptr(ty), uintptr(unsafe.Pointer(d0)))
	issue34474KeepAlive(d0)
}

func (c *Functions) TexParameteri(target, pname Enum, param int) {
	purego.SyscallN(_glTexParameteri, uintptr(target), uintptr(pname), uintptr(param))
}

func (f *Functions) UniformBlockBinding(p Program, uniformBlockIndex uint, uniformBlockBinding uint) {
	purego.SyscallN(_glUniformBlockBinding, uintptr(p.V), uintptr(uniformBlockIndex), uintptr(uniformBlockBinding))
}

func (c *Functions) Uniform1f(dst Uniform, v float32) {
	_glUniform1fF(int32(dst.V), v)
}

func (c *Functions) Uniform1i(dst Uniform, v int) {
	purego.SyscallN(_glUniform1i, uintptr(dst.V), uintptr(v))
}

func (c *Functions) Uniform2f(dst Uniform, v0, v1 float32) {
	_glUniform2fF(int32(dst.V), v0, v1)
}

func (c *Functions) Uniform3f(dst Uniform, v0, v1, v2 float32) {
	_glUniform3fF(int32(dst.V), v0, v1, v2)
}

func (c *Functions) Uniform4f(dst Uniform, v0, v1, v2, v3 float32) {
	_glUniform4fF(int32(dst.V), v0, v1, v2, v3)
}

func (c *Functions) UseProgram(p Program) {
	purego.SyscallN(_glUseProgram, uintptr(p.V))
}

func (f *Functions) UnmapBuffer(target Enum) bool {
	panic("not implemented")
}

func (c *Functions) VertexAttribPointer(dst Attrib, size int, ty Enum, normalized bool, stride, offset int) {
	var norm uintptr
	if normalized {
		norm = 1
	}
	purego.SyscallN(_glVertexAttribPointer, uintptr(dst), uintptr(size), uintptr(ty), norm, uintptr(stride), uintptr(offset))
}

func (c *Functions) Viewport(x, y, width, height int) {
	purego.SyscallN(_glViewport, uintptr(x), uintptr(y), uintptr(width), uintptr(height))
}

func cString(s string) []byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return b
}

// issue34474KeepAlive calls runtime.KeepAlive as a
// workaround for golang.org/issue/34474.
func issue34474KeepAlive(v any) {
	runtime.KeepAlive(v)
}

// Functions with float arguments take them in floating point registers,
// which purego.SyscallN does not fill, so they are called through typed
// functions.
var (
	_glClearColorF  func(float32, float32, float32, float32)
	_glClearDepthfF func(float32)
	_glUniform1fF   func(int32, float32)
	_glUniform2fF   func(int32, float32, float32)
	_glUniform3fF   func(int32, float32, float32, float32)
	_glUniform4fF   func(int32, float32, float32, float32, float32)
)

func floatFuncs() {
	purego.RegisterFunc(&_glClearColorF, _glClearColor)
	purego.RegisterFunc(&_glClearDepthfF, _glClearDepthf)
	purego.RegisterFunc(&_glUniform1fF, _glUniform1f)
	purego.RegisterFunc(&_glUniform2fF, _glUniform2f)
	purego.RegisterFunc(&_glUniform3fF, _glUniform3f)
	purego.RegisterFunc(&_glUniform4fF, _glUniform4f)
}

// goString copies a NUL-terminated C string.
func goString(p uintptr) string {
	if p == 0 {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(unsafe.Pointer(p)), n))
}
