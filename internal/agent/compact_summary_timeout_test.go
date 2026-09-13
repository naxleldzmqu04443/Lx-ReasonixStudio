package agent

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"reasonix/internal/event"
	"reasonix/internal/provider"
	"reasonix/internal/tool"
)

type summaryStreamProvider struct {
	calls  atomic.Int32
	stream func(context.Context, int) <-chan provider.Chunk
}

func (p *summaryStreamProvider) Name() string { return "summary-stream" }

func (p *summaryStreamProvider) Stream(ctx context.Context, _ provider.Request) (<-chan provider.Chunk, error) {
	return p.stream(ctx, int(p.calls.Add(1))), nil
}

func summaryTestAgent(p provider.Provider, sink event.Sink) *Agent {
	return New(p, tool.NewRegistry(), &Session{}, Options{ContextWindow: 100_000}, sink)
}

func TestSummaryTimeoutPhases(t *testing.T) {
	policy := summaryTimeoutPolicy{FirstByte: 20 * time.Millisecond, Idle: 15 * time.Millisecond, Total: 45 * time.Millisecond}
	tests := []struct {
		name   string
		phase  summaryTimeoutPhase
		stream func(context.Context, int) <-chan provider.Chunk
	}{
		{
			name:  "first byte",
			phase: summaryTimeoutFirstByte,
			stream: func(context.Context, int) <-chan provider.Chunk {
				return make(chan provider.Chunk)
			},
		},
		{
			name:  "idle",
			phase: summaryTimeoutIdle,
			stream: func(context.Context, int) <-chan provider.Chunk {
				ch := make(chan provider.Chunk, 1)
				ch <- provider.Chunk{Type: provider.ChunkText, Text: "partial"}
				return ch
			},
		},
		{
			name:  "total",
			phase: summaryTimeoutTotal,
			stream: func(ctx context.Context, _ int) <-chan provider.Chunk {
				ch := make(chan provider.Chunk)
				go func() {
					defer close(ch)
					ticker := time.NewTicker(5 * time.Millisecond)
					defer ticker.Stop()
					for {
						select {
						case <-ctx.Done():
							return
						case <-ticker.C:
							select {
							case ch <- provider.Chunk{Type: provider.ChunkText, Text: "x"}:
							case <-ctx.Done():
								return
							}
						}
					}
				}()
				return ch
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := &summaryStreamProvider{stream: tc.stream}
			a := summaryTestAgent(p, event.Discard)
			_, _, err := a.summarizeWithPolicy(context.Background(), nil, "", policy)
			timeout, ok := asSummaryTimeout(err)
			if !ok || timeout.Phase != tc.phase {
				t.Fatalf("timeout = %#v, %v; want %s", timeout, err, tc.phase)
			}
		})
	}
}

func TestDefaultSummaryTimeoutPolicy(t *testing.T) {
	if defaultSummaryTimeoutPolicy.FirstByte != 90*time.Second ||
		defaultSummaryTimeoutPolicy.Idle != 45*time.Second ||
		defaultSummaryTimeoutPolicy.Total != 15*time.Minute {
		t.Fatalf("default summary timeout policy = %+v", defaultSummaryTimeoutPolicy)
	}
	if got := (&summaryTimeoutError{Phase: summaryTimeoutTotal, Limit: defaultSummaryTimeoutPolicy.Total}).Error();
		got != "summary exceeded the 15m total time limit after receiving 0 characters" {
		t.Fatalf("total timeout error = %q", got)
	}
}

func TestCompactionSummaryRetriesOneTimeout(t *testing.T) {
	p := &summaryStreamProvider{stream: func(_ context.Context, call int) <-chan provider.Chunk {
		if call == 1 {
			return make(chan provider.Chunk)
		}
		ch := make(chan provider.Chunk, 2)
		ch <- provider.Chunk{Type: provider.ChunkText, Text: "recovered summary"}
		close(ch)
		return ch
	}}
	var got []event.Event
	a := summaryTestAgent(p, event.FuncSink(func(e event.Event) { got = append(got, e) }))
	policy := summaryTimeoutPolicy{FirstByte: 10 * time.Millisecond, Idle: 10 * time.Millisecond, Total: 30 * time.Millisecond}
	summary, _, _, _, err := a.runCompactionSummaryWithPolicy(context.Background(), nil, "", policy)
	if err != nil || summary != "recovered summary" {
		t.Fatalf("summary = %q, err = %v", summary, err)
	}
	if p.calls.Load() != 2 {
		t.Fatalf("provider calls = %d, want 2", p.calls.Load())
	}
	found := false
	for _, e := range got {
		if e.Kind == event.CompactionProgress && e.Compaction.Status == "retrying" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing compaction retry event")
	}
}

func TestCompactionSummaryTimeoutRetryIsBounded(t *testing.T) {
	p := &summaryStreamProvider{stream: func(context.Context, int) <-chan provider.Chunk {
		return make(chan provider.Chunk)
	}}
	a := summaryTestAgent(p, event.Discard)
	policy := summaryTimeoutPolicy{FirstByte: 10 * time.Millisecond, Idle: 10 * time.Millisecond, Total: 30 * time.Millisecond}
	_, _, _, _, err := a.runCompactionSummaryWithPolicy(context.Background(), nil, "", policy)
	if _, ok := asSummaryTimeout(err); !ok {
		t.Fatalf("error = %v, want timeout", err)
	}
	if p.calls.Load() != 2 {
		t.Fatalf("provider calls = %d, want initial attempt plus one retry", p.calls.Load())
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	p.calls.Store(0)
	_, _, _, _, err = a.runCompactionSummaryWithPolicy(cancelled, nil, "", policy)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled error = %v", err)
	}
	if p.calls.Load() != 1 {
		t.Fatalf("cancelled provider calls = %d, want no retry", p.calls.Load())
	}
}

func TestCompactionFailureStreakStopsAndResets(t *testing.T) {
	var got []event.Event
	a := &Agent{svc: agentServices{sink: event.FuncSink(func(e event.Event) { got = append(got, e) })}}
	cause := errors.New("provider unavailable")
	for i := 1; i <= compactionFailureLimit; i++ {
		err := a.finishCompactionFailure(context.Background(), CompactionTriggerPressure, cause)
		if i < compactionFailureLimit && !errors.Is(err, cause) {
			t.Fatalf("failure %d = %v, want original cause", i, err)
		}
		if i == compactionFailureLimit && !errors.Is(err, ErrCompactionFailureLimit) {
			t.Fatalf("failure %d = %v, want stop sentinel", i, err)
		}
	}
	if a.sess.compaction.failures.Consecutive != 0 {
		t.Fatalf("active streak = %d, want reset after stop", a.sess.compaction.failures.Consecutive)
	}
	if got[len(got)-1].Compaction.Status != "stopped" || got[len(got)-1].Compaction.ConsecutiveFailures != 3 {
		t.Fatalf("last event = %+v", got[len(got)-1].Compaction)
	}
	_ = a.finishCompactionFailure(context.Background(), CompactionTriggerPressure, cause)
	if a.sess.compaction.failures.Consecutive != 1 {
		t.Fatalf("new task streak = %d, want 1", a.sess.compaction.failures.Consecutive)
	}
	a.resetCompactionFailures()
	_ = a.finishCompactionFailure(context.Background(), CompactionTriggerPressure, cause)
	if a.sess.compaction.failures.Consecutive != 1 {
		t.Fatalf("post-success streak = %d, want 1", a.sess.compaction.failures.Consecutive)
	}
}
