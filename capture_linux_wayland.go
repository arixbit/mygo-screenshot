//go:build linux

package screenshot

import (
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"net/url"
	"os"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
)

// portalTokenSeq makes each portal request's handle_token unique, so
// concurrent captures do not share one request path.
var portalTokenSeq atomic.Uint64

func portalToken() string {
	return fmt.Sprintf("mygo_screenshot_%d_%d", os.Getpid(), portalTokenSeq.Add(1))
}

// portalCapture captures the whole screen through xdg-desktop-portal.
// The portal asks the user for consent and returns a file URI to a PNG.
func portalCapture() (*image.RGBA, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("screenshot: connect to session bus: %w", err)
	}
	defer conn.Close()

	// Subscribe to the Response signal before making the request so the
	// reply cannot race past us.
	if err := conn.AddMatchSignal(
		dbus.WithMatchInterface("org.freedesktop.portal.Request"),
		dbus.WithMatchMember("Response"),
	); err != nil {
		return nil, fmt.Errorf("screenshot: subscribe to portal response: %w", err)
	}
	sigCh := make(chan *dbus.Signal, 4)
	conn.Signal(sigCh)
	defer conn.RemoveSignal(sigCh)

	obj := conn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop")
	options := map[string]dbus.Variant{
		"interactive":  dbus.MakeVariant(false),
		"handle_token": dbus.MakeVariant(portalToken()),
	}
	var requestPath dbus.ObjectPath
	call := obj.Call("org.freedesktop.portal.Screenshot.Screenshot", 0, "", options)
	if call.Err != nil {
		return nil, fmt.Errorf("screenshot: portal Screenshot call: %w", call.Err)
	}
	if err := call.Store(&requestPath); err != nil {
		return nil, fmt.Errorf("screenshot: portal Screenshot reply: %w", err)
	}

	timeout := time.After(60 * time.Second)
	for {
		select {
		case sig := <-sigCh:
			if sig.Path != requestPath || len(sig.Body) < 2 {
				continue
			}
			response, _ := sig.Body[0].(uint32)
			results, _ := sig.Body[1].(map[string]dbus.Variant)
			switch response {
			case 0:
				uriVar, ok := results["uri"]
				if !ok {
					return nil, fmt.Errorf("screenshot: portal response has no uri")
				}
				uri, _ := uriVar.Value().(string)
				return loadPortalPNG(uri)
			case 1:
				return nil, ErrNoPermission
			default:
				return nil, fmt.Errorf("screenshot: portal capture ended with response %d", response)
			}
		case <-timeout:
			return nil, fmt.Errorf("screenshot: portal capture timed out")
		}
	}
}

func loadPortalPNG(uri string) (*image.RGBA, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return nil, fmt.Errorf("screenshot: parse portal uri: %w", err)
	}
	if u.Scheme != "file" {
		return nil, fmt.Errorf("screenshot: unexpected portal uri scheme %q", u.Scheme)
	}
	path := u.Path
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("screenshot: open portal image: %w", err)
	}
	defer f.Close()
	defer os.Remove(path) // the portal hands us a temp file; clean up

	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("screenshot: decode portal image: %w", err)
	}
	b := img.Bounds()
	out, err := newRGBA(b.Dx(), b.Dy())
	if err != nil {
		return nil, err
	}
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	return out, nil
}
