package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"reasonix/internal/event"
)

const compactionFailureLimit = 3

var ErrCompactionFailureLimit = errors.New("context compaction failed repeatedly")

type compactionFailureHistory struct {
	Consecutive int
	Reasons     []string
}

type compactionFailureLimitError struct {
	reasons []string
	cause   error
}

func (e *compactionFailureLimitError) Error() string {
	return fmt.Sprintf("%s: %s", ErrCompactionFailureLimit, strings.Join(e.reasons, "; "))
}

func (e *compactionFailureLimitError) Unwrap() []error {
	return []error{ErrCompactionFailureLimit, e.cause}
}

func (a *Agent) finishCompactionFailure(ctx context.Context, trigger string, err error) error {
	if errors.Is(err, context.Canceled) || ctx.Err() != nil {
		a.emitCompactionState(trigger, "cancelled", err, 0)
		return err
	}
	count := 0
	status := "failed"
	var reasons []string
	if trigger == CompactionTriggerPressure {
		progress := &a.sess.compaction.failures
		progress.Consecutive++
		progress.Reasons = append(progress.Reasons, compactionFailureReason(err))
		count = progress.Consecutive
		if count >= compactionFailureLimit {
			status = "stopped"
			reasons = append([]string(nil), progress.Reasons...)
			a.resetCompactionFailures()
		}
	}
	if status == "stopped" {
		limitErr := &compactionFailureLimitError{reasons: reasons, cause: err}
		a.emitCompactionState(trigger, status, limitErr, count)
		return limitErr
	}
	a.emitCompactionState(trigger, status, err, count)
	return err
}

func (a *Agent) resetCompactionFailures() {
	a.sess.compaction.failures = compactionFailureHistory{}
}

func (a *Agent) emitCompactionState(trigger, status string, err error, failures int) {
	code, reason, received := compactionFailureDetails(err)
	if status == "cancelled" {
		code, reason, received = "cancelled", context.Canceled.Error(), 0
	}
	a.svc.sink.Emit(event.Event{Kind: event.CompactionDone, Compaction: event.Compaction{
		Trigger: trigger, Status: status, ReasonCode: code, Reason: reason,
		ReceivedChars: received, ConsecutiveFailures: failures,
	}})
}

func compactionFailureDetails(err error) (code, reason string, received int) {
	var limitErr *compactionFailureLimitError
	if errors.As(err, &limitErr) {
		return "failure_limit", limitErr.Error(), 0
	}
	if timeout, ok := asSummaryTimeout(err); ok {
		switch timeout.Phase {
		case summaryTimeoutFirstByte:
			code = "first_byte_timeout"
		case summaryTimeoutIdle:
			code = "idle_timeout"
		case summaryTimeoutTotal:
			code = "total_timeout"
		}
		return code, timeout.Error(), timeout.ReceivedChars
	}
	switch {
	case errors.Is(err, errSummaryOutputTruncated):
		code = "output_truncated"
	case errors.Is(err, errCompressStaleContext):
		code = "stale_context"
	case errors.Is(err, errCheckpointRejected):
		code = "candidate_rejected"
	case errors.Is(err, context.Canceled):
		code = "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		code = "provider_timeout"
	default:
		code = "provider_error"
	}
	if err != nil {
		reason = err.Error()
	}
	return code, reason, 0
}

func compactionFailureReason(err error) string {
	_, reason, _ := compactionFailureDetails(err)
	return reason
}
