# mygo-screenshot

Zero-cgo screen capture plugin for [MyGo](https://github.com/egoist/mygo) native UI (macOS, Windows, Linux).

MyGo has no built-in way to capture the screen. This plugin fills that gap:
capture a display, a region, or a window, as an `image.RGBA` you can encode
or process however you like.

## Status

Early skeleton. The API is defined; platform implementations are in progress.

- Windows: pure Go (GDI), no permission needed
- Linux: pure Go (X11; Wayland via xdg-desktop-portal)
- macOS: precompiled native library shipped beside the app (zero cgo on the Go side)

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
