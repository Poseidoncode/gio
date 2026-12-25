# Gio with Fish's changes

This is Gio v0.10.3 with changes made while building the Fish widget
library. It keeps the module path `gioui.org`, so a program can use it in
place of stock Gio with one line in its own `go.mod`:

```
replace gioui.org => github.com/Poseidoncode/gio v0.10.3-fish.1
```

Every package that uses Gio in that program, Fish or not, then uses this
version. Without the line, Fish works with stock Gio, only slower.

Go reads `replace` lines only from the main module, the program being
built, so a library can't make its users switch; each program opts in.

## Changes

Each is one commit on top of the unmodified v0.10.3 source:

1. **Faster hit testing and op handling** (`io/input`, `internal/ops`,
   `op`): clip areas are created only when something inside needs input.
2. **X11 without cgo, and X11 fixes** (`app`, `internal/egl`,
   `internal/gl`): `CGO_ENABLED=0` builds on Linux X11; IBus and Fcitx5
   input; keyboard layouts with AltGr and dead keys; large clipboard
   transfers; closing windows from other goroutines; the size after
   leaving fullscreen.
3. **Merged draws** (`gpu`): draws that share pipeline, textures and
   uniforms go out together.
4. **Kept path coverage** (`gpu`): unchanged shapes are not stenciled
   again every frame.
5. **Image atlas** (`gpu`): small images share one texture.
6. **Hover fix** (`io/input`): handlers that start asking for Enter get it.

Together, 3 to 5 cut the draw calls of the Fish gallery by 44% to 60%.
`GIO_NOBATCH=1`, `GIO_NOCOVERCACHE=1` and `GIO_NOIMAGEATLAS=1` turn them
off for comparison.

Only Linux (OpenGL, X11) was tested. The changes to `gpu` use no backend
specific code, and Windows builds, but Direct3D, Metal and Vulkan were
not run.

## Versions

Tags are named after the Gio release they build on: `v0.10.3-fish.1`,
`v0.10.3-fish.2` for fixes, then `v0.10.4-fish.1` once rebased on the
next Gio release.

## License

Same as Gio: Unlicense or MIT, see LICENSE. The original authors' notices
are kept; the changes are under the same terms.
