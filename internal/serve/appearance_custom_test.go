package serve

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"reasonix/internal/config"
)

type appearanceCtl struct{ extensionCtl }

func (*appearanceCtl) ModelRef() string { return "" }
func (*appearanceCtl) Label() string    { return "" }

func appearanceRequest(t *testing.T, handler http.Handler, method string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "/appearance", bytes.NewReader(raw))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func readAppearance(t *testing.T, handler http.Handler) appearanceView {
	t.Helper()
	rec := appearanceRequest(t, handler, http.MethodGet, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /appearance = %d", rec.Code)
	}
	var got appearanceView
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAppearanceImageInputDefaultsOnAndPersistsExplicitChoice(t *testing.T) {
	t.Setenv("REASONIX_HOME", t.TempDir())
	handler := New(&appearanceCtl{}, NewBroadcaster(), config.ServeConfig{}).Handler()

	if !readAppearance(t, handler).ImageInputEnabled {
		t.Fatal("an upgraded config without the preference must keep image input enabled")
	}
	rec := appearanceRequest(t, handler, http.MethodPost, map[string]any{"imageInputEnabled": false})
	if rec.Code != http.StatusOK {
		t.Fatalf("disable image input = %d", rec.Code)
	}
	if readAppearance(t, handler).ImageInputEnabled {
		t.Fatal("disabled image input did not survive a fresh read")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Desktop.ImageInputEnabled == nil || *cfg.Desktop.ImageInputEnabled {
		t.Fatalf("stored image input preference = %v, want explicit false", cfg.Desktop.ImageInputEnabled)
	}

	// An older client does not know the field; saving another appearance value
	// must not silently turn the explicit choice back on.
	rec = appearanceRequest(t, handler, http.MethodPost, map[string]any{"zoom": 1.15})
	if rec.Code != http.StatusOK {
		t.Fatalf("legacy appearance save = %d", rec.Code)
	}
	if readAppearance(t, handler).ImageInputEnabled {
		t.Fatal("an omitted image input field overwrote the saved choice")
	}
}

func TestAppearanceCompletionNotificationsPersist(t *testing.T) {
	t.Setenv("REASONIX_HOME", t.TempDir())
	handler := New(&appearanceCtl{}, NewBroadcaster(), config.ServeConfig{}).Handler()
	if !readAppearance(t, handler).CompletionNotificationsEnabled {
		t.Fatal("completion notifications should default on")
	}
	rec := appearanceRequest(t, handler, http.MethodPost, map[string]any{"completionNotificationsEnabled": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("enable completion notifications = %d", rec.Code)
	}
	if !readAppearance(t, handler).CompletionNotificationsEnabled {
		t.Fatal("completion notification choice did not survive a fresh read")
	}
}

func TestAppearanceShowImageDefaultsOnAndPersistsExplicitChoice(t *testing.T) {
	t.Setenv("REASONIX_HOME", t.TempDir())
	handler := New(&appearanceCtl{}, NewBroadcaster(), config.ServeConfig{}).Handler()
	if !readAppearance(t, handler).ShowImageEnabled {
		t.Fatal("show_image must default on")
	}
	rec := appearanceRequest(t, handler, http.MethodPost, map[string]any{"showImageEnabled": false})
	if rec.Code != http.StatusOK {
		t.Fatalf("disable show_image = %d", rec.Code)
	}
	if readAppearance(t, handler).ShowImageEnabled {
		t.Fatal("show_image choice did not survive a fresh read")
	}
}

func TestAppearanceBuiltinBrowserDefaultsOnAndPersistsOff(t *testing.T) {
	t.Setenv("REASONIX_HOME", t.TempDir())
	handler := New(&appearanceCtl{}, NewBroadcaster(), config.ServeConfig{}).Handler()
	if !readAppearance(t, handler).BuiltinBrowserEnabled {
		t.Fatal("built-in browser must default on")
	}
	rec := appearanceRequest(t, handler, http.MethodPost, map[string]any{"builtinBrowserEnabled": false})
	if rec.Code != http.StatusOK {
		t.Fatalf("disable built-in browser = %d", rec.Code)
	}
	if readAppearance(t, handler).BuiltinBrowserEnabled {
		t.Fatal("built-in browser choice did not survive a fresh read")
	}
}
