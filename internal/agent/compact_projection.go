package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"reasonix/internal/event"
	"reasonix/internal/provider"
	"reasonix/internal/tool"
)

const (
	maxCompressAnchorBytes = 512
	maxCompressFocusBytes  = 2000
)

var errCompressStaleContext = errors.New("compress: conversation changed while compression was running; retry with the current context")

// CompressContext implements the context-bound compress tool. It resolves the
// anchor against the current model-visible view and installs a projection only;
// the canonical transcript and checkpoint lineage remain untouched.
func (a *Agent) CompressContext(ctx context.Context, req tool.CompressRequest) (tool.CompressResult, error) {
	direction := strings.TrimSpace(req.Direction)
	anchor := strings.TrimSpace(req.Anchor)
	focus := strings.TrimSpace(req.Focus)
	if direction != "before" && direction != "after" {
		return tool.CompressResult{}, fmt.Errorf("compress: direction must be before or after")
	}
	if anchor == "" {
		return tool.CompressResult{}, fmt.Errorf("compress: anchor must not be empty")
	}
	if len(anchor) > maxCompressAnchorBytes {
		return tool.CompressResult{}, fmt.Errorf("compress: anchor exceeds %d bytes", maxCompressAnchorBytes)
	}
	if len(focus) > maxCompressFocusBytes {
		return tool.CompressResult{}, fmt.Errorf("compress: focus exceeds %d bytes", maxCompressFocusBytes)
	}

	snap := a.snapshotExplicitCompression()
	matches := make([]int, 0, 2)
	for i, msg := range snap.visible {
		if !compressAnchorCandidate(msg) {
			continue
		}
		if strings.Contains(UserMessageText(msg), anchor) {
			matches = append(matches, i)
		}
	}
	if len(matches) == 0 {
		return tool.CompressResult{}, fmt.Errorf("compress: anchor did not match any current user message; retry with an exact excerpt from a visible user turn")
	}
	if len(matches) > 1 {
		return tool.CompressResult{}, fmt.Errorf("compress: anchor matched %d user messages; retry with a longer unique excerpt", len(matches))
	}

	return a.compressVisibleRange(ctx, snap, CompactionTriggerTool, direction, matches[0], anchorPreview(UserMessageText(snap.visible[matches[0]])), focus)
}

type explicitCompressionSnapshot struct {
	canonical         []provider.Message
	visible           []provider.Message
	transcriptVersion uint64
	coveredHash       string
	projectionVersion uint64
	generation        uint64
	promptCacheKey    string
}

func (a *Agent) snapshotExplicitCompression() explicitCompressionSnapshot {
	snap := a.snapshotForProjection()
	canonical, version := snap.msgs, snap.version
	cacheKey := a.currentPromptCacheKey()
	a.sess.compactionMu.Lock()
	state := a.sess.compactionState
	a.sess.compactionMu.Unlock()
	visible := canonical
	if a.projectionValidOrDiagnose("explicit_compression_snapshot", state, canonical, version, cacheKey, snap.fingerprint) {
		if projected := modelVisibleFromProjection(state.Projection, canonical); len(projected) > 0 {
			visible = projected
		}
	}
	return explicitCompressionSnapshot{
		canonical:         canonical,
		visible:           compressionVisibleMessages(visible),
		transcriptVersion: version,
		coveredHash:       coveredPrefixHash(canonical, len(canonical)),
		projectionVersion: state.Projection.ProjectionVersion,
		generation:        state.Generation,
		promptCacheKey:    cacheKey,
	}
}

func compressionVisibleMessages(msgs []provider.Message) []provider.Message {
	out := make([]provider.Message, 0, len(msgs)+1)
	for _, msg := range msgs {
		if !msg.LocalOnly {
			summary, user, split := splitLegacyCoalescedSummary(msg)
			if split {
				out = append(out, summary, user)
			} else {
				out = append(out, msg)
			}
		}
	}
	return out
}

// Older schema-v1 sidecars may have persisted a strict-role merge of the
// summary and its following user turn. Split that legacy shape for range
// planning; new sidecars keep the logical messages separate and coalesce only
// on the provider request copy.
func splitLegacyCoalescedSummary(msg provider.Message) (provider.Message, provider.Message, bool) {
	if !isCompactionSummary(msg) {
		return provider.Message{}, provider.Message{}, false
	}
	separator := summaryTagClose + "\n\n"
	i := strings.Index(msg.Content, separator)
	if i < 0 || i+len(separator) >= len(msg.Content) {
		return provider.Message{}, provider.Message{}, false
	}
	summary := msg
	summary.Content = msg.Content[:i+len(summaryTagClose)]
	summary.RawContent = ""
	summary.Images = nil
	summary.ToolCalls = nil
	summary.ResponsesItems = nil
	summary.CreatedAt = 0
	user := msg
	user.Content = msg.Content[i+len(separator):]
	user.RawContent = ""
	return summary, user, true
}

