package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"reasonix/internal/event"
	"reasonix/internal/provider"
)

// compactionProgress is how compaction is faring in this session.
type compactionProgress struct {
	// lastUserTurns is what the most recent fold could and could not hold of
	// the user's own words. The notice fires once, at the moment of the fold;
	// this is what /context can still answer with afterwards.
	lastUserTurns userTurnRetention
	failures      compactionFailureHistory
}

// ContextManager is the sole owner of provider-visible context maintenance.
// Canonical session messages are immutable inputs; Prepare evolves only the
// durable projection and returns the exact visible view for one sampling round.
type ContextManager struct {
	agent *Agent
}

// ContextPreparePolicy describes one maintenance transaction.
type ContextPreparePolicy struct {
	Trigger      string
	Instructions string
	Force        bool
	// ObservedInputTokens pins the input size instead of estimating it. Tests use
	// it to trigger a fold at an exact size; production reads the calibrated
	// shape, which is anchored on real provider counts.
	ObservedInputTokens int
}

// PreparedContext is the frozen result of a successful Prepare transaction.
type PreparedContext struct {
	Messages          []provider.Message
	InputTokens       int
	ProjectionVersion uint64
}

func (a *Agent) contextManager() ContextManager { return ContextManager{agent: a} }

// PrepareContext is the public automatic-maintenance entry used by smoke tools
// and controllers that need a one-shot Prepare without sampling.
func (a *Agent) PrepareContext(ctx context.Context) error {
	_, err := a.contextManager().Prepare(ctx, ContextPreparePolicy{Trigger: CompactionTriggerPressure})
	return err
}

// Prepare runs before every model sampling request. Completed tool transactions
// may therefore be folded repeatedly during one long task without interrupting
// the tool loop or asking the model to finish early.
func (m ContextManager) Prepare(ctx context.Context, policy ContextPreparePolicy) (PreparedContext, error) {
	if policy.Trigger == "" {
		policy.Trigger = CompactionTriggerPressure
	}
	return m.prepareOnce(ctx, policy)
}

func (m ContextManager) prepareOnce(ctx context.Context, policy ContextPreparePolicy) (PreparedContext, error) {
	a := m.agent
	if a == nil || a.sess.conversation == nil {
		return PreparedContext{}, nil
	}
	if err := m.projectionStructureError(); err != nil {
		a.svc.sink.Emit(event.Event{
			Kind: event.Notice, Level: event.LevelWarn,
			Text: "投影结构异常，已停止当前轮次。", Detail: err.Error(),
		})
		return PreparedContext{}, err
	}
	visible := a.modelVisibleMessages()
	// Threshold uses the stable pre-interceptor request shape (messages + tools
	// + role projection). Extension interceptors run only on the real sampling
	// request so side-effecting plugins are not double-invoked; if they expand
	// the prompt past the hard ceiling, overflow recovery still fires.
	est := a.estimatedVisibleRequestTokens(visible)
	prepared := PreparedContext{
		Messages:          append([]provider.Message(nil), visible...),
		InputTokens:       est,
		ProjectionVersion: a.currentProjectionVersion(),
	}
	if a.effectiveContextWindow() <= 0 || len(visible) == 0 {
		return prepared, nil
	}
	fold := a.compactTrigger()
	hard := a.hardInputCeiling()
	if policy.ObservedInputTokens > 0 {
		est = policy.ObservedInputTokens
		prepared.InputTokens = est
	}
	if est >= fold && policy.Trigger != CompactionTriggerManual {
		pruned, err := a.pruneToolResultsAtPressure(visible, est, policy.Trigger)
		if err != nil {
			return PreparedContext{}, err
		}
		if pruned {
			prepared = m.currentPrepared()
			visible, est = prepared.Messages, prepared.InputTokens
		}
	}
	inputHash := a.contextMaintenanceInputHash(visible)
	if blocked, reason := a.contextMaintenanceBlocked(inputHash); blocked && policy.Trigger != CompactionTriggerManual {
		if est < fold && policy.Trigger != CompactionTriggerOverflow {
			return prepared, nil
		}
		return m.stopForCompactionFailure(reason, fmt.Errorf("%w: %s", ErrCompactionRequired, reason))
	}
	// One user trigger. Overflow is a one-shot physical recovery path only.
	forceFold := policy.Force || policy.Trigger == CompactionTriggerManual || policy.Trigger == CompactionTriggerOverflow || est >= hard
	if est < fold && !forceFold {
		return prepared, nil
	}

	return m.foldContext(ctx, prepared, policy, inputHash, est, fold, hard, forceFold)
}

func (m ContextManager) projectionStructureError() error {
	a := m.agent
	canonical, _ := a.sess.conversation.snapshotMessagesVersion()
	a.sess.compactionMu.Lock()
	st := a.sess.compactionState
	key := a.currentPromptCacheKeyLocked()
	a.sess.compactionMu.Unlock()
	if len(st.Projection.Messages) == 0 {
		if st.Projection.CoveredCount != 0 || st.Projection.ProjectionVersion != 0 {
			return fmt.Errorf("context projection body is missing (version=%d covered=%d)", st.Projection.ProjectionVersion, st.Projection.CoveredCount)
		}
		return nil
	}
	if !projectionStructurallyUsable(st, len(canonical)) {
		return fmt.Errorf("context projection boundary is invalid (covered=%d canonical=%d)", st.Projection.CoveredCount, len(canonical))
	}
	if !projectionLineageOK(st, key) {
		return fmt.Errorf("context projection lineage does not match the active session/model")
	}
	return nil
}

