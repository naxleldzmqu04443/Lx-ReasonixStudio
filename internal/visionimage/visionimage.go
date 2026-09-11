// Package visionimage is the single judgement on whether an image may enter a
// model request. Every path that puts pixels on the wire asks here, because a
// rejected image can otherwise make every later turn in the session fail.
package visionimage

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const MaxDim = 1568

const maxDecodePixels = 50_000_000

var ErrUnfit = errors.New("image does not fit the vision budget")

func DetectMime(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	mime := http.DetectContentType(raw[:min(len(raw), 512)])
	if Ext(mime) == "" {
		return ""
	}
	return mime
}

func Ext(mime string) string {
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	}
	return ""
}

func Fit(raw []byte, mime string) ([]byte, string, error) {
	if Ext(mime) == "" {
		return nil, "", fmt.Errorf("%w: no decoder for %s here, so its dimensions cannot be checked", ErrUnfit, mime)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, "", fmt.Errorf("%w: the bytes do not decode as %s, so its dimensions cannot be checked", ErrUnfit, mime)
	}
	if cfg.Width <= MaxDim && cfg.Height <= MaxDim {
		return raw, mime, nil
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxDecodePixels {
		return nil, "", fmt.Errorf("%w: %dx%d is past the %d-pixel decode limit, so it cannot be downscaled — shrink it first",
			ErrUnfit, cfg.Width, cfg.Height, maxDecodePixels)
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", fmt.Errorf("%w: %dx%d failed to decode past its header", ErrUnfit, cfg.Width, cfg.Height)
	}
	w, h := scaledDims(cfg.Width, cfg.Height, MaxDim)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)

	var buf bytes.Buffer
	if mime == "image/png" || mime == "image/gif" {
		if err := png.Encode(&buf, dst); err != nil {
			return nil, "", fmt.Errorf("%w: re-encoding %dx%d as PNG failed", ErrUnfit, w, h)
		}
		return buf.Bytes(), "image/png", nil
	}
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, "", fmt.Errorf("%w: re-encoding %dx%d as JPEG failed", ErrUnfit, w, h)
	}
	return buf.Bytes(), "image/jpeg", nil
}

func scaledDims(w, h, m int) (int, int) {
	if w >= h {
		return m, max(h*m/w, 1)
	}
	return max(w*m/h, 1), m
}