func compressAnchorCandidate(msg provider.Message) bool {
	if msg.Role != provider.RoleUser || msg.LocalOnly || isCompactionSummary(msg) {
		return false
	}
	return IsUserAuthoredTurn(UserMessageText(msg))
}

func anchorPreview(text string) string {
	return truncatePreview(previewProse(text))
}

type visibleCompressionPlan struct {
	result    tool.CompressResult
	foldMask  []bool
	fold      []provider.Message
	firstFold int
}

type preparedVisibleCompression struct {
	fold         []provider.Message
	instructions string
}

func (a *Agent) compressVisibleRange(
	ctx context.Context,
	snap explicitCompressionSnapshot,
	trigger string,
	direction string,
	anchorIndex int,
	preview string,
	instructions string,
) (tool.CompressResult, error) {
	a.sess.compactionRunMu.Lock()
	defer a.sess.compactionRunMu.Unlock()
	if !a.explicitCompressionSnapshotCurrent(snap) {
		return tool.CompressResult{}, errCompressStaleContext
	}
	plan, ok := a.planVisibleCompression(snap, direction, anchorIndex, preview)
	if !ok {
		return plan.result, nil
	}
	result := plan.result

	// The size is already known here, and the fold's own model call can take
	// most of a minute. Announcing only the trigger leaves a card that says
	// "compacting" and nothing else for that whole time, which reads as a hang.
	a.svc.sink.Emit(event.Event{Kind: event.CompactionStarted, Compaction: event.Compaction{
		Trigger: trigger, Messages: len(plan.fold), SourceTokens: plan.result.SourceTokens,
	}})
	prepared, reason, err := a.prepareVisibleCompression(ctx, trigger, plan.fold, instructions)
	if err != nil {
		return tool.CompressResult{}, a.finishCompactionFailure(ctx, trigger, err)
	}
	if reason != "" {
		a.emitCompactionState(trigger, "failed", rejectCheckpoint("%s", reason), 0)
		result.Reason = reason
		return result, nil
	}

	res, err := a.foldToSummary(ctx, prepared.fold, prepared.instructions)
	summary := res.Text
	tele := compactionTelemetryFromSummary(trigger, a.CacheState(), result.SourceTokens, res)
	if err != nil {
		tele.Error = err.Error()
		a.emitCompactionTelemetry(tele)
		return tool.CompressResult{}, a.finishCompactionFailure(ctx, trigger, err)
	}
	summary, err = a.interceptCompactionComplete(ctx, summary)
	if err != nil {
		tele.Error = err.Error()
		a.emitCompactionTelemetry(tele)
		return tool.CompressResult{}, a.finishCompactionFailure(ctx, trigger, err)
	}

	projection := buildVisibleCompressionProjection(snap.visible, plan, summary)
	projectionTokens := a.estimatedVisibleRequestTokens(projection)
	tele.ProjectionTokens = projectionTokens
	result.Messages = len(plan.fold)
	result.ProjectionTokens = projectionTokens
	result.Mode = res.Mode
	if projectionTokens >= result.SourceTokens {
		result.Reason = "compressed context would not be smaller"
		a.emitCompactionTelemetry(tele)
		a.emitCompactionState(trigger, "failed", rejectCheckpoint("%s", result.Reason), 0)
		return result, nil
	}

	inputHash := providerVisibleFingerprint(provider.ModelMessages(snap.visible))
	outputHash := providerVisibleFingerprint(projection)
	_, err = a.commitSummaryProjection(summaryProjectionCommit{
		canonical: snap.canonical, fold: prepared.fold, projected: projection, result: res,
		transcriptVersion: snap.transcriptVersion, projectionVersion: snap.projectionVersion, generation: snap.generation,
		activeTurn: a.activeTurnCreatedAt.Load(), trigger: trigger, summary: summary,
		inputHash: inputHash, outputHash: outputHash, sourceTokens: result.SourceTokens, projectionTokens: projectionTokens,
	})
	if err != nil {
		if errors.Is(err, errCompressStaleContext) {
			tele.Error = err.Error()
			a.emitCompactionTelemetry(tele)
		}
		return tool.CompressResult{}, a.finishCompactionFailure(ctx, trigger, err)
	}
	a.emitCompactionTelemetry(tele)
	a.svc.sink.Emit(event.Event{Kind: event.CompactionDone, Compaction: event.Compaction{
		Trigger: trigger, Messages: len(plan.fold), Summary: summary, Status: "succeeded",
	}})
	result.Status = "ok"
	result.Reason = ""
	return result, nil
}

