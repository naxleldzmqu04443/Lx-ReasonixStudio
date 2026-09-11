package builtin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	_ "golang.org/x/image/webp"
	"reasonix/internal/tool"
	"reasonix/internal/visionimage"
)

const viewImageMaxBytes = 3 << 20
const viewImageMaxPixels = 40_000_000

type viewImage struct {
	workDir     string
	paths       *PathResolver
	forbidRoots []string
}

func init()                    { tool.RegisterBuiltin(viewImage{}) }
func (viewImage) Name() string { return "view_image" }
func (viewImage) Description() string {
	return "Visually inspect a local PNG, JPEG, GIF, or WebP only when pixels are necessary. Avoid calls when text, metadata, tool output, or prior inspection suffices; never use it redundantly. Use this instead of read_file for necessary image inspection. Limits: 3 MiB and 40 million pixels."
}
func (viewImage) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"Image file path"}},"required":["path"]}`)
}
func (viewImage) ReadOnly() bool { return true }
func (v viewImage) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	text, _, err := v.ExecuteWithImages(ctx, args)
	if err == nil {
		text += "\nVisual content requires a structured image channel and an image-capable model."
	}
	return text, err
}
func (v viewImage) ExecuteWithImages(ctx context.Context, args json.RawMessage) (string, []string, error) {
	text, images, _, err := v.ExecuteWithImageArtifact(ctx, args)
	return text, images, err
}

func (v viewImage) ExecuteWithImageArtifact(ctx context.Context, args json.RawMessage) (string, []string, string, error) {
	var p struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", nil, "", fmt.Errorf("invalid args: %w", err)
	}
	if strings.TrimSpace(p.Path) == "" {
		return "", nil, "", fmt.Errorf("path is required")
	}
	if err := ctx.Err(); err != nil {
		return "", nil, "", err
	}
	rp := resolveReadablePath(v.workDir, p.Path, v.paths)
	if confineRead(v.forbidRoots, rp.Path) {
		return "", nil, "", fmt.Errorf("read %s: file not found", rp.DisplayPath)
	}
	info, err := os.Stat(rp.Path)
	if err != nil {
		return "", nil, "", fmt.Errorf("read %s: %s", rp.DisplayPath, rp.ErrorText(err))
	}
	if !info.Mode().IsRegular() {
		return "", nil, "", fmt.Errorf("%s is not a regular image file", rp.DisplayPath)
	}
	if info.Size() > viewImageMaxBytes {
		return "", nil, "", fmt.Errorf("image exceeds 3 MiB limit")
	}
	f, err := os.Open(rp.Path)
	if err != nil {
		return "", nil, "", fmt.Errorf("read %s: %s", rp.DisplayPath, rp.ErrorText(err))
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, viewImageMaxBytes+1))
	if err != nil {
		return "", nil, "", fmt.Errorf("read %s: %s", rp.DisplayPath, rp.ErrorText(err))
	}
	if len(data) > viewImageMaxBytes {
		return "", nil, "", fmt.Errorf("image exceeds 3 MiB limit")
	}
	if err := ctx.Err(); err != nil {
		return "", nil, "", err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", nil, "", fmt.Errorf("invalid or unsupported image: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > viewImageMaxPixels {
		return "", nil, "", fmt.Errorf("image exceeds 40 million pixel limit")
	}
	mime := map[string]string{"png": "image/png", "jpeg": "image/jpeg", "gif": "image/gif", "webp": "image/webp"}[format]
	if mime == "" {
		return "", nil, "", fmt.Errorf("unsupported image format %q", format)
	}
	originalData, originalMIME := data, mime
	data, mime, err = visionimage.Fit(data, mime)
	if err != nil {
		return "", nil, "", fmt.Errorf("image cannot enter the model context: %w", err)
	}
	artifactPath, err := archiveViewImage(v.workDir, originalData, originalMIME)
	if err != nil {
		return "", nil, "", fmt.Errorf("preserve image: %w", err)
	}
	return fmt.Sprintf("[image: %s, %dx%d] %s", mime, cfg.Width, cfg.Height, rp.DisplayPath), []string{"data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)}, artifactPath, nil
}

func archiveViewImage(workDir string, data []byte, mime string) (string, error) {
	return archiveImage(workDir, "view-image", data, mime)
}

func archiveImage(workDir, prefix string, data []byte, mime string) (string, error) {
	ext := visionimage.Ext(mime)
	if ext == "" {
		return "", fmt.Errorf("unsupported image MIME type %q", mime)
	}
	root, err := filepath.Abs(workDir)
	if err != nil {
		return "", err
	}
	attachments := filepath.Join(root, ".reasonix", "attachments")
	for _, dir := range []string{filepath.Join(root, ".reasonix"), attachments} {
		info, statErr := os.Lstat(dir)
		if os.IsNotExist(statErr) {
			if err := os.Mkdir(dir, 0o755); err != nil && !os.IsExist(err) {
				return "", err
			}
			info, statErr = os.Lstat(dir)
		}
		if statErr != nil {
			return "", statErr
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return "", fmt.Errorf("%s is not a real directory", dir)
		}
	}
	sum := sha256.Sum256(data)
	name := fmt.Sprintf("%s-%x%s", prefix, sum[:12], ext)
	abs := filepath.Join(attachments, name)
	f, err := os.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if os.IsExist(err) {
		info, statErr := os.Lstat(abs)
		if statErr != nil || !info.Mode().IsRegular() {
			return "", fmt.Errorf("existing artifact is not a regular file")
		}
		held, readErr := os.ReadFile(abs)
		if readErr != nil || !bytes.Equal(held, data) {
			return "", fmt.Errorf("existing artifact does not match source image")
		}
		return filepath.Join(".reasonix", "attachments", name), nil
	}
	if err != nil {
		return "", err
	}
	written := false
	defer func() {
		_ = f.Close()
		if !written {
			_ = os.Remove(abs)
		}
	}()
	if _, err := f.Write(data); err != nil {
		return "", err
	}
	if err := f.Sync(); err != nil {
		return "", err
	}
	written = true
	return filepath.Join(".reasonix", "attachments", name), nil
}
