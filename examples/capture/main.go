// Command capture takes a screenshot of display 0 and writes it as PNG.
//
// Usage: capture [output.png]
package main

import (
	"fmt"
	"image/png"
	"os"

	screenshot "github.com/arixbit/mygo-screenshot"
)

func main() {
	out := "screenshot.png"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}

	fmt.Printf("displays: %d\n", screenshot.NumDisplays())
	for i := 0; i < screenshot.NumDisplays(); i++ {
		fmt.Printf("  display %d: %v\n", i, screenshot.DisplayBounds(i))
	}
	fmt.Printf("permission: %v\n", screenshot.Permission())

	img, err := screenshot.CaptureDisplay(0)
	if err != nil {
		fmt.Fprintf(os.Stderr, "capture failed: %v\n", err)
		os.Exit(1)
	}
	f, err := os.Create(out)
	if err != nil {
		fmt.Fprintf(os.Stderr, "create %s: %v\n", out, err)
		os.Exit(1)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		fmt.Fprintf(os.Stderr, "encode png: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s (%dx%d)\n", out, img.Bounds().Dx(), img.Bounds().Dy())
}