func (a *Agent) explicitCompressionSnapshotCurrent(snap explicitCompressionSnapshot) bool {
	current, version := a.sess.conversation.snapshotMessagesVersion()
	a.sess.compactionMu.Lock()
	projectionVersion := a.sess.compactionState.Projection.ProjectionVersion
	generation := a.sess.compactionState.Generation
	a.sess.compactionMu.Unlock()
	return version == snap.transcriptVersion && len(current) == len(snap.canonical) &&
		coveredPrefixHash(current, len(current)) == snap.coveredHash &&
		projectionVersion == snap.projectionVersion && generation == snap.generation &&
		a.currentPromptCacheKey() == snap.promptCacheKey
}

func (a *Agent) planVisibleCompression(snap explicitCompressionSnapshot, direction string, anchorIndex int, preview string) (visibleCompressionPlan, bool) {
	sourceTokens := a.estimatedVisibleRequestTokens(snap.visible)
	plan := visibleCompressionPlan{result: tool.CompressResult{
		Status:           "noop",
		Direction:        direction,
		Anchor:           preview,
		SourceTokens:     sourceTokens,
		ProjectionTokens: sourceTokens,
	}}
	if anchorIndex < 0 || anchorIndex >= len(snap.visible) {
		plan.result.Reason = "anchor is no longer present in the model context"
		return plan, false
	}
	head := 0
	if len(snap.visible) > 0 && snap.visible[0].Role == provider.RoleSystem {
		head = 1
	}
	completedEnd := len(snap.visible)
	if active := a.activeTurnStart(snap.visible); active >= 0 {
		completedEnd = active
	}
	start, end := head, anchorIndex
	if direction == "after" {
		start, end = anchorIndex, completedEnd
	}
	if start < head {
		start = head
	}
	if end > completedEnd {
		end = completedEnd
	}
	if start >= end {
		plan.result.Reason = "selected range is empty"
		return plan, false
	}

	plan.foldMask = make([]bool, len(snap.visible))
	plan.firstFold = len(snap.visible)
	for i, msg := range snap.visible {
		selected := i >= start && i < end
		mergeSummary := i < completedEnd && isCompactionSummary(msg)
		if msg.Role == provider.RoleSystem || i < head || (!selected && !mergeSummary) {
			continue
		}
		plan.foldMask[i] = true
		plan.fold = append(plan.fold, msg)
		if i < plan.firstFold {
			plan.firstFold = i
		}
	}
	if len(plan.fold) == 0 {
		plan.result.Reason = "selected range has no model-visible messages"
		return plan, false
	}
	return plan, true
}

func (a *Agent) prepareVisibleCompression(ctx context.Context, trigger string, fold []provider.Message, instructions string) (preparedVisibleCompression, string, error) {
	if a.svc.hooks != nil {
		if hookInstructions := a.svc.hooks.PreCompact(ctx, trigger); hookInstructions != "" {
			if instructions != "" {
				instructions += "\n"
			}
			instructions += hookInstructions
		}
	}
	preparedFold, preparedInstructions, err := a.interceptCompactionPrepare(ctx, fold, instructions)
	if err != nil {
		return preparedVisibleCompression{}, "", err
	}
	preparedFold = provider.ModelMessages(preparedFold)
	if len(preparedFold) == 0 {
		return preparedVisibleCompression{}, "compaction hook removed the selected range", nil
	}
	return preparedVisibleCompression{fold: preparedFold, instructions: preparedInstructions}, "", nil
}

func buildVisibleCompressionProjection(visible []provider.Message, plan visibleCompressionPlan, summary string) []provider.Message {
	projection := make([]provider.Message, 0, len(visible)-len(plan.fold)+1)
	for i, msg := range visible {
		if i == plan.firstFold {
			projection = append(projection, formatSummaryMessage(summary))
		}
		if !plan.foldMask[i] {
			projection = append(projection, msg)
		}
	}
	return provider.ModelMessages(projection)
}

