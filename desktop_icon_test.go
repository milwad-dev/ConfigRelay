package main

import (
	"image/png"
	"os"
	"testing"
)

func TestLinuxDesktopIcon(t *testing.T) {
	// The launcher installs this asset in hicolor/128x128. GTK must be able
	// to load it without an optional SVG decoder.
	f, err := os.Open("linux/icon.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	icon, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if size := icon.Bounds().Size(); size.X != 128 || size.Y != 128 {
		t.Fatalf("Linux icon size %v, want 128x128", size)
	}
}
