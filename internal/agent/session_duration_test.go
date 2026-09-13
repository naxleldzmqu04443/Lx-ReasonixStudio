package agent

import (
	"testing"
	"time"

	"reasonix/internal/provider"
)

func TestSessionWorkDurationTotalsMaximumPerRun(t *testing.T) {
	messages := []provider.Message{
		{Role: provider.RoleSystem, Content: "system"},
		{Role: provider.RoleUser, Content: "first", CreatedAt: 1_000},
		{Role: provider.RoleAssistant, WorkDurationMs: 2_000},
		{Role: provider.RoleTool, WorkDurationMs: 500},
		{Role: provider.RoleAssistant, WorkDurationMs: 7_000},
		{Role: provider.RoleUser, Content: "second", CreatedAt: 10_000},
		{Role: provider.RoleAssistant, WorkDurationMs: 3_000},
	}
	if got := sessionWorkDurationMsAt(messages, false, time.UnixMilli(20_000)); got != 10_000 {
		t.Fatalf("duration = %d, want 10000", got)
	}
}

func TestSessionWorkDurationKeepsTickingWhileActive(t *testing.T) {
	messages := []provider.Message{
		{Role: provider.RoleUser, Content: "do it", CreatedAt: 10_000},
		{Role: provider.RoleAssistant, WorkDurationMs: 2_000},
	}
	if got := sessionWorkDurationMsAt(messages, true, time.UnixMilli(22_345)); got != 12_345 {
		t.Fatalf("active duration = %d, want 12345", got)
	}
}

func TestSessionWorkDurationDoesNotSplitSteer(t *testing.T) {
	messages := []provider.Message{
		{Role: provider.RoleUser, Content: "start", CreatedAt: 10_000},
		{Role: provider.RoleAssistant, WorkDurationMs: 3_000},
		{Role: provider.RoleUser, Content: MidTurnSteerPrefix + "\n\nadd this", CreatedAt: 14_000},
		{Role: provider.RoleAssistant, WorkDurationMs: 8_000},
	}
	if got := sessionWorkDurationMsAt(messages, false, time.UnixMilli(30_000)); got != 8_000 {
		t.Fatalf("steered duration = %d, want 8000", got)
	}
}

func TestSessionWorkDurationCacheInvalidatesWhenConversationAdvances(t *testing.T) {
	session := &Session{Messages: []provider.Message{
		{Role: provider.RoleUser, Content: "first"},
		{Role: provider.RoleAssistant, WorkDurationMs: 4_000},
	}}
	if got := session.WorkDurationMs(false); got != 4_000 {
		t.Fatalf("initial duration = %d, want 4000", got)
	}
	session.Add(provider.Message{Role: provider.RoleUser, Content: "second"})
	session.Add(provider.Message{Role: provider.RoleAssistant, WorkDurationMs: 6_000})
	if got := session.WorkDurationMs(false); got != 10_000 {
		t.Fatalf("advanced duration = %d, want 10000", got)
	}
}