func (m ContextManager) foldContext(ctx context.Context, prepared PreparedContext, policy ContextPreparePolicy, inputHash string, est, fold, hard int, forceFold bool) (PreparedContext, error) {
	a := m.agent
	// Where this function would answer ErrCompactionRequired, the fold is the
	// only way out and a failed summary must degrade rather than strand the turn.
	mustFree := policy.Trigger != CompactionTriggerManual && (policy.Trigger == CompactionTriggerOverflow || est >= hard)
	outcome, err := a.compactToProjection(ctx, policy.Trigger, policy.Instructions, forceFold, mustFree)
	if err != nil {
		// Cancellation is the caller's decision, not a summary that failed:
		// recording it as one would blame the summarizer for this generation,
		// and degrading around it would fold a view nobody is waiting for.
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			return PreparedContext{}, err
		}
		if errors.Is(err, ErrCompactionFailureLimit) {
			reason := err.Error()
			a.recordContextMaintenanceOutcome(inputHash, policy.Trigger, "summary", "failed", reason)
			return PreparedContext{}, err
		}
		if errors.Is(err, errCompressStaleContext) && policy.Trigger != CompactionTriggerManual {
			// Transcript changed during the summary call: discard the candidate,
			// block this generation, and stop instead of sending the full view.
			reason := "context changed during summary; automatic retry blocked for this generation"
			a.recordContextMaintenanceBlocked(inputHash, policy.Trigger, "summary", reason)
			return m.stopForCompactionFailure(reason, err)
		}
		status := "failed"
		if errors.Is(err, errSummaryOutputTruncated) || errors.Is(err, errCheckpointRejected) {
			status = "blocked"
		}
		reason := fmt.Sprintf("context summary failed: %v", err)
		a.recordContextMaintenanceOutcome(inputHash, policy.Trigger, "summary", status, reason)
		if policy.Trigger == CompactionTriggerManual {
			return PreparedContext{}, err
		}
		return m.stopForCompactionFailure(reason, err)
	}
	if outcome == CompactionNoop {
		canonical, _ := a.sess.conversation.snapshotMessagesVersion()
		if policy.Trigger == CompactionTriggerPressure && a.activeTurnStart(canonical) >= 0 {
			return prepared, nil
		}
		reason := "context is above the maintenance threshold but no foldable region remains"
		if policy.Trigger == CompactionTriggerManual {
			reason = "no foldable region remains"
		}
		a.recordContextMaintenanceBlocked(inputHash, policy.Trigger, "summary", reason)
		// Manual carries Force, so without this a hand-typed compact answered
		// with the overflow error — a sentence about a provider limit nowhere
		// near being hit. Nothing to fold is a verdict, not a failure.
		if policy.Trigger == CompactionTriggerManual && est < hard {
			return PreparedContext{}, rejectCheckpoint("%s", reason)
		}
		if policy.Trigger == CompactionTriggerOverflow || policy.Force || est >= hard {
			return PreparedContext{}, fmt.Errorf("%w: %s", ErrCompactionRequired, reason)
		}
		return prepared, nil
	}

	result := m.currentPrepared()
	if policy.Trigger == CompactionTriggerManual {
		return result, nil
	}
	if result.InputTokens >= fold {
		reason := fmt.Sprintf("summary result remains above fold trigger (%d >= %d)", result.InputTokens, fold)
		a.recordContextMaintenanceBlocked(a.contextMaintenanceInputHash(result.Messages), policy.Trigger, "summary", reason)
		if policy.Trigger == CompactionTriggerOverflow || result.InputTokens >= hard {
			return PreparedContext{}, fmt.Errorf("%w: %s", ErrCompactionRequired, reason)
		}
		slog.Info("agent: checkpoint remains above compaction trigger", "reason", reason)
	}
	a.resetCompactionFailures()
	return result, nil
}

func (m ContextManager) stopForCompactionFailure(reason string, cause error) (PreparedContext, error) {
	if cause == nil {
		cause = errors.New(reason)
	}
	m.agent.svc.sink.Emit(event.Event{
		Kind: event.Notice, Level: event.LevelWarn,
		Text: "压缩失败，已停止当前轮次。", Detail: reason,
	})
	return PreparedContext{}, cause
}

func (m ContextManager) currentPrepared() PreparedContext {
	if m.agent == nil {
		return PreparedContext{}
	}
	visible := m.agent.modelVisibleMessages()
	return PreparedContext{
		Messages:          append([]provider.Message(nil), visible...),
		InputTokens:       m.agent.estimatedVisibleRequestTokens(visible),
		ProjectionVersion: m.agent.currentProjectionVersion(),
	}
}

// estimatedVisibleRequestTokens sizes the pre-interceptor sampling shape:
// ModelMessages + role projection + tool schemas. Extension interceptors are
// intentionally omitted here (see prepareOnce) to avoid double side effects.
func (a *Agent) estimatedVisibleRequestTokens(visible []provider.Message) int {
	if a == nil {
		return 0
	}
	msgs := a.providerProjectionMessages(provider.ModelMessages(append([]provider.Message(nil), visible...)))
	for i := range msgs {
		msgs[i].CreatedAt = 0
	}
	var tools []provider.ToolSchema
	if a.svc.tools != nil {
		tools = a.svc.tools.Schemas()
	}
	return a.estimatedRequestTokens(provider.Request{
		Messages:    msgs,
		Tools:       tools,
		MaxTokens:   a.maxOutputTokens,
		Temperature: provider.OptionalTemperature(a.temperature),
	})
}
