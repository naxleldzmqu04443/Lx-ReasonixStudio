package serve

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reasonix/internal/config"
	"reasonix/internal/control"
)

// A browser client cannot write the attachment file itself, so this endpoint is
// the one host step an image needs. It must hand back the exact "@path" token
// the turn parser resolves, or the reference silently reads as plain text.
func TestAttachmentSavesAndReturnsATurnReference(t *testing.T) {
	dir := t.TempDir()
	bc := NewBroadcaster()
	ctrl := control.New(control.Options{Runner: fakeRunner{}, Sink: bc, WorkspaceRoot: dir})
	srv := httptest.NewServer(New(ctrl, bc, config.ServeConfig{}).Handler())
	defer srv.Close()

	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]string{"mime": "image/png", "data": base64.StdEncoding.EncodeToString(buf.Bytes())})
	resp, err := http.Post(srv.URL+"/attachments", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("POST /attachments: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /attachments = %d", resp.StatusCode)
	}
	var got struct{ Path, Ref string }
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Ref != "@"+got.Path {
		t.Fatalf("ref = %q, want the path prefixed with @ (%q)", got.Ref, got.Path)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(got.Path))); err != nil {
		t.Fatalf("saved attachment is not under the workspace: %v", err)
	}
}

func TestAttachmentRefusesWhatIsNotAnImage(t *testing.T) {
	bc := NewBroadcaster()
	ctrl := control.New(control.Options{Runner: fakeRunner{}, Sink: bc, WorkspaceRoot: t.TempDir()})
	srv := httptest.NewServer(New(ctrl, bc, config.ServeConfig{}).Handler())
	defer srv.Close()

	junk, _ := json.Marshal(map[string]string{"mime": "image/png", "data": base64.StdEncoding.EncodeToString([]byte("not an image"))})
	resp, err := http.Post(srv.URL+"/attachments", "application/json", bytes.NewReader(junk))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST /attachments with junk = %d, want 400", resp.StatusCode)
	}
}

func TestAttachmentReferencesWorkspaceRelativeStableImage(t *testing.T) {
	dir := t.TempDir()
	stable := filepath.Join(dir, ".reasonix", "attachments", "show-image-stable.png")
	if err := os.MkdirAll(filepath.Dir(stable), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stable, mustPNG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	bc := NewBroadcaster()
	ctrl := control.New(control.Options{Runner: fakeRunner{}, Sink: bc, WorkspaceRoot: dir})
	srv := httptest.NewServer(New(ctrl, bc, config.ServeConfig{}).Handler())
	defer srv.Close()

	payload, _ := json.Marshal(map[string]string{
		"mime": "image/png",
		"name": "shown.png",
		"path": ".reasonix/attachments/show-image-stable.png",
	})
	resp, err := http.Post(srv.URL+"/attachments", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST workspace-relative image = %d", resp.StatusCode)
	}
	var got struct {
		Path    string `json:"path"`
		ImageID string `json:"imageId"`
		Name    string `json:"name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got.Path, ".reasonix/attachments/") || got.ImageID == "" || got.Name != "shown.png" {
		t.Fatalf("referenced attachment = %#v", got)
	}
}

func TestAttachmentPreviewReturnsWorkspaceImageAndRefusesEscape(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "preview.png"), mustPNG(t), 0o644); err != nil {
		t.Fatal(err)
	}
	bc := NewBroadcaster()
	ctrl := control.New(control.Options{Runner: fakeRunner{}, Sink: bc, WorkspaceRoot: dir})
	srv := httptest.NewServer(New(ctrl, bc, config.ServeConfig{}).Handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/attachments/preview?path=preview.png")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got struct {
		DataURL string `json:"dataUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(got.DataURL, "data:image/png;base64,") {
		t.Fatalf("preview = status %d, url %q", resp.StatusCode, got.DataURL)
	}

	outside, err := http.Get(srv.URL + "/attachments/preview?path=../outside.png")
	if err != nil {
		t.Fatal(err)
	}
	defer outside.Body.Close()
	if outside.StatusCode != http.StatusBadRequest {
		t.Fatalf("escaped preview = %d, want 400", outside.StatusCode)
	}
}

func mustPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
