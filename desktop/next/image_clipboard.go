package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"

	_ "golang.org/x/image/webp"
)

var pngSignature = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}

// clipboardImagePayloads keeps the original PNG byte stream intact and also
// builds a standard alpha-aware bitmap fallback for Windows paste targets that
// do not consume the registered PNG clipboard format.
func clipboardImagePayloads(path string) (pngBytes, dibV5 []byte, err error) {
	original, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	decoded, _, err := image.Decode(bytes.NewReader(original))
	if err != nil {
		return nil, nil, fmt.Errorf("decode image: %w", err)
	}

	if bytes.HasPrefix(original, pngSignature) {
		pngBytes = original
	} else {
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, decoded); err != nil {
			return nil, nil, fmt.Errorf("encode PNG clipboard payload: %w", err)
		}
		pngBytes = encoded.Bytes()
	}

	dibV5, err = encodeDIBV5(decoded)
	if err != nil {
		return nil, nil, err
	}
	return pngBytes, dibV5, nil
}

func encodeDIBV5(source image.Image) ([]byte, error) {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("image has invalid dimensions %dx%d", width, height)
	}
	if width > (int(^uint(0)>>1)-124)/(height*4) {
		return nil, fmt.Errorf("image dimensions are too large")
	}

	nrgba := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(nrgba, nrgba.Bounds(), source, bounds.Min, draw.Src)
	pixels := make([]byte, width*height*4)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			src := y*nrgba.Stride + x*4
			dst := (y*width + x) * 4
			pixels[dst+0] = nrgba.Pix[src+2] // blue
			pixels[dst+1] = nrgba.Pix[src+1] // green
			pixels[dst+2] = nrgba.Pix[src+0] // red
			pixels[dst+3] = nrgba.Pix[src+3] // alpha
		}
	}

	var out bytes.Buffer
	out.Grow(124 + len(pixels))
	values := []any{
		uint32(124), int32(width), int32(-height), uint16(1), uint16(32),
		uint32(3), uint32(len(pixels)), int32(0), int32(0), uint32(0), uint32(0),
		uint32(0x00ff0000), uint32(0x0000ff00), uint32(0x000000ff), uint32(0xff000000),
		uint32(0x73524742), // LCS_sRGB
	}
	for _, value := range values {
		if err := binary.Write(&out, binary.LittleEndian, value); err != nil {
			return nil, fmt.Errorf("encode DIBV5 header: %w", err)
		}
	}
	for range 9 + 3 { // color-space endpoints and gamma values
		_ = binary.Write(&out, binary.LittleEndian, uint32(0))
	}
	for _, value := range []uint32{4, 0, 0, 0} { // intent, profile data/size, reserved
		_ = binary.Write(&out, binary.LittleEndian, value)
	}
	if out.Len() != 124 {
		return nil, fmt.Errorf("invalid DIBV5 header size %d", out.Len())
	}
	out.Write(pixels)
	return out.Bytes(), nil
}
