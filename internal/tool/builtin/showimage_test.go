package builtin

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reasonix/internal/tool"
)

func TestShowImageCreatesDisplayOnlyStableArtifact(t *testing.T) {
	dir := t.TempDir()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 7, 9))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "result.png"), b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	target := (Workspace{Dir: dir}).Tools("show_image")[0]
	display, ok := target.(tool.DisplayArtifactTool)
	if !ok {
		t.Fatal("show_image must use the display-only artifact channel")
	}
	out, artifact, err := display.ExecuteWithDisplayArtifact(context.Background(), argsJSON(t, map[string]any{"path": "result.png"}))
	if err != nil || artifact == "" || !strings.Contains(out, "7x9") {
		t.Fatalf("output=%q artifact=%q err=%v", out, artifact, err)
	}
	if _, ok := target.(tool.ImageTool); ok {
		t.Fatal("show_image must not return pixels to the model vision channel")
	}
	held, err := os.ReadFile(filepath.Join(dir, artifact))
	if err != nil || !bytes.Equal(held, b.Bytes()) {
		t.Fatalf("stable artifact differs: err=%v", err)
	}
}
