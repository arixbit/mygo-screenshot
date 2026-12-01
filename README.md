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
- macOS: pure Go — CoreGraphics via purego, ScreenCaptureKit via the
  Objective-C runtime (purego/objc blocks). No prebuilt native library.
  macOS 14+ captures via ScreenCaptureKit; macOS 13 falls back to the
  legacy CoreGraphics calls. Pixels are converted to sRGB; Retina
  displays capture at full panel resolution. Verified:
  cross-compiles (amd64 + arm64) and vets clean; end-to-end capture and
  the permission flow verified on a real 4-display Mac (2026-12-01,
  pure-Go build, incl. Retina 2x pixel sizes; earlier helper-based
  build verified 2026-11-30).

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

MyGo-native variants take MyGo's own types — a `mygo.Display` from
`mygo.Screen.Displays()`, or one of your app's windows:

```go
img, err := screenshot.CaptureDisplayMygo(mygo.Screen.PrimaryDisplay())
img, err := screenshot.CaptureWindowMygo(win)
```

**Threading**: capture calls block (up to ~15 s on macOS, ~60 s on the
Wayland portal). MyGo runs bound methods and handlers on the main
thread, so call capture functions from a goroutine, not from a handler
directly.

## Known limitations

- The mouse cursor is never included.
- `CaptureWindow` is not available on Wayland; on X11, obscured parts
  of a window may be undefined; on Windows, some hardware-accelerated
  windows may capture as black.
- On macOS with mixed-scale displays (Retina + non-Retina), stitched
  multi-display captures may be offset; single-display and uniform-scale
  setups are exact.
- On macOS, `CaptureRect` captures each intersecting display in full
  and crops, so small regions of a large display cost a full capture.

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
