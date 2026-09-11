package builtin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"os"
	"strings"

	"reasonix/internal/tool"
)

type showImage struct {
	workDir     string
	paths       *PathResolver
	forbidRoots []string
}

func init()                    { tool.RegisterBuiltin(showImage{}) }
func (showImage) Name() string { return "show_image" }
func (showImage) Description() string {
	return "Display an existing local image inline to the user only when seeing it materially helps them evaluate, verify, compare, or use the result—for example, after creating or editing an image, capturing a screenshot requested by the user, or when the user explicitly asks to see it. Avoid using this tool for routine image inspection, intermediate screenshots, duplicate displays, decorative output, or when a concise text response is sufficient. This tool only presents the image; it does not analyze or modify it. Use view_image when you need to inspect the image yourself."
}
func (showImage) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"Image file path to display"}},"required":["path"]}`)
}
func (showImage) ReadOnly() bool { return true }
func (s showImage) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	text, _, err := s.ExecuteWithDisplayArtifact(ctx, args)
	return text, err
}
func (s showImage) ExecuteWithDisplayArtifact(ctx context.Context, args json.RawMessage) (string, string, error) {
	var p struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", "", fmt.Errorf("invalid args: %w", err)
	}
	if strings.TrimSpace(p.Path) == "" {
		return "", "", fmt.Errorf("path is required")
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	rp := resolveReadablePath(s.workDir, p.Path, s.paths)
	if confineRead(s.forbidRoots, rp.Path) {
		return "", "", fmt.Errorf("read %s: file not found", rp.DisplayPath)
	}
	info, err := os.Stat(rp.Path)
	if err != nil {
		return "", "", fmt.Errorf("read %s: %s", rp.DisplayPath, rp.ErrorText(err))
	}
	if !info.Mode().IsRegular() {
		return "", "", fmt.Errorf("%s is not a regular image file", rp.DisplayPath)
	}
	if info.Size() > viewImageMaxBytes {
		return "", "", fmt.Errorf("image exceeds 3 MiB limit")
	}
	f, err := os.Open(rp.Path)
	if err != nil {
		return "", "", fmt.Errorf("read %s: %s", rp.DisplayPath, rp.ErrorText(err))
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, viewImageMaxBytes+1))
	if err != nil {
		return "", "", fmt.Errorf("read %s: %s", rp.DisplayPath, rp.ErrorText(err))
	}
	if len(data) > viewImageMaxBytes {
		return "", "", fmt.Errorf("image exceeds 3 MiB limit")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", "", fmt.Errorf("invalid or unsupported image: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > viewImageMaxPixels {
		return "", "", fmt.Errorf("image exceeds 40 million pixel limit")
	}
	mime := map[string]string{"png": "image/png", "jpeg": "image/jpeg", "gif": "image/gif", "webp": "image/webp"}[format]
	if mime == "" {
		return "", "", fmt.Errorf("unsupported image format %q", format)
	}
	artifact, err := archiveImage(s.workDir, "show-image", data, mime)
	if err != nil {
		return "", "", fmt.Errorf("preserve image: %w", err)
	}
	return fmt.Sprintf("[image: %s, %dx%d] Displayed %s", mime, cfg.Width, cfg.Height, rp.DisplayPath), artifact, nil
}
