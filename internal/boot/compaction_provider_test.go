package boot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"reasonix/internal/config"
	"reasonix/internal/event"
)

func TestBuildUsesCompactionEffortOnlyForSummary(t *testing.T) {
	for _, tc := range []struct{ name, setting, want string }{
		{"default", "", "medium"},
		{"explicit", "low", "low"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			effort := make(chan string, 16)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Effort string `json:"reasoning_effort"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					http.Error(w, "invalid request", http.StatusBadRequest)
					return
				}
				effort <- req.Effort
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			}))
			defer server.Close()
			dir := robustTempDir(t)
			t.Chdir(dir)
			t.Setenv("REASONIX_COMPACTION_TEST_KEY", "dummy")
			writeFile(t, dir, "reasonix.toml", fmt.Sprintf(`
default_model = "test-model"
[agent]
system_prompt = "test system prompt"
[[providers]]
name = "test-model"
kind = "openai"
base_url = %q
model = "x"
api_key_env = "REASONIX_COMPACTION_TEST_KEY"
context_window = 64000
supported_efforts = ["low", "medium", "max"]
default_effort = "medium"
effort = "max"
[providers.model_overrides.x]
compaction_effort = %q
`, server.URL, tc.setting))
			cfgPath := filepath.Join(dir, "reasonix.toml")
			cfg := config.LoadForEdit(cfgPath)
			if err := cfg.SaveTo(cfgPath); err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			c, err := Build(ctx, Options{Sink: event.Discard})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			for _, input := range []string{strings.Repeat("original task details ", 1000), "follow-up"} {
				if err := c.Run(ctx, input); err != nil {
					t.Fatal(err)
				}
			}
			if err := c.Compact(ctx, ""); err != nil {
				t.Fatal(err)
			}
			if err := c.Run(ctx, "next question"); err != nil {
				t.Fatal(err)
			}
			close(effort)
			var got []string
			for level := range effort {
				got = append(got, level)
			}
			want := []string{"max", "max", tc.want, "max"}
			if !slices.Equal(got, want) {
				t.Fatalf("wire efforts = %v, want %v", got, want)
			}
		})
	}
}
