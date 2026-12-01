package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"reasonix/internal/event"
	"reasonix/internal/provider"
	"reasonix/internal/tool"
)

type prioritySteerProvider struct {
	mu        sync.Mutex
	calls     int
	requests  []provider.Request
	firstDone chan struct{}
	release   chan struct{}
}

func (p *prioritySteerProvider) Name() string { return "priority-steer" }

func (p *prioritySteerProvider) Stream(ctx context.Context, req provider.Request) (<-chan provider.Chunk, error) {
	p.mu.Lock()
	p.calls++
	call := p.calls
	p.requests = append(p.requests, req)
	p.mu.Unlock()
	out := make(chan provider.Chunk)
	go func() {
		defer close(out)
		send := func(chunk provider.Chunk) bool {
			select {
			case out <- chunk:
				return true
			case <-ctx.Done():
				return false
			}
		}
		if call == 1 {
			tc := provider.ToolCall{ID: "call-old", Name: "old_direction", Arguments: `{}`}
			if !send(provider.Chunk{Type: provider.ChunkToolCall, ToolCall: &tc}) {
				return
			}
			close(p.firstDone)
			select {
			case <-p.release:
			case <-ctx.Done():
				return
			}
			send(provider.Chunk{Type: provider.ChunkDone})
			return
		}
		send(provider.Chunk{Type: provider.ChunkText, Text: "adjusted"})
		send(provider.Chunk{Type: provider.ChunkDone})
	}()
	return out, nil
}

type oldDirectionTool struct{ ran atomic.Int32 }

func (t *oldDirectionTool) Name() string        { return "old_direction" }
func (t *oldDirectionTool) Description() string { return "must be skipped when guidance arrives" }
func (t *oldDirectionTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{}}`)
}
func (t *oldDirectionTool) ReadOnly() bool { return false }
func (t *oldDirectionTool) Execute(context.Context, json.RawMessage) (string, error) {
	t.ran.Add(1)
	return "ran", nil
}

func TestSteersPreemptUnstartedToolsAndDrainFIFOIntoOneRequest(t *testing.T) {
	prov := &prioritySteerProvider{firstDone: make(chan struct{}), release: make(chan struct{})}
	oldTool := &oldDirectionTool{}
	reg := tool.NewRegistry()
	reg.Add(oldTool)
	a := New(prov, reg, NewSession(""), Options{}, event.Discard)

	done := make(chan error, 1)
	go func() { done <- a.Run(context.Background(), "start") }()
	select {
	case <-prov.firstDone:
	case <-time.After(2 * time.Second):
		t.Fatal("first model response did not reach its tool proposal")
	}
	if !a.Steer("first correction") || !a.Steer("second correction") {
		t.Fatal("active turn rejected queued guidance")
	}
	close(prov.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("run did not finish")
	}
	if got := oldTool.ran.Load(); got != 0 {
		t.Fatalf("stale tool ran %d times, want 0", got)
	}

	prov.mu.Lock()
	requests := append([]provider.Request(nil), prov.requests...)
	prov.mu.Unlock()
	if len(requests) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(requests))
	}
	var steers []string
	var paired bool
	for _, message := range requests[1].Messages {
		if text, ok := SteerText(message.Content); ok {
			steers = append(steers, text)
		}
		if message.Role == provider.RoleTool && message.ToolCallID == "call-old" && strings.Contains(message.Content, "was not run") {
			paired = true
		}
	}
	if len(steers) != 2 || steers[0] != "first correction" || steers[1] != "second correction" {
		t.Fatalf("steers in second request = %q, want FIFO pair", steers)
	}
	if !paired {
		t.Fatal("skipped stale tool call was not paired with a non-execution result")
	}
}
