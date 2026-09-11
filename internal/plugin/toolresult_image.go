// toolresult_image.go — what an MCP tool result's image must satisfy to travel.
package plugin

import (
	"encoding/base64"
	"fmt"
	"strings"

	"reasonix/internal/visionimage"
)

const (
	maxToolResultImageBytes = 4 << 20
	maxToolResultImages     = 5
)

var toolResultImageMimes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/gif":  true,
	"image/webp": true,
}

func toolResultImage(mime, data string, kept int) (placeholder, url string) {
	if kept >= maxToolResultImages {
		return "[image omitted: per-result image limit reached]", ""
	}
	mime = strings.ToLower(strings.TrimSpace(mime))
	if mime == "" {
		mime = "image/png"
	}
	if !toolResultImageMimes[mime] {
		return "[image omitted: unsupported type " + mime + "]", ""
	}
	data = strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', '\t', ' ':
			return -1
		}
		return r
	}, data)
	if data == "" {
		return "[image omitted: no data]", ""
	}
	if len(data) > maxToolResultImageBytes {
		return fmt.Sprintf("[image omitted: %d bytes exceeds the %d-byte limit]", len(data), maxToolResultImageBytes), ""
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "[image omitted: invalid base64]", ""
	}
	fitted, fittedMime, err := visionimage.Fit(raw, visionimage.DetectMime(raw))
	if err != nil {
		return "[image omitted: " + err.Error() + "]", ""
	}
	if fittedMime == mime && len(fitted) == len(raw) {
		return "[image: " + mime + "]", "data:" + mime + ";base64," + data
	}
	return "[image: " + fittedMime + "]", "data:" + fittedMime + ";base64," + base64.StdEncoding.EncodeToString(fitted)
}