func compactionTelemetryFromSummary(trigger, cacheState string, sourceTokens int, res foldSummary) CompactionTelemetry {
	tele := CompactionTelemetry{
		Trigger: trigger, CacheState: cacheState, Mode: res.Mode,
		SourceTokens:      sourceTokens,
		ProviderRequestID: res.RequestID,
		FoldTokens:        res.FoldTokens,
		Spans:             max(1, res.Spans), // one summary request, plus a coverage repair when one ran
		CoverageRequired:  res.Coverage.Required(),
		CoverageMissing:   res.Coverage.Missing(),
		CoverageRepaired:  res.CoverageRepaired,
	}
	usage := res.Usage
	if usage == nil {
		return tele
	}
	tele.InputTokens = usage.PromptTokens
	tele.OutputTokens = usage.CompletionTokens
	tele.CacheHitTokens = usage.CacheHitTokens
	tele.CacheMissTokens = usage.CacheMissTokens
	tele.CacheWriteTokens = usage.CacheWriteTokens
	tele.RequestCount = usage.RequestCount
	if tele.RequestCount <= 0 {
		tele.RequestCount = 1
	}
	return tele
}

// compact writes a context projection; trigger stays "auto"/"manual" for UI cards.
func (a *Agent) compact(ctx context.Context, trigger, instructions string, force bool) error {
	_, err := a.compactToProjection(ctx, trigger, instructions, force, false)
	return err
}

