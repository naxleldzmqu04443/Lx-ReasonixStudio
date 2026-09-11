package builtin

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reasonix/internal/tool"
)

func TestViewImageWorkspaceAndConfinement(t *testing.T) {
	dir := t.TempDir()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "picture.bin")
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	ts := (Workspace{Dir: dir}).Tools("view_image")
	if len(ts) != 1 {
		t.Fatalf("tools: %v", ts)
	}
	out, images, err := ts[0].(tool.ImageTool).ExecuteWithImages(context.Background(), argsJSON(t, map[string]any{"path": "picture.bin"}))
	if err != nil || !strings.Contains(out, "2x3") || len(images) != 1 || images[0] != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(b.Bytes()) {
		t.Fatalf("output=%s images=%v err=%v", out, images, err)
	}
	alias := filepath.Join(t.TempDir(), "alias.png")
	if err := os.Symlink(path, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, p := range []string{path, alias} {
		_, images, err := (viewImage{forbidRoots: realRoots([]string{dir})}).ExecuteWithImages(context.Background(), argsJSON(t, map[string]any{"path": p}))
		if err == nil || len(images) != 0 {
			t.Fatalf("forbidden image read: %s", p)
		}
	}
}

func TestViewImageDescriptionDiscouragesUnnecessaryVisualReads(t *testing.T) {
	description := (viewImage{}).Description()
	for _, phrase := range []string{"pixels are necessary", "Avoid calls", "prior inspection", "redundantly"} {
		if !strings.Contains(description, phrase) {
			t.Fatalf("description does not contain %q: %s", phrase, description)
		}
	}
}

func TestViewImageRejectsInvalidInputs(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string][]byte{"text.png": []byte("not an image"), "large.png": make([]byte, viewImageMaxBytes+1)} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
		_, images, err := (viewImage{}).ExecuteWithImages(context.Background(), argsJSON(t, map[string]any{"path": p}))
		if err == nil || len(images) != 0 {
			t.Fatalf("accepted %s", name)
		}
	}
	for _, p := range []string{"", dir, filepath.Join(dir, "missing")} {
		_, _, err := (viewImage{}).ExecuteWithImages(context.Background(), argsJSON(t, map[string]any{"path": p}))
		if err == nil {
			t.Fatalf("accepted %q", p)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := (viewImage{}).ExecuteWithImages(ctx, argsJSON(t, map[string]any{"path": "x"})); !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v", err)
	}
}

func TestViewImageAlwaysPreservesStableArtifact(t *testing.T) {
	dir := t.TempDir()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 5))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "temporary.png"), b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	args := argsJSON(t, map[string]any{"path": "temporary.png"})
	view := (Workspace{Dir: dir}).Tools("view_image")[0]
	out, images, artifact, err := view.(tool.ArtifactImageTool).ExecuteWithImageArtifact(context.Background(), args)
	if err != nil || artifact == "" || len(images) != 1 {
		t.Fatalf("output=%q artifact=%q images=%d err=%v", out, artifact, len(images), err)
	}
	if !strings.Contains(out, "temporary.png") || strings.Contains(out, artifact) {
		t.Fatalf("artifact leaked into model-visible output: %q", out)
	}
	held, err := os.ReadFile(filepath.Join(dir, artifact))
	if err != nil || !bytes.Equal(held, b.Bytes()) {
		t.Fatalf("stable artifact differs: err=%v", err)
	}
}

func TestViewImageExternalAlias(t *testing.T) {
	external := t.TempDir()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(external, "x.png"), b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	resolver := NewPathResolver()
	token := "__reasonix_external_folder/test/Images"
	resolver.RegisterReadRoot(token, external)
	ts := (Workspace{Dir: t.TempDir(), ReadPaths: resolver}).Tools("view_image")
	for _, name := range []string{"x.png", "missing.png"} {
		out, _, err := ts[0].(tool.ImageTool).ExecuteWithImages(context.Background(), argsJSON(t, map[string]any{"path": token + "/" + name}))
		if name == "x.png" && err != nil {
			t.Fatal(err)
		}
		if err != nil {
			out += err.Error()
		}
		if strings.Contains(out, external) || !strings.Contains(out, token) {
			t.Fatalf("alias not preserved: %s", out)
		}
	}
}
