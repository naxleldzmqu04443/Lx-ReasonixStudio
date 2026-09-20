package agent

import (
	"encoding/base64"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"strings"
	"sync"

	_ "golang.org/x/image/webp"

	"reasonix/internal/provider"
)

const (
	fallbackImageInputTokens = 1024
	maxImageInputTokens      = 8192
	imageHeaderReadLimit     = 1 << 20
)

type imageTokenCacheKey struct {
	size int
	head string
	tail string
}

var imageTokenEstimateCache sync.Map

func messagesImageInputTokens(msgs []provider.Message) int {
	total := 0
	for _, m := range msgs {
		if m.LocalOnly {
			continue
		}
		total += messageImageInputTokens(m)
	}
	return total
}

func messageImageInputTokens(m provider.Message) int {
	total := 0
	for _, ref := range m.Images {
		total += imageInputTokens(ref)
	}
	return total
}

func imageInputTokens(ref string) int {
	if ref == "" {
		return 0
	}
	key := imageTokenKey(ref)
	if cached, ok := imageTokenEstimateCache.Load(key); ok {
		return cached.(int)
	}
	tokens := decodeImageInputTokens(ref)
	imageTokenEstimateCache.Store(key, tokens)
	return tokens
}

func imageTokenKey(ref string) imageTokenCacheKey {
	const edge = 64
	key := imageTokenCacheKey{size: len(ref), head: ref}
	if len(ref) <= edge*2 {
		return key
	}
	key.head = ref[:edge]
	key.tail = ref[len(ref)-edge:]
	return key
}

func decodeImageInputTokens(ref string) int {
	comma := strings.IndexByte(ref, ',')
	if comma < 0 || !strings.HasPrefix(strings.ToLower(ref[:comma]), "data:image/") ||
		!strings.Contains(strings.ToLower(ref[:comma]), ";base64") {
		return fallbackImageInputTokens
	}
	decoded := base64.NewDecoder(base64.StdEncoding, strings.NewReader(ref[comma+1:]))
	cfg, _, err := image.DecodeConfig(io.LimitReader(decoded, imageHeaderReadLimit))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return fallbackImageInputTokens
	}
	return imageDimensionsInputTokens(cfg.Width, cfg.Height)
}

func imageDimensionsInputTokens(width, height int) int {
	w, h := float64(width), float64(height)
	if longest := math.Max(w, h); longest > 2048 {
		scale := 2048 / longest
		w, h = w*scale, h*scale
	}
	if shortest := math.Min(w, h); shortest > 768 {
		scale := 768 / shortest
		w, h = w*scale, h*scale
	}
	tiles := int(math.Ceil(w/512) * math.Ceil(h/512))
	tileEstimate := 85 + 170*max(1, tiles)
	pixelEstimate := int(math.Ceil(w * h / 750))
	return min(max(max(tileEstimate, pixelEstimate), 256), maxImageInputTokens)
}
