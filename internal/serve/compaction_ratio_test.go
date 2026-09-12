package serve

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"reasonix/internal/config"
)

func compactionRatioRequest(t *testing.T, handler http.Handler, method string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "/compaction-ratio", bytes.NewReader(raw))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func readCompactionRatio(t *testing.T, handler http.Handler) compactionRatioView {
	t.Helper()
	rec := compactionRatioRequest(t, handler, http.MethodGet, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /compaction-ratio = %d", rec.Code)
	}
	var got compactionRatioView
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCompactionRatioPersistsValidValue(t *testing.T) {
	t.Setenv("REASONIX_HOME", t.TempDir())
	handler := New(&appearanceCtl{}, NewBroadcaster(), config.ServeConfig{}).Handler()
	if got := readCompactionRatio(t, handler); got.Ratio != 0.85 || got.DefaultRatio != 0.85 {
		t.Fatalf("default ratio = %+v, want 0.85", got)
	}
	rec := compactionRatioRequest(t, handler, http.MethodPost, map[string]any{"ratio": 0.42})
	if rec.Code != http.StatusOK {
		t.Fatalf("save ratio = %d: %s", rec.Code, rec.Body.String())
	}
	if got := readCompactionRatio(t, handler).Ratio; got != 0.42 {
		t.Fatalf("saved ratio = %v, want 0.42", got)
	}
	cfg, err := config.LoadUserConfigReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Agent.CompactRatio != 0.42 {
		t.Fatalf("stored ratio = %v, want 0.42", cfg.Agent.CompactRatio)
	}
}

func TestCompactionRatioRejectsInvalidValueWithoutOverwriting(t *testing.T) {
	for _, ratio := range []float64{0.09, 0.91, 0.333} {
		t.Run(strconv.FormatFloat(ratio, 'f', -1, 64), func(t *testing.T) {
			t.Setenv("REASONIX_HOME", t.TempDir())
			handler := New(&appearanceCtl{}, NewBroadcaster(), config.ServeConfig{}).Handler()
			rec := compactionRatioRequest(t, handler, http.MethodPost, map[string]any{"ratio": ratio})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("save invalid ratio %v = %d", ratio, rec.Code)
			}
			if got := readCompactionRatio(t, handler).Ratio; got != 0.85 {
				t.Fatalf("invalid ratio %v overwrote stored value with %v", ratio, got)
			}
		})
	}
}
