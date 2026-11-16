package control

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"reasonix/internal/agent"
	"reasonix/internal/event"
	"reasonix/internal/provider"
	"reasonix/internal/tool"
)

type continuationTestProvider struct{ requests chan provider.Request }

func (p continuationTestProvider) Name() string { return "resume-test" }
func (p continuationTestProvider) Stream(_ context.Context, req provider.Request) (<-chan provider.Chunk, error) {
	p.requests <- req
	out := make(chan provider.Chunk, 1)
	out <- provider.Chunk{Type: provider.ChunkText, Text: "Finished the original task."}
	close(out)
	return out, nil
}

func TestContinueResponseUsesOriginalTurn(t *testing.T) {
	sess := agent.NewSession("system")
	sess.Add(provider.Message{Role: provider.RoleUser, Content: "original request", CreatedAt: 1})
	sess.Add(provider.Message{Role: provider.RoleTool, Name: provider.LocalOnlyToolName, ToolCallID: provider.LocalOnlyToolID,
		Content: agent.MidTurnSteerPrefix + "\nuse the current code", LocalOnly: true,
		InterruptedTurn: &provider.InterruptedTurnRecovery{Pending: true, Resumable: true}})
	requests := make(chan provider.Request, 1)
	done := make(chan event.Event, 1)
	sink := event.FuncSink(func(ev event.Event) {
		if ev.Kind == event.TurnDone {
			done <- ev
		}
	})
	executor := agent.New(continuationTestProvider{requests}, tool.NewRegistry(), sess, agent.Options{}, sink)
	c := New(Options{Runner: executor, Executor: executor, Sink: sink})
	defer c.Close()
	if err := c.ContinueResponse(); err != nil {
		t.Fatal(err)
	}
	select {
	case req := <-requests:
		if len(req.Messages) != 3 || req.Messages[1].Content != "original request" ||
			!strings.Contains(req.Messages[2].Content, "use the current code") {
			t.Fatalf("resumed request messages = %+v", req.Messages)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no provider request")
	}
	if ev := waitTurnDoneEvent(t, done); ev.Err != nil {
		t.Fatal(ev.Err)
	}
	waitIdle(t, c)
	if err := c.ContinueResponse(); !errors.Is(err, ErrNoInterruptedResponse) {
		t.Fatalf("continue after clean completion = %v", err)
	}
}
