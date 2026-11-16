package boot

import (
	"context"
	"strings"
	"testing"

	"reasonix/internal/config"
)

func TestBuildSelectsWorkPracticePolicyWithPromptOptimization(t *testing.T) {
	for _, tc := range []struct {
		name, setting, want, absent string
	}{
		{"default", "", config.OptimizedWorkPracticePolicy, config.WorkPracticePolicy},
		{"enabled", "true", config.OptimizedWorkPracticePolicy, config.WorkPracticePolicy},
		{"disabled", "false", config.WorkPracticePolicy, config.OptimizedWorkPracticePolicy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := robustTempDir(t)
			t.Chdir(dir)
			contents := `
default_model = "test-model"

[agent]
system_prompt = "BASE"

[[providers]]
name = "test-model"
kind = "openai"
base_url = "https://example.invalid"
model = "x"
api_key_env = "REASONIX_TEST_KEY_UNSET"
`
			if tc.setting != "" {
				contents += "\n[desktop]\nwait_timeout_hint_enabled = " + tc.setting + "\n"
			}
			writeFile(t, dir, "reasonix.toml", contents)
			ctrl, err := Build(context.Background(), Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer ctrl.Close()
			sys := systemMessage(ctrl.History())
			wantPrefix := strings.Join([]string{"BASE", config.UserDecisionPolicy, tc.want, config.ToolBatchPolicy, config.LanguagePolicy}, "\n\n")
			if !strings.HasPrefix(sys, wantPrefix) || strings.Contains(sys, tc.absent) {
				t.Fatalf("unexpected policy selection:\n%s", sys)
			}
			if got := strings.Contains(sys, config.BackgroundJobWaitPolicy); got != (tc.setting != "false") {
				t.Fatalf("wait hint present = %t for setting %q", got, tc.setting)
			}
		})
	}
}

func TestWorkPracticePolicyCarriesNoEnvironmentSpecificClaims(t *testing.T) {
	for _, unwanted := range []string{"offline", "proxy", "stop retrying", "avoid repeated full-suite runs", "pre-exist"} {
		if strings.Contains(strings.ToLower(config.WorkPracticePolicy), unwanted) {
			t.Errorf("work practice policy must not assert %q", unwanted)
		}
	}
}

func TestBuildInjectsOfflineNoteOnlyWhenEnvironmentDeclaresIt(t *testing.T) {
	build := func(t *testing.T, environmentSection string) string {
		t.Helper()
		dir := robustTempDir(t)
		t.Chdir(dir)
		writeFile(t, dir, "reasonix.toml", `
default_model = "test-model"

[agent]
system_prompt = "BASE"

[[providers]]
name = "test-model"
kind = "openai"
base_url = "https://example.invalid"
model = "x"
api_key_env = "REASONIX_TEST_KEY_UNSET"
`+environmentSection)

		ctrl, err := Build(context.Background(), Options{})
		if err != nil {
			t.Fatalf("Build: %v", err)
		}
		defer ctrl.Close()
		return systemMessage(ctrl.History())
	}

	if sys := build(t, ""); strings.Contains(sys, config.OfflineEnvironmentNote) {
		t.Fatalf("undeclared environment includes offline note:\n%s", sys)
	}
	if sys := build(t, "\n[environment]\noffline = true\n"); !strings.Contains(sys, config.OfflineEnvironmentNote) {
		t.Fatalf("declared offline environment missing note:\n%s", sys)
	}
	sys := build(t, "\n[environment]\nenabled = false\noffline = true\n")
	if !strings.Contains(sys, config.OfflineEnvironmentNote) {
		t.Fatal("offline declaration must survive disabled probing")
	}
	if strings.Contains(sys, "## Environment") {
		t.Fatal("disabled probing must suppress the environment section")
	}
}
