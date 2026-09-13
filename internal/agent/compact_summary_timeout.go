package agent

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"unicode/utf8"

	"reasonix/internal/provider"
)

const (
	summaryFirstByteTimeout = 90 * time.Second
	summaryIdleTimeout      = 45 * time.Second
	summaryTotalTimeout     = 15 * time.Minute
)

type summaryTimeoutPhase string

const (
	summaryTimeoutFirstByte summaryTimeoutPhase = "first_byte"
	summaryTimeoutIdle      summaryTimeoutPhase = "idle"
	summaryTimeoutTotal     summaryTimeoutPhase = "total"
)

type summaryTimeoutError struct {
	Phase         summaryTimeoutPhase
	Limit         time.Duration
	ReceivedChars int
}

func (e *summaryTimeoutError) Error() string {
	switch e.Phase {
	case summaryTimeoutFirstByte:
		return fmt.Sprintf("summary first byte did not arrive within %s", durationLabel(e.Limit))
	case summaryTimeoutIdle:
		return fmt.Sprintf("summary stream was idle for %s after receiving %d characters", durationLabel(e.Limit), e.ReceivedChars)
	case summaryTimeoutTotal:
		return fmt.Sprintf("summary exceeded the %s total time limit after receiving %d characters", durationLabel(e.Limit), e.ReceivedChars)
	default:
		return "summary timed out"
	}
}

func durationLabel(d time.Duration) string {
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", int(d/time.Minute))
	}
	if d%time.Second == 0 {
		return fmt.Sprintf("%ds", int(d/time.Second))
	}
	return d.String()
}

func asSummaryTimeout(err error) (*summaryTimeoutError, bool) {
	var timeout *summaryTimeoutError
	ok := errors.As(err, &timeout)
	return timeout, ok
}

func isRetryableSummaryTimeout(ctx context.Context, err error) bool {
	if _, ok := asSummaryTimeout(err); ok {
		return true
	}
	if ctx.Err() != nil {
		return false
	}
	return errors.Is(err, context.DeadlineExceeded) ||
		provider.StreamInterruptReason(err) == provider.StreamInterruptIdleTimeout
}

type summaryDeadline struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	first  *time.Timer
	idle   *time.Timer
	total  *time.Timer
	mu     sync.Mutex
	chars  int
}

type summaryTimeoutPolicy struct {
	FirstByte time.Duration
	Idle      time.Duration
	Total     time.Duration
}

var defaultSummaryTimeoutPolicy = summaryTimeoutPolicy{
	FirstByte: summaryFirstByteTimeout,
	Idle:      summaryIdleTimeout,
	Total:     summaryTotalTimeout,
}

func newSummaryDeadline(parent context.Context, policy summaryTimeoutPolicy) *summaryDeadline {
	ctx, cancel := context.WithCancelCause(parent)
	d := &summaryDeadline{ctx: ctx, cancel: cancel}
	d.first = time.AfterFunc(policy.FirstByte, func() {
		d.fail(summaryTimeoutFirstByte, policy.FirstByte)
	})
	d.total = time.AfterFunc(policy.Total, func() {
		d.fail(summaryTimeoutTotal, policy.Total)
	})
	d.idle = time.AfterFunc(time.Hour, func() {
		d.fail(summaryTimeoutIdle, policy.Idle)
	})
	d.idle.Stop()
	return d
}

func (d *summaryDeadline) received(text string, idle time.Duration) {
	d.mu.Lock()
	d.chars += utf8.RuneCountInString(text)
	d.mu.Unlock()
	d.first.Stop()
	d.idle.Reset(idle)
}

func (d *summaryDeadline) fail(phase summaryTimeoutPhase, limit time.Duration) {
	d.mu.Lock()
	chars := d.chars
	d.mu.Unlock()
	d.cancel(&summaryTimeoutError{Phase: phase, Limit: limit, ReceivedChars: chars})
}

func (d *summaryDeadline) cause(parent context.Context) error {
	if err := parent.Err(); err != nil {
		return err
	}
	if cause := context.Cause(d.ctx); cause != nil {
		return cause
	}
	return d.ctx.Err()
}

func (d *summaryDeadline) stop() {
	d.first.Stop()
	d.idle.Stop()
	d.total.Stop()
	d.cancel(nil)
}

func mergeCompactionUsage(first, second *provider.Usage) *provider.Usage {
	if first == nil {
		return second
	}
	if second == nil {
		return first
	}
	merged := *first
	merged.PromptTokens += second.PromptTokens
	merged.CompletionTokens += second.CompletionTokens
	merged.TotalTokens += second.TotalTokens
	merged.CacheHitTokens += second.CacheHitTokens
	merged.CacheMissTokens += second.CacheMissTokens
	merged.CacheWriteTokens += second.CacheWriteTokens
	merged.CacheWriteBilledTokens += second.CacheWriteBilledTokens
	merged.ReasoningTokens += second.ReasoningTokens
	merged.ServerToolRequests += second.ServerToolRequests
	merged.RequestCount = max(1, first.RequestCount) + max(1, second.RequestCount)
	merged.FinishReason = second.FinishReason
	merged.Estimated = first.Estimated || second.Estimated
	merged.ContextPromptTokens = second.ContextPromptTokens
	merged.ContextCompletionTokens = second.ContextCompletionTokens
	merged.ContextReasoningTokens = second.ContextReasoningTokens
	merged.ContextCacheHitTokens = second.ContextCacheHitTokens
	merged.ContextCacheMissTokens = second.ContextCacheMissTokens
	return &merged
}
