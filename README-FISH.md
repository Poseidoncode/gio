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

On top of the unmodified v0.10.3 source.

Speed:

- **Editor and Selectable** (`widget`, `text`): only the paragraphs that
  changed are laid out again. On an Apple M1, a key press in a text of
  2000 lines went from 6.3 ms to 0.07 ms, and of 20000 lines from 62 ms
  to 0.2 ms, with the layout already cached.
- **Hit testing and op handling** (`io/input`, `internal/ops`, `op`): clip
  areas are created only when something inside needs input.
- **Drawing** (`gpu`): draws that share state go out together, unchanged
  shapes are not stenciled again every frame, small images share a texture
  atlas, and nested opacity layers share textures. The first three cut the
  draw calls of the Fish gallery by 44% to 60%. `GIO_NOBATCH=1`,
  `GIO_NOCOVERCACHE=1` and `GIO_NOIMAGEATLAS=1` turn them off for
  comparison.

Platforms:

- **X11 without cgo** (`app`, `internal/egl`, `internal/gl`):
  `CGO_ENABLED=0` builds on Linux X11.
- IBus and Fcitx5 input, keyboard layouts with AltGr and dead keys, large
  clipboard transfers, and fixes for closing and resizing X11 windows.

Fixes:

- Crashes and hangs in `gpu` on invalid transforms, NaN opacity and large
  images.
- Pointer leaks, lost Enter and Leave events, a drag and drop crash and
  wrong bounds of rotated areas in `io/input`.
- Word deletion, redo and word movement in `Editor`. Masked text is no
  longer copied to the clipboard.
- Panics on very large text and damaged bitmap glyphs.
- `golang.org/x/image` v0.43.0, for four vulnerabilities in the TIFF
  decoder.

## Differences from stock Gio

`text.Glyph.Runes` is a `uint32`, not a `uint16`. Code that converts it or
stores it in a `uint16` needs a change.

## Testing

`go test ./...` passes on macOS (Metal) and on Linux arm64 under Xvfb.
Windows and js/wasm were only cross-compiled, not run. Input methods and
window handling on X11 and Wayland have only their unit tests, and Direct3D
and Vulkan were not run.

## Versions

Tags are named after the Gio release they build on: `v0.10.3-fish.1`,
`v0.10.3-fish.2` for fixes, then `v0.10.4-fish.1` once rebased on the
next Gio release.

## License

Same as Gio: Unlicense or MIT, see LICENSE. The original authors' notices
are kept; the changes are under the same terms.
