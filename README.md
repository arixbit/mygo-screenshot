# mygo-screenshot

Zero-cgo screen capture plugin for [MyGo](https://github.com/egoist/mygo) native UI (macOS, Windows, Linux).

MyGo has no built-in way to capture the screen. This plugin fills that gap:
capture a display, a region, or a window, as an `image.RGBA` you can encode
or process however you like.

## Status

Implemented on all three platforms; see `docs/design.md` for the design
(failure list and decisions).

- Windows: pure Go (GDI BitBlt + PrintWindow), no permission needed.
  Verified: cross-compiles and vets clean; runtime not yet verified on a
  real Windows machine.
- Linux: pure Go (X11 via xgb; Wayland via xdg-desktop-portal).
  Verified: X11 capture runs end-to-end under Xvfb (size and pixels
  checked). Wayland portal path is implemented but not yet verified on a
  real Wayland session.
- macOS: precompiled native helper (`libmyscreenshot.dylib`, built from
  `native/macos/screenshot.m` by CI) loaded with purego — zero cgo on the
  Go side. macOS 14+ captures via ScreenCaptureKit; macOS 13 falls back
  to the legacy CoreGraphics calls. Verified: Go side cross-compiles and
  vets clean; the native library build and runtime are not yet verified
  on a real Mac.

Coordinates are virtual-desktop pixels (top-left origin, Y down). The
mouse cursor is not included. On Windows, declare Per-Monitor DPI
awareness in your app or coordinates may be virtualized by the OS.

## API

```go
img, err := screenshot.CaptureDisplay(0)
img, err := screenshot.CaptureRect(image.Rect(0, 0, 800, 600))
img, err := screenshot.CaptureWindow(windowID)

ok := screenshot.Permission()
err := screenshot.RequestPermission()
```

## Permissions

- **macOS**: screen capture requires the Screen Recording permission
  (System Settings → Privacy & Security → Screen & System Audio Recording).
  The grant belongs to the host app, not the plugin. If permission is
  missing, capture calls return `ErrNoPermission` instead of a wallpaper-only
  image. Note that ad-hoc signed apps have unstable grants across rebuilds;
  sign with a stable identifier (or a Developer ID) for distribution.
- **Windows**: no permission needed. DRM-protected content captures as black.
- **Linux**: X11 needs no permission. Wayland goes through the desktop
  portal, which asks the user for consent.

## License

MIT
