// SPDX-License-Identifier: Unlicense OR MIT

//go:build linux && !android && !cgo

package egl

// This file loads libEGL at run time with purego, so programs build with
// CGO_ENABLED=0.

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

type (
	_EGLint           = int32
	_EGLDisplay       = uintptr
	_EGLConfig        = uintptr
	_EGLContext       = uintptr
	_EGLSurface       = uintptr
	NativeDisplayType = uintptr
	NativeWindowType  = uintptr
)

var (
	loadOnce sync.Once
	loadErr  error

	_eglChooseConfig        func(disp uintptr, attribs *int32, cfg *uintptr, size int32, ncfg *int32) uint32
	_eglCreateContext       func(disp, cfg, share uintptr, attribs *int32) uintptr
	_eglDestroySurface      func(disp, surf uintptr) uint32
	_eglDestroyContext      func(disp, ctx uintptr) uint32
	_eglGetConfigAttrib     func(disp, cfg uintptr, attr int32, val *int32) uint32
	_eglGetError            func() int32
	_eglInitialize          func(disp uintptr, maj, min *int32) uint32
	_eglMakeCurrent         func(disp, draw, read, ctx uintptr) uint32
	_eglReleaseThread       func() uint32
	_eglSwapBuffers         func(disp, surf uintptr) uint32
	_eglSwapInterval        func(disp uintptr, interval int32) uint32
	_eglTerminate           func(disp uintptr) uint32
	_eglQueryString         func(disp uintptr, name int32) uintptr
	_eglGetDisplay          func(disp uintptr) uintptr
	_eglCreateWindowSurface func(disp, cfg, win uintptr, attribs *int32) uintptr
	_eglWaitClient          func() uint32
)

func loadEGL() error {
	loadOnce.Do(func() {
		lib, err := purego.Dlopen("libEGL.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			lib, err = purego.Dlopen("libEGL.so", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		}
		if err != nil {
			loadErr = fmt.Errorf("egl: cannot load libEGL: %v", err)
			return
		}
		reg := func(fn any, name string) {
			if loadErr != nil {
				return
			}
			sym, err := purego.Dlsym(lib, name)
			if err != nil {
				loadErr = fmt.Errorf("egl: missing %s: %v", name, err)
				return
			}
			purego.RegisterFunc(fn, sym)
		}
		reg(&_eglChooseConfig, "eglChooseConfig")
		reg(&_eglCreateContext, "eglCreateContext")
		reg(&_eglDestroySurface, "eglDestroySurface")
		reg(&_eglDestroyContext, "eglDestroyContext")
		reg(&_eglGetConfigAttrib, "eglGetConfigAttrib")
		reg(&_eglGetError, "eglGetError")
		reg(&_eglInitialize, "eglInitialize")
		reg(&_eglMakeCurrent, "eglMakeCurrent")
		reg(&_eglReleaseThread, "eglReleaseThread")
		reg(&_eglSwapBuffers, "eglSwapBuffers")
		reg(&_eglSwapInterval, "eglSwapInterval")
		reg(&_eglTerminate, "eglTerminate")
		reg(&_eglQueryString, "eglQueryString")
		reg(&_eglGetDisplay, "eglGetDisplay")
		reg(&_eglCreateWindowSurface, "eglCreateWindowSurface")
		reg(&_eglWaitClient, "eglWaitClient")
	})
	return loadErr
}

func eglChooseConfig(disp _EGLDisplay, attribs []_EGLint) (_EGLConfig, bool) {
	var cfg uintptr
	var ncfg int32
	if _eglChooseConfig(disp, &attribs[0], &cfg, 1, &ncfg) != 1 {
		return nilEGLConfig, false
	}
	return cfg, true
}

func eglCreateContext(disp _EGLDisplay, cfg _EGLConfig, shareCtx _EGLContext, attribs []_EGLint) _EGLContext {
	return _eglCreateContext(disp, cfg, shareCtx, &attribs[0])
}

func eglDestroySurface(disp _EGLDisplay, surf _EGLSurface) bool {
	return _eglDestroySurface(disp, surf) == 1
}

func eglDestroyContext(disp _EGLDisplay, ctx _EGLContext) bool {
	return _eglDestroyContext(disp, ctx) == 1
}

func eglGetConfigAttrib(disp _EGLDisplay, cfg _EGLConfig, attr _EGLint) (_EGLint, bool) {
	var val int32
	ret := _eglGetConfigAttrib(disp, cfg, attr, &val)
	return val, ret == 1
}

func eglGetError() _EGLint { return _eglGetError() }

func eglInitialize(disp _EGLDisplay) (_EGLint, _EGLint, bool) {
	var maj, min int32
	ret := _eglInitialize(disp, &maj, &min)
	return maj, min, ret == 1
}

func eglMakeCurrent(disp _EGLDisplay, draw, read _EGLSurface, ctx _EGLContext) bool {
	return _eglMakeCurrent(disp, draw, read, ctx) == 1
}

func eglReleaseThread() bool { return _eglReleaseThread() == 1 }

func eglSwapBuffers(disp _EGLDisplay, surf _EGLSurface) bool {
	return _eglSwapBuffers(disp, surf) == 1
}

func eglSwapInterval(disp _EGLDisplay, interval _EGLint) bool {
	return _eglSwapInterval(disp, interval) == 1
}

func eglTerminate(disp _EGLDisplay) bool { return _eglTerminate(disp) == 1 }

func eglQueryString(disp _EGLDisplay, name _EGLint) string {
	return goString(_eglQueryString(disp, name))
}

func eglGetDisplay(disp NativeDisplayType) _EGLDisplay {
	if err := loadEGL(); err != nil {
		return nilEGLDisplay
	}
	return _eglGetDisplay(disp)
}

func eglCreateWindowSurface(disp _EGLDisplay, conf _EGLConfig, win NativeWindowType, attribs []_EGLint) _EGLSurface {
	return _eglCreateWindowSurface(disp, conf, win, &attribs[0])
}

func eglWaitClient() bool { return _eglWaitClient() == 1 }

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
