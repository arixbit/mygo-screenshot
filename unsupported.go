//go:build !windows && !linux && !darwin

package screenshot

import (
	"image"

	"github.com/egoist/mygo"
)

func numDisplays() int                                   { return 0 }
func displayBounds(i int) image.Rectangle                { return image.Rectangle{} }
func captureDisplay(i int) (*image.RGBA, error)          { return nil, ErrUnsupported }
func captureRect(r image.Rectangle) (*image.RGBA, error) { return nil, ErrUnsupported }
func captureWindow(id uintptr) (*image.RGBA, error)      { return nil, ErrUnsupported }
func permission() bool                                   { return false }
func requestPermission() error                           { return ErrUnsupported }

func captureMygoDisplay(d mygo.Display) (*image.RGBA, error) { return nil, ErrUnsupported }
func captureMygoWindow(w *mygo.Window) (*image.RGBA, error)  { return nil, ErrUnsupported }
