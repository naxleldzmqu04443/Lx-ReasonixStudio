package builtin

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"reasonix/internal/browser"
)

func TestArchiveBrowserScreenshotPreservesReturnedBytes(t *testing.T) {
	root := t.TempDir()
	path, err := archiveBrowserScreenshot(root, "pane-1", "data:image/jpeg;base64,aGVsbG8=")
	if err != nil {
		t.Fatalf("archiveBrowserScreenshot: %v", err)
	}
	if !strings.Contains(filepath.Base(path), "browser-screenshot-") {
		t.Fatalf("artifact path %q does not identify a browser screenshot", path)
	}
	got, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatalf("read artifact: %v", err)
	}
	if string(got) != "hello" {
		t.Fatalf("artifact bytes = %q, want %q", got, "hello")
	}
}

func TestBrowserSnapshotArchiveReturnsEightyLinePreviewAndCompleteFiles(t *testing.T) {
	root := t.TempDir()
	lines := make([]string, 420)
	for i := range lines {
		lines[i] = "text line"
	}
	lines[200] = "button [e17] Submit"
	archive := newBrowserSnapshotArchive(root, "session-1")
	out, err := archive.render(browser.Snapshot{Tab: browser.TabInfo{ID: "t1", Context: "c1", URL: "https://example.test"}, Lines: lines})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"preview_lines":80`) || !strings.Contains(out, `"full_lines":420`) {
		t.Fatalf("unexpected snapshot metadata: %s", out)
	}
	if got := strings.Count(strings.Split(out, "--- INDEX PREVIEW ---\n")[1], "\n"); got < 80 {
		t.Fatalf("preview has %d lines, want at least 80", got)
	}
	entries, err := os.ReadDir(filepath.Join(root, ".reasonix", "attachments"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("archive created %d files, want full and index", len(entries))
	}
}

func TestBrowserSnapshotArchiveConcurrentCallsDoNotOverwrite(t *testing.T) {
	root := t.TempDir()
	archive := newBrowserSnapshotArchive(root, "session-1")
	snap := browser.Snapshot{Tab: browser.TabInfo{ID: "t1"}, Lines: []string{"heading Home", "button [e1] Go"}}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := archive.render(snap)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, ".reasonix", "attachments"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 16 {
		t.Fatalf("archive created %d files, want 16 unique full/index files", len(entries))
	}
}

func TestArchiveBrowserScreenshotRejectsNonDataURL(t *testing.T) {
	if _, err := archiveBrowserScreenshot(t.TempDir(), "pane-1", "not-an-image"); err == nil {
		t.Fatal("archiveBrowserScreenshot accepted a non-data URL")
	}
}
