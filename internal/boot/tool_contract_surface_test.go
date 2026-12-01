package boot

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"reasonix/internal/provider"
)

// unifiedBootToolNames is the provider-visible surface shared by every Agent
// role setting under identical configuration (core tools + host-control tools).
func unifiedBootToolNames() []string {
	names := []string{
		"ask",
		"bash",
		"bash_output",
		"complete_step",
		"compress",
		"context_budget",
		"edit_file",
		"kill_shell",
		"read_file",
		"recall",
		"schedule_create",
		"schedule_delete",
		"schedule_list",
		"show_image",
		"todo_write",
		"update_goal",
		"use_capability",
		"view_image",
		"wait",
		"write_file",
	}
	if desktopBuiltinBrowser {
		names = append(names, "browser_act", "browser_find", "browser_open", "browser_read")
		slices.Sort(names)
	}
	return names
}

func TestBootToolContractMatchesProviderVisibleSurface(t *testing.T) {
	for _, tc := range []struct {
		name      string
		tokenMode string
	}{
		{name: "default", tokenMode: ""},
		{name: "economy", tokenMode: TokenModeEconomy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateConfigHome(t)
			dir := robustTempDir(t)
			t.Chdir(dir)
			writeFile(t, dir, "reasonix.toml", `
default_model = "test-model"

[agent]
system_prompt = "BASE"

[[providers]]
name = "test-model"
kind = "boot-token-profile-test"
model = "x"
vision = true
`)

			req, entries := captureTokenProfileSurface(t, tc.tokenMode)
			wantNames := unifiedBootToolNames()
			if got := toolSchemaNames(req.Tools); !reflect.DeepEqual(got, wantNames) {
				t.Fatalf("%s provider-visible tool surface changed\ngot  %v\nwant %v", tc.name, got, wantNames)
			}
			if len(entries) != len(req.Tools) {
				t.Fatalf("contract entries = %d, provider tools = %d\ncontract=%v\nprovider=%v", len(entries), len(req.Tools), contractEntryNames(entries), toolSchemaNames(req.Tools))
			}
			for i, e := range entries {
				s := req.Tools[i]
				if e.Name != s.Name {
					t.Fatalf("tool[%d] name = %q, want %q\ncontract=%v\nprovider=%v", i, e.Name, s.Name, contractEntryNames(entries), toolSchemaNames(req.Tools))
				}
				if e.Description != strings.TrimSpace(s.Description) {
					t.Fatalf("%s description drift\ncontract=%q\nprovider=%q", e.Name, e.Description, s.Description)
				}
				if !json.Valid(e.Schema) {
					t.Fatalf("%s contract schema is invalid JSON: %s", e.Name, e.Schema)
				}
				if got := string(provider.CanonicalizeSchema(e.Schema)); got != string(e.Schema) {
					t.Fatalf("%s contract schema is not canonical", e.Name)
				}
				if string(e.Schema) != string(s.Parameters) {
					t.Fatalf("%s schema drift\ncontract=%s\nprovider=%s", e.Name, e.Schema, s.Parameters)
				}
			}
			readOnly := map[string]bool{}
			for _, e := range entries {
				readOnly[e.Name] = e.ReadOnly
			}
			for name, want := range map[string]bool{
				"bash":           false,
				"read_file":      true,
				"show_image":     true,
				"use_capability": true,
				"view_image":     true,
			} {
				got, ok := readOnly[name]
				if !ok {
					t.Fatalf("contract missing %s; tools=%v", name, contractEntryNames(entries))
				}
				if got != want {
					t.Fatalf("%s ReadOnly = %v, want %v", name, got, want)
				}
			}
			if _, ok := readOnly["connect_tool_source"]; ok {
				t.Fatalf("connect_tool_source must not appear on the provider-visible surface")
			}
		})
	}
}
