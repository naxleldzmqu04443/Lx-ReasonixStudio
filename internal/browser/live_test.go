package browser

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBrowserLiveOpenAndSnapshot(t *testing.T) {
	executable := os.Getenv("REASONIX_BROWSER_LIVE")
	if executable == "" {
		t.Skip("set REASONIX_BROWSER_LIVE to a Chromium executable")
	}
	root := t.TempDir()
	page := filepath.Join(root, "index.html")
	if err := os.WriteFile(page, []byte("<!doctype html><title>Reasonix browser smoke</title><main><h1>Bundled browser ready</h1><button>Continue</button></main>"), 0o600); err != nil {
		t.Fatal(err)
	}
	session := NewSession(Config{Launch: LaunchSpec{Executable: executable, ProfileDir: filepath.Join(t.TempDir(), "profile"), Headless: true, NoSandbox: true}, Roots: []string{root}})
	defer session.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tab, err := session.Open(ctx, page, "", true)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := session.Snapshot(ctx, tab.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(snapshot.Lines, "\n"); !strings.Contains(got, "Bundled browser ready") || !strings.Contains(got, "Continue") {
		t.Fatalf("snapshot did not contain the test page:\n%s", got)
	}
}
