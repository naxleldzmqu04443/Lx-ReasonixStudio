package agent

import (
	"path/filepath"
	"strings"
	"testing"

	"reasonix/internal/event"
	"reasonix/internal/provider"
	"reasonix/internal/tool"
)

func TestPressurePruneKeepsCanonicalAndCanAvoidSummary(t *testing.T) {
	body := strings.Repeat("large exact output ", 900)
	sess := NewSession("system")
	sess.Add(provider.Message{Role: provider.RoleUser, Content: "task"})
	sess.Add(provider.Message{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "call-1", Name: "read_file", Arguments: `{}`}}})
	sess.Add(provider.Message{Role: provider.RoleTool, Name: "read_file", ToolCallID: "call-1", Content: body})
	a := New(&fakeProvider{reply: "summary must not run"}, tool.NewRegistry(), sess, Options{
		ContextWindow: 100_000, CompactRatio: 0.24, SessionPath: filepath.Join(t.TempDir(), "session.jsonl"),
	}, event.Discard)
	visible := a.modelVisibleMessages()
	source := a.estimatedVisibleRequestTokens(visible)
	applied, err := a.pruneToolResultsAtPressure(visible, source, CompactionTriggerPressure)
	if err != nil || !applied {
		t.Fatalf("pressure prune applied=%t err=%v", applied, err)
	}
	if got := sess.Messages[3].Content; got != body {
		t.Fatal("pressure prune rewrote canonical tool output")
	}
	view := a.modelVisibleMessages()
	if strings.Contains(view[3].Content, body) || !strings.Contains(view[3].Content, snippedMarker) {
		t.Fatalf("projection did not bound the tool result: %q", view[3].Content[:min(120, len(view[3].Content))])
	}
	if a.sess.compactionState.LastReceipt.Action != "prune" || a.sess.compactionState.CompactionCount != 0 {
		t.Fatalf("state = %+v, want prune receipt without a summary count", a.sess.compactionState)
	}
}

func TestFoldBoundaryAdvancesOnlyPastProjectionBody(t *testing.T) {
	inside := mapFoldBoundary(3, 5, 20, true)
	if inside.Covered != 20 || inside.BodySuffixFrom != 3 {
		t.Fatalf("inside body = %+v", inside)
	}
	past := mapFoldBoundary(8, 5, 20, true)
	if past.Covered != 23 || past.BodySuffixFrom != 5 {
		t.Fatalf("past body = %+v", past)
	}
}

func TestSummaryPreambleRequiresDirectContinuation(t *testing.T) {
	content := formatSummaryMessage("pending: run tests").Content
	for _, want := range []string{"continue the task directly", "Do not acknowledge", "do not finalize merely because compaction occurred"} {
		if !strings.Contains(content, want) {
			t.Fatalf("checkpoint preamble missing %q: %s", want, content)
		}
	}
}
