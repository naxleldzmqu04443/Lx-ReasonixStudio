package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestClipboardImagePayloadsPreserveOriginalPNGAndAlpha(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 0x11, G: 0x22, B: 0x33, A: 0x00})
	img.SetNRGBA(1, 0, color.NRGBA{R: 0xaa, G: 0xbb, B: 0xcc, A: 0x7f})
	var source bytes.Buffer
	if err := png.Encode(&source, img); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "transparent.png")
	if err := os.WriteFile(path, source.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	pngPayload, dib, err := clipboardImagePayloads(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pngPayload, source.Bytes()) {
		t.Fatal("PNG clipboard payload was re-encoded instead of preserving source bytes")
	}
	if got := binary.LittleEndian.Uint32(dib[0:4]); got != 124 {
		t.Fatalf("DIBV5 header size = %d, want 124", got)
	}
	if got := int32(binary.LittleEndian.Uint32(dib[4:8])); got != 2 {
		t.Fatalf("DIBV5 width = %d, want 2", got)
	}
	if got := int32(binary.LittleEndian.Uint32(dib[8:12])); got != -1 {
		t.Fatalf("DIBV5 height = %d, want -1 (top-down)", got)
	}
	if got := binary.LittleEndian.Uint32(dib[52:56]); got != 0xff000000 {
		t.Fatalf("DIBV5 alpha mask = %#x, want %#x", got, uint32(0xff000000))
	}
	wantPixels := []byte{0x33, 0x22, 0x11, 0x00, 0xcc, 0xbb, 0xaa, 0x7f}
	if !bytes.Equal(dib[124:], wantPixels) {
		t.Fatalf("DIBV5 BGRA pixels = %x, want %x", dib[124:], wantPixels)
	}
}