// compactToProjection installs one content-driven summary checkpoint:
// stable prefix + one structured digest + recent verbatim tail.
// The canonical transcript is never rewritten. CompactionNoop means nothing
// was foldable; callers at physical overflow must treat that as hard failure.
// mustFree marks the fold the caller cannot proceed without.
func (a *Agent) compactToProjection(ctx context.Context, trigger, instructions string, force, mustFree bool) (CompactionOutcome, error) {
	a.sess.compactionRunMu.Lock()
	defer a.sess.compactionRunMu.Unlock()
	activeTurn := a.activeTurnCreatedAt.Load()
	canonical, transcriptVersion := a.sess.conversation.snapshotMessagesVersion()
	a.sess.compactionMu.Lock()
	stateSnapshot := a.sess.compactionState
	startProjectionVersion := a.sess.compactionState.Projection.ProjectionVersion
	startGeneration := a.sess.compactionState.Generation
	a.sess.compactionMu.Unlock()
	msgs, fromProjection := a.visibleInputForFold(stateSnapshot, canonical, transcriptVersion)
	viewInputHash := providerVisibleFingerprint(provider.ModelMessages(msgs))
	if trigger != CompactionTriggerManual && stateSnapshot.LastReceipt != nil && stateSnapshot.LastReceipt.Status == "applied" && stateSnapshot.LastReceipt.Action == "summary" && stateSnapshot.LastReceipt.OutputHash == viewInputHash {
		return CompactionNoop, nil
	}
	head, start, ok := a.planFoldRegion(msgs, force)
	if !ok {
		return CompactionNoop, nil
	}
	// The annotation rides the projection, not the canonical transcript: the
	// original stays whole for resume and rewind.
	kept, fold, retention, policyKeep := a.partitionFoldForProjection(a.annotateFailureDiagnostics(ctx, msgs[head:start]))
	if len(fold) == 0 {
		return CompactionNoop, nil
	}
	fold, priorIndex := stripFoldIndexFromDigests(fold)
	foldIndex := buildFoldIndex(msgs[head:start], policyKeep, a.toolIsReadOnly,
		a.canonicalOriginFor(stateSnapshot, canonical, msgs, head))
	fixedPrefixTokens := a.estimatedPromptTokens(a.providerProjectionMessages(msgs[:head]))
	if a.effectiveContextWindow() > 0 && fixedPrefixTokens >= a.compactTrigger() {
		err := rejectCheckpoint("fixed prefix (%d tokens) already exceeds trigger (%d)", fixedPrefixTokens, a.compactTrigger())
		return CompactionNoop, a.finishCompactionFailure(ctx, trigger, err)
	}

	sourceTokens := a.estimatedVisibleRequestTokens(msgs)
	a.svc.sink.Emit(event.Event{Kind: event.CompactionStarted, Compaction: event.Compaction{
		Trigger: trigger, Messages: len(fold), SourceTokens: sourceTokens,
	}})
	if a.svc.hooks != nil {
		if hookInstr := a.svc.hooks.PreCompact(ctx, trigger); hookInstr != "" {
			if instructions != "" {
				instructions += "\n"
			}
			instructions += hookInstr
		}
	}
	var err error
	fold, instructions, err = a.interceptCompactionPrepare(ctx, fold, instructions)
	if err != nil {
		return CompactionNoop, a.finishCompactionFailure(ctx, trigger, err)
	}
	if len(fold) == 0 {
		a.emitCompactionState(trigger, "failed", rejectCheckpoint("compaction preparation left no foldable messages"), 0)
		return CompactionNoop, nil
	}

	res, tele, err := a.foldOrDegrade(ctx, trigger, mustFree, fold, instructions, sourceTokens)
	if err != nil {
		a.emitCompactionTelemetry(tele)
		return CompactionNoop, a.finishCompactionFailure(ctx, trigger, err)
	}
	res.Text = a.attachFoldIndex(res.Text, priorIndex, foldIndex)
	summary, err := a.interceptCompactionComplete(ctx, res.Text)
	if err != nil {
		tele.Error = err.Error()
		a.emitCompactionTelemetry(tele)
		return CompactionNoop, a.finishCompactionFailure(ctx, trigger, err)
	}

	projMsgs, boundary := a.foldedProjection(stateSnapshot, fromProjection, msgs, kept, head, start, summary)
	candidate := modelVisibleFromProjection(ContextProjection{Messages: projMsgs, CoveredCount: boundary.Covered}, canonical)
	projTokens := a.estimatedVisibleRequestTokens(candidate)
	fixedPrefixTokens = a.estimatedPromptTokens(msgs[:head])
	tele.ProjectionTokens = projTokens
	tele.UserTurnsKept, tele.UserTurnsDropped = retention.Kept, retention.Dropped
	a.emitCompactionTelemetry(tele)
	if err := a.acceptCheckpointCandidate(trigger, force, sourceTokens, projTokens, fixedPrefixTokens); err != nil {
		return CompactionNoop, a.finishCompactionFailure(ctx, trigger, err)
	}
	viewOutputHash := providerVisibleFingerprint(provider.ModelMessages(candidate))
	_, err = a.commitSummaryProjection(summaryProjectionCommit{
		canonical: canonical, covered: boundary.Covered, fold: fold, projected: projMsgs, result: res,
		transcriptVersion: transcriptVersion, projectionVersion: startProjectionVersion,
		generation: startGeneration, activeTurn: activeTurn, trigger: trigger,
		summary: summary, inputHash: viewInputHash, outputHash: viewOutputHash,
		sourceTokens: sourceTokens, projectionTokens: projTokens,
	})
	if err != nil {
		return CompactionNoop, a.finishCompactionFailure(ctx, trigger, err)
	}
	a.resetCompactionFailures()
	a.svc.sink.Emit(event.Event{Kind: event.CompactionDone, Compaction: event.Compaction{
		Trigger: trigger, Messages: len(fold), Summary: summary, Status: "succeeded",
		SourceTokens: sourceTokens, ProjectionTokens: projTokens,
		CoverageRequired: tele.CoverageRequired, CoverageMissing: tele.CoverageMissing,
		CoverageRepaired: tele.CoverageRepaired,
	}})
	// Only once the checkpoint is committed: a rejected candidate folded nothing.
	a.sess.compaction.lastUserTurns = retention
	a.noticeDroppedUserTurns(retention)
	return CompactionInstalled, nil
}

// visibleInputForFold prefers the prior projection + new history over full canonical.
func (a *Agent) visibleInputForFold(state CompactionState, canonical []provider.Message, transcriptVersion uint64) ([]provider.Message, bool) {
	if a.projectionValidOrDiagnose("fold_input", state, canonical, transcriptVersion, a.currentPromptCacheKey(), a.prefixHasher(a.sess.conversation.RewriteVersion())) {
		if projected := modelVisibleFromProjection(state.Projection, canonical); len(projected) > 0 {
			return projected, true
		}
	}
	return canonical, false
}

func checkpointProjectionMessages(msgs []provider.Message, head int, kept, bodySuffix []provider.Message, summary string) []provider.Message {
	projMsgs := make([]provider.Message, 0, head+1+len(kept)+len(bodySuffix))
	projMsgs = append(projMsgs, withoutHistoricalImagePayloads(msgs[:head])...)
	projMsgs = append(projMsgs, formatSummaryMessage(summary))
	projMsgs = append(projMsgs, withoutHistoricalImagePayloads(kept)...)
	projMsgs = append(projMsgs, bodySuffix...)
	return provider.ProjectionMessages(projMsgs)
}

func (a *Agent) foldedProjection(state CompactionState, projected bool, msgs, kept []provider.Message, head, start int, summary string) ([]provider.Message, foldBoundary) {
	body := state.Projection.Messages
	boundary := mapFoldBoundary(start, len(body), state.Projection.CoveredCount, projected)
	var suffix []provider.Message
	if projected && boundary.BodySuffixFrom < len(body) {
		suffix = body[boundary.BodySuffixFrom:]
	}
	return checkpointProjectionMessages(msgs, head, kept, suffix, summary), boundary
}

// acceptCheckpointCandidate refuses only a non-reducing or still-over-trigger
// result. The 40% construction target is not an economic rejection gate:
// protected complete units may make a valid checkpoint exceed it.
func (a *Agent) acceptCheckpointCandidate(trigger string, _ bool, sourceTokens, candidateTokens, _ int) error {
	if candidateTokens >= sourceTokens {
		return rejectCheckpoint("candidate would not reduce tokens (%d >= %d)", candidateTokens, sourceTokens)
	}
	triggerTokens := a.compactTrigger()
	hard := a.hardInputCeiling()
	manualBelowTrigger := trigger == CompactionTriggerManual && sourceTokens < triggerTokens
	if manualBelowTrigger {
		return nil
	}
	if triggerTokens > 0 && candidateTokens >= triggerTokens {
		return rejectCheckpoint("candidate %d still at or above trigger %d", candidateTokens, triggerTokens)
	}
	if hard > 0 && candidateTokens >= hard {
		return rejectCheckpoint("candidate %d still at or above physical ceiling %d", candidateTokens, hard)
	}
	return nil
}

// planFoldRegion returns [head:start] to fold; force shrinks the recent tail.
func (a *Agent) planFoldRegion(msgs []provider.Message, force bool) (head, start int, ok bool) {
	head, start, ok = a.planCompaction(msgs, minCompactMessages, force)
	if !ok {
		head, start, ok = a.planCompaction(msgs, 1, force)
	}
	if !ok {
		return head, start, false
	}
	if active := a.activeTurnStart(msgs); active >= head && active < start {
		closed := closedPrefixEnd(msgs[active+1:])
		if limit := active + 1 + closed; limit < start {
			start = limit
		}
		if start <= head || (closed == 0 && active == head) {
			return head, start, false
		}
	}
	return head, start, start > head
}

func (a *Agent) partitionFoldForProjection(region []provider.Message) (kept, fold []provider.Message, retention userTurnRetention, policyKeep []bool) {
	policyKeep, retention = a.keepIndexes(region)
	for i, m := range region {
		switch {
		case m.LocalOnly: // display-only output never reaches a provider
		case isCompactionSummary(m):
			// Always merge prior digests into the single next summary.
			fold = append(fold, m)
		case policyKeep[i]:
			kept = append(kept, a.keptForProjection(m))
		default:
			fold = append(fold, m)
		}
	}
	return supersedeStandingState(kept), fold, retention, policyKeep
}

// runCompactionSummary uses the single local summarizer path for every provider.
func (a *Agent) runCompactionSummary(ctx context.Context, fold []provider.Message, instructions string) (summary, mode string, usage *provider.Usage, providerReqID string, err error) {
	return a.runCompactionSummaryWithPolicy(ctx, fold, instructions, defaultSummaryTimeoutPolicy)
}

func (a *Agent) runCompactionSummaryWithPolicy(ctx context.Context, fold []provider.Message, instructions string, policy summaryTimeoutPolicy) (summary, mode string, usage *provider.Usage, providerReqID string, err error) {
	summary, usage, err = a.summarizeWithPolicy(ctx, fold, instructions, policy)
	if !isRetryableSummaryTimeout(ctx, err) {
		if err != nil {
			return "", CompactionModeSummarized, usage, "", err
		}
		return summary, CompactionModeSummarized, usage, "", nil
	}
	code, reason, received := compactionFailureDetails(err)
	a.svc.sink.Emit(event.Event{Kind: event.CompactionProgress, Compaction: event.Compaction{
		Status: "retrying", ReasonCode: code, Reason: reason, ReceivedChars: received,
	}})
	retrySummary, retryUsage, retryErr := a.summarizeWithPolicy(ctx, fold, instructions, policy)
	usage = mergeCompactionUsage(usage, retryUsage)
	if retryErr != nil {
		return "", CompactionModeSummarized, usage, "", retryErr
	}
	return retrySummary, CompactionModeSummarized, usage, "", nil
}
