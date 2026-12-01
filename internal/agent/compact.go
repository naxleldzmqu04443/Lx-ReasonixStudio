package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"reasonix/internal/ablation"
	"reasonix/internal/event"
	"reasonix/internal/provider"
	"reasonix/internal/tool"
)

// Compaction starts at the user's compact_ratio boundary. Every construction
// budget below is a fraction of that boundary, so changing the threshold scales
// when a fold runs and how much context it keeps by the same amount.
const (
	defaultCompactRatio          = 0.28      // sole automatic maintenance trigger (new configs)
	checkpointCeilingRatio       = 0.40      // post-fold target as a fraction of the trigger
	recentTailBudgetRatio        = 0.10      // recent verbatim tail as a fraction of the trigger
	summaryOutputMaxTokens       = 16 * 1024 // max digest output; further clipped by remaining candidate space
	minRecentKeep                = 2         // never keep fewer recent messages than this
	minCompactMessages           = 2         // skip compaction below this many compactable messages
	fallbackTokPerChar           = 0.25      // ~4 chars/token, used before any usage is available to calibrate
	defaultPinnedFirstUserTokens = 1500      // default ceiling on pinning the first user turn verbatim
	pinnedFirstUserTriggerFrac   = 0.05      // and never pin beyond the older-user share of the trigger
	keptUserTurnsTriggerFrac     = 0.05      // older user text retained verbatim as a fraction of the trigger
	keptUserTurnsFloorTokens     = 1024      // ...with a floor so a small window still holds something
	protocolReserveTokens        = 256       // provider framing and control fields not represented by message estimates
)

var (
	errSummaryOutputTruncated = errors.New("summarizer output truncated")
	errCheckpointRejected     = errors.New("checkpoint candidate rejected")
)

// summaryTag wraps the compaction summary so the model can distinguish it from
// live user input and later strip or skip it when reasoning about the current turn.
const (
	summaryTagOpen  = "<compaction-summary>"
	summaryTagClose = "</compaction-summary>"
)

// summarySystemPrompt asks for a structured resume briefing (facts, goal,
// decisions, files, commands, errors, next step) under fixed headings.
const summarySystemPrompt = `You are compacting the earlier part of a coding agent's conversation to save context.
The agent keeps your summary alongside the user's own turns (kept verbatim) and the recent tail; your job is to fold the assistant/tool work into a briefing it can resume from.
Write under these exact headings, omitting a heading only if it has no content:

## Standing facts & constraints
Everything the user stated that still governs the work — names, paths, IDs, versions, tokens, preferences, and hard "never do X" rules — in their own words. Be exhaustive; this is the durable contract, so prefer over- to under-including.

## Goal
The user's request and intent.

## Decisions & rationale
Key choices made so far and why — so they are not re-litigated or reversed.

## Files & code
Files read or modified, with the specific facts that matter: signatures, line locations, data shapes, and exact edits applied. Be concrete; this is what lets the agent act without re-reading everything. Name every file actually written or modified with its full verbatim path — including payload files used to stage edits (such as workspace edit-*.json), not only the source files they changed.

## Commands & outcomes
Commands run (builds, tests, git) and their relevant results — what passed, what failed, and the error text that matters.

## Errors & fixes
Problems hit and how they were resolved (or not), so the same dead ends are not repeated.

## Pending & next step
What is still in progress or unstarted, and the single most concrete next action to take.

Rules: be terse — bullet points and fragments, not prose. Preserve identifiers, paths, and numbers exactly. When an image-omission marker appears, preserve every visual or OCR finding already stated in adjacent messages, but never invent unseen image content. Do NOT invent anything not present in the messages; if something is unknown, leave it out rather than guessing.`

// compactTrigger is the sole automatic context-maintenance boundary. Output
// budgets are intentionally absent: they are clipped against the final request
// at send time and must never make compaction happen earlier than the user's
// configured compact_ratio.
func (a *Agent) compactTrigger() int {
	window := a.effectiveContextWindow()
	if window <= 0 {
		return 0
	}
	ratio := a.compactRatio
	if ratio <= 0 {
		ratio = defaultCompactRatio
	}
	if a.ablation.Off(ablation.Compaction) {
		ratio = 0.5
	}
	return max(1, int(float64(window)*ratio))
}

// hardInputCeiling is a physical input-safety boundary, not another user
// compaction threshold. Reply budgets are resolved independently at send time.
func (a *Agent) hardInputCeiling() int {
	window := a.effectiveContextWindow()
	if window <= 0 {
		return 0
	}
	// Keep the normal protocol reserve on production-sized windows, while
	// allowing deliberately tiny test/custom windows to retain usable input
	// space instead of collapsing their hard ceiling to one token.
	reserve := min(protocolReserveTokens, max(1, window/20))
	return max(1, window-reserve)
}

// recentTailBudget is exactly 10% of window×compact_ratio. The same setting
// therefore gives the same retention proportion on small and large windows.
func (a *Agent) recentTailBudget() int {
	trigger := a.compactTrigger()
	if trigger <= 0 {
		return keptUserTurnsFloorTokens
	}
	return max(1, int(float64(trigger)*recentTailBudgetRatio))
}

// checkpointCeiling is the post-fold target. Candidates are never padded up to
// it; protected complete units may force the exceptional path below.
func (a *Agent) checkpointCeiling() int {
	trigger := a.compactTrigger()
	if trigger <= 0 {
		return 0
	}
	return max(1, int(float64(trigger)*checkpointCeilingRatio))
}

// SummarizeFrom keeps the compatibility index contract while installing a
// projection that compresses from that user-turn boundary onward.
func (a *Agent) SummarizeFrom(ctx context.Context, fromIdx int) error {
	return a.summarizeAtProjectionBoundary(ctx, fromIdx, "after")
}

// SummarizeUpTo keeps the compatibility index contract while installing a
// projection that compresses everything before that user-turn boundary.
func (a *Agent) SummarizeUpTo(ctx context.Context, toIdx int) error {
	return a.summarizeAtProjectionBoundary(ctx, toIdx, "before")
}

func (a *Agent) summarizeAtProjectionBoundary(ctx context.Context, canonicalIndex int, direction string) error {
	snap := a.snapshotExplicitCompression()
	if canonicalIndex < 0 || canonicalIndex >= len(snap.canonical) {
		return nil
	}
	anchor := snap.canonical[canonicalIndex]
	if !compressAnchorCandidate(anchor) {
		return nil
	}
	visibleIndex := -1
	for i, msg := range snap.visible {
		if !compressAnchorCandidate(msg) {
			continue
		}
		if anchor.CreatedAt != 0 && msg.CreatedAt == anchor.CreatedAt {
			visibleIndex = i
			break
		}
		if anchor.CreatedAt == 0 && UserMessageText(msg) == UserMessageText(anchor) {
			if visibleIndex >= 0 {
				return fmt.Errorf("summarize boundary is ambiguous in the current model context")
			}
			visibleIndex = i
		}
	}
	if visibleIndex < 0 {
		return fmt.Errorf("context compression unavailable: selected turn is no longer present in the model context")
	}
	result, err := a.compressVisibleRange(ctx, snap, CompactionTriggerManual, direction, visibleIndex, anchorPreview(UserMessageText(anchor)), "")
	if err != nil {
		return err
	}
	if result.Status != "ok" {
		reason := strings.TrimSpace(result.Reason)
		if reason == "" {
			reason = "selected range did not reduce the model context"
		}
		return fmt.Errorf("context compression skipped: %s", reason)
	}
	return nil
}

// IsCompactionSummary reports whether m is a rolling digest inserted by a
// prior compaction fold. Exported for session owners outside this package
// (e.g. the guardian) whose turn rollback must not treat a digest as a
// disposable user message.
func IsCompactionSummary(m provider.Message) bool { return isCompactionSummary(m) }

func (a *Agent) activeTurnStart(msgs []provider.Message) int {
	createdAt := a.activeTurnCreatedAt.Load()
	if createdAt == 0 {
		return -1
	}
	for i, m := range msgs {
		if m.Role == provider.RoleUser && m.CreatedAt == createdAt {
			return i
		}
	}
	return -1
}

// isCompactionSummary reports whether m is a rolling summary from a prior fold.
func isCompactionSummary(m provider.Message) bool {
	return m.Role == provider.RoleUser &&
		strings.HasPrefix(strings.TrimLeft(m.Content, "\n "), summaryTagOpen)
}

// pinnedPrefixLen counts the leading messages a fold keeps verbatim ahead of
// everything else: the system prompt and the first user turn (its task + stated
// facts/constraints) when it is small enough to be a brief. Digests are never
// pinned — any digest in the transcript enters the fold region and is merged
// into the next one, so a session cannot accumulate a chain of them.
func (a *Agent) pinnedPrefixLen(msgs []provider.Message) int {
	i := 0
	if i < len(msgs) && msgs[i].Role == provider.RoleSystem {
		i++
	}
	if i < len(msgs) && msgs[i].Role == provider.RoleUser && !isCompactionSummary(msgs[i]) && a.fixedPinnableUserTurn(msgs[i]) {
		i++
	}
	return i
}

func (a *Agent) fixedPinnableUserTurn(m provider.Message) bool {
	budget := defaultPinnedFirstUserTokens
	if a.budgets.FirstTurnPinTokens > 0 {
		budget = a.budgets.FirstTurnPinTokens
	}
	// The trigger guard stands whatever the setting: the pinned first turn sits
	// in the fixed prefix and is paid for on every request of the session.
	if trigger := a.compactTrigger(); trigger > 0 {
		if f := int(float64(trigger) * pinnedFirstUserTriggerFrac); f < budget {
			budget = f
		}
	}
	return fixedTokenEstimate(m) <= budget
}

// closedPrefixEnd is the largest prefix in which every tool call has its
// result. A fold ending anywhere else would split one provider transaction.
func closedPrefixEnd(msgs []provider.Message) int {
	open := map[string]bool{}
	end := 0
	for i, m := range msgs {
		if m.Role == provider.RoleTool && m.ToolCallID != "" {
			delete(open, m.ToolCallID)
		}
		for _, call := range m.ToolCalls {
			open[call.ID] = true
		}
		if len(open) == 0 {
			end = i + 1
		}
	}
	return end
}

func (a *Agent) keepIndexes(region []provider.Message) ([]bool, userTurnRetention) {
	keep := make([]bool, len(region))
	policyStart := 0
	for i, m := range region {
		if isCompactionSummary(m) {
			policyStart = i + 1
		}
	}
	// Retention applies only to messages since the latest digest; older kept
	// messages are allowed to fold on the next pass so they cannot grow forever.
	for i, m := range region {
		if i >= policyStart && shouldKeepMessage(m, a.keepPolicy) {
			keep[i] = true
		}
	}
	retention := a.keepUserTurns(region, keep)
	for i, m := range region {
		if !keep[i] {
			continue
		}
		switch m.Role {
		case provider.RoleTool:
			if j := findToolCaller(region, i, m.ToolCallID); j >= 0 {
				keepToolCallGroup(region, keep, j)
			}
		case provider.RoleAssistant:
			keepToolCallGroup(region, keep, i)
		}
	}
	return keep, retention
}

// fixedTokenEstimate is what every verbatim-retention decision measures with.
// Calibrated usage must not be used here: a threshold that moves with the last
// turn's ratio would keep a turn at one checkpoint and fold it at the next.
func fixedTokenEstimate(m provider.Message) int {
	return int(float64(msgChars(m))*fallbackTokPerChar) + messageImageInputTokens(m)
}

func keepToolCallGroup(region []provider.Message, keep []bool, assistantIndex int) {
	if assistantIndex < 0 || assistantIndex >= len(region) {
		return
	}
	m := region[assistantIndex]
	if m.Role != provider.RoleAssistant || len(m.ToolCalls) == 0 {
		return
	}
	keep[assistantIndex] = true
	ids := toolCallIDs(m)
	for j := assistantIndex + 1; j < len(region) && region[j].Role == provider.RoleTool; j++ {
		if ids[region[j].ToolCallID] {
			keep[j] = true
		}
	}
}

func shouldKeepMessage(m provider.Message, policy KeepPolicy) bool {
	if policy&KeepErrors != 0 && isErrorMessage(m) {
		return true
	}
	if policy&KeepUserMarked != 0 && isUserMarked(m) {
		return true
	}
	return false
}

func isErrorMessage(m provider.Message) bool {
	if m.Role != provider.RoleTool {
		return false
	}
	if failedExecution(m.ToolExecution) {
		return true
	}
	s := strings.TrimSpace(strings.ToLower(m.Content))
	return strings.HasPrefix(s, "error:") || strings.HasPrefix(s, "blocked:")
}

// failedExecution reads the failure the host already recorded, rather than
// guessing from the text. A `go test` run that reports FAIL exits non-zero
// while its output starts with "=== RUN", which no prefix match can see.
func failedExecution(ex *provider.ToolExecution) bool {
	if ex == nil {
		return false
	}
	if ex.State == tool.ShellStateFailed || ex.State == tool.ShellStateTimedOut {
		return true
	}
	if ex.ExitCode != nil && *ex.ExitCode != 0 {
		return true
	}
	return ex.Verification == tool.ShellVerificationFailed
}

func isUserMarked(m provider.Message) bool {
	if m.Role != provider.RoleUser {
		return false
	}
	content := strings.TrimSpace(strings.ToLower(m.Content))
	return strings.HasPrefix(content, "[[keep]]") ||
		strings.HasPrefix(content, "[keep]") ||
		strings.HasPrefix(content, "<keep>") ||
		strings.HasPrefix(content, "<!-- keep -->")
}

func findToolCaller(region []provider.Message, toolIndex int, id string) int {
	for i := toolIndex - 1; i >= 0; i-- {
		if region[i].Role != provider.RoleAssistant {
			continue
		}
		for _, tc := range region[i].ToolCalls {
			if tc.ID == id {
				return i
			}
		}
	}
	return -1
}

func toolCallIDs(m provider.Message) map[string]bool {
	ids := make(map[string]bool, len(m.ToolCalls))
	for _, tc := range m.ToolCalls {
		ids[tc.ID] = true
	}
	return ids
}

// planCompaction returns [head:start] to fold; the tail is recentTailBudget
// unless force halves it so CompactNow still reduces mid-size sessions.
func (a *Agent) planCompaction(msgs []provider.Message, min int, force bool) (head, start int, ok bool) {
	head = a.pinnedPrefixLen(msgs)
	if a.effectiveContextWindow() > 0 {
		budget := a.recentTailBudget()
		if force {
			if half := a.estimatedPromptTokens(provider.ModelMessages(msgs)) / 2; half > 0 && half < budget {
				budget = half
			}
		}
		start = tailStart(msgs, head, budget, a.tokPerChar(), a.tailFloor())
		// Remeasure when force or non-strict roles; strict-alternating otherwise
		// keeps a cheap tokPerChar overestimate of the tail under force.
		floor := max(head, len(msgs)-a.tailFloor())
		remeasure := force || !a.strictAlternatingRoles
		for remeasure && start < floor && a.estimatedPromptTokens(provider.ModelMessages(msgs[start:])) > budget {
			start++
			for start < floor && start < len(msgs) && msgs[start].Role == provider.RoleTool {
				start++
			}
		}
	} else {
		// No window: keep a fixed recent count, aligned off tool results.
		start = len(msgs) - a.tailFloor()
		for start > head && start < len(msgs) && msgs[start].Role == provider.RoleTool {
			start--
		}
	}
	start = max(start, head)
	if start-head < min {
		return head, start, false
	}
	return head, start, true
}

func (a *Agent) tailFloor() int {
	if a.recentKeep > minRecentKeep {
		return a.recentKeep
	}
	return minRecentKeep
}

// tailStart walks newest→oldest, growing the verbatim tail until the next
// message would push its token estimate past budgetTokens (but never below
// minKeep messages), then aligns the boundary back off any tool result so the
// tail never begins with an orphan whose assistant tool_calls were summarized
// away.
func tailStart(msgs []provider.Message, head, budgetTokens int, tokPerChar float64, minKeep int) int {
	start := len(msgs)
	acc := 0
	for i := len(msgs) - 1; i > head; i-- {
		c := int(float64(msgChars(msgs[i]))*tokPerChar) + messageImageInputTokens(msgs[i])
		if len(msgs)-i > minKeep && acc+c > budgetTokens {
			break
		}
		acc += c
		start = i
	}
	// start == len(msgs) when nothing fit the tail (a session too small to have a
	// message after head); there is no msgs[start] to align off, and the caller's
	// minCompactMessages check then no-ops the pass.
	for start > head && start < len(msgs) && msgs[start].Role == provider.RoleTool {
		start--
	}
	return start
}

// tokPerChar derives a tokens-per-character ratio from the last turn's real
// usage so per-message estimates track the provider's tokenizer without a local
// one. Reasoning content is excluded from the char count to match the prompt
// actually sent (the provider strips it). Falls back to ~4 chars/token before
// any usage is known, and ignores absurd ratios.
func (a *Agent) tokPerChar() float64 {
	if cal := a.sess.output.promptCalibration.Load(); cal != nil && cal.compactChars > 0 {
		if r := float64(cal.promptTokens) / float64(cal.compactChars); r > 0.05 && r < 2 {
			return r
		}
	}
	return fallbackTokPerChar
}

// textTokens sizes a bare string in real tokens. estimatedPromptTokens is for
// whole messages; budgeting text one line at a time, its per-message framing
// would outweigh the line.
func (a *Agent) textTokens(s string) int {
	return int(float64(len(s)) * a.tokPerChar())
}

// msgChars counts the characters that ride to the provider for one message —
// content plus tool-call names and arguments, but not reasoning (stripped on
// send).
func msgChars(m provider.Message) int {
	if m.LocalOnly {
		return 0
	}
	n := len(m.Content)
	for _, tc := range m.ToolCalls {
		n += len(tc.Name) + len(tc.Arguments)
	}
	return n
}

func charsOfMessages(msgs []provider.Message) int {
	n := 0
	for _, m := range msgs {
		n += msgChars(m)
	}
	return n
}

// summarize asks the executor's own provider (no tools) to distill the region
// into a briefing. instructions is optional /compact focus + PreCompact text.
// Named returns so defer can attach RequestCount and still return usage.
func (a *Agent) summarize(ctx context.Context, region []provider.Message, instructions string) (summary string, usage *provider.Usage, err error) {
	return a.summarizeWithPolicy(ctx, region, instructions, defaultSummaryTimeoutPolicy)
}

func (a *Agent) summarizeWithPolicy(parent context.Context, region []provider.Message, instructions string, policy summaryTimeoutPolicy) (summary string, usage *provider.Usage, err error) {
	sys := summarySystemPrompt
	if strings.TrimSpace(instructions) != "" {
		sys += "\n\nAdditional focus for this compaction (prioritize keeping this):\n" + strings.TrimSpace(instructions)
	}
	maxOut := summaryOutputMaxTokens
	if a.maxOutputTokens > 0 && a.maxOutputTokens < maxOut {
		maxOut = a.maxOutputTokens
	}
	// No checkpointCeiling clamp: that ratio is a post-fold storage target,
	// not an output budget. Clamping it strangled digests on small windows
	// mid-sentence (finish_reason=length); effectiveOutputBudget below still
	// keeps the request inside the window.
	req := provider.Request{
		Messages: []provider.Message{
			{Role: provider.RoleSystem, Content: sys},
			{Role: provider.RoleUser, Content: renderTranscript(region)},
		},
		MaxTokens:   maxOut,
		SessionID:   BranchID(a.sess.path),
		Temperature: provider.OptionalTemperature(a.temperature),
	}
	if budget, clipped, budgetErr := a.effectiveOutputBudget(req); budgetErr != nil {
		return "", usage, budgetErr
	} else if clipped {
		req.MaxTokens = budget
	}
	if req.MaxTokens > summaryOutputMaxTokens {
		req.MaxTokens = summaryOutputMaxTokens
	}
	if req.MaxTokens < 32 {
		return "", usage, fmt.Errorf("summary output budget too small (%d tokens)", req.MaxTokens)
	}
	summaryProvider := a.svc.compaction
	if summaryProvider == nil {
		summaryProvider = a.svc.prov
	}
	if summaryProvider == nil {
		return "", usage, fmt.Errorf("summary unavailable")
	}
	deadline := newSummaryDeadline(parent, policy)
	defer deadline.stop()
	ctx := provider.WithRequestAttemptCounter(deadline.ctx)
	defer func() {
		usage = provider.UsageWithRequestAttemptCount(ctx, usage)
		if usage != nil && (usage.TotalTokens > 0 || usage.RequestCount > 0) {
			a.svc.sink.Emit(event.Event{Kind: event.Usage, ModelRef: a.modelRef, Usage: usage, Pricing: a.svc.pricing, UsageSource: event.UsageSourceCompaction})
		}
	}()
	defer trackPublishedHostStream(ctx, func() { deadline.cancel(context.Canceled) })()
	ch, err := summaryProvider.Stream(ctx, req)
	if err != nil {
		if deadline.ctx.Err() != nil {
			return "", usage, deadline.cause(parent)
		}
		return "", usage, err
	}

	var b strings.Builder
	for {
		select {
		case <-deadline.ctx.Done():
			return "", usage, deadline.cause(parent)
		case chunk, ok := <-ch:
			if !ok {
				if usage != nil && usage.FinishReason == "length" {
					return "", usage, fmt.Errorf("%w: provider reached the output token limit", errSummaryOutputTruncated)
				}
				s := strings.TrimSpace(b.String())
				if s == "" {
					return "", usage, fmt.Errorf("summarizer returned empty output")
				}
				return s, usage, nil
			}
			deadline.received(chunk.Text, policy.Idle)
			switch chunk.Type {
			case provider.ChunkText:
				b.WriteString(chunk.Text)
				// The digest is already streaming; forwarding it is what lets a
				// frontend show a fold working rather than a spinner that cannot
				// tell slow from stuck. Coalesced downstream like any delta.
				a.svc.sink.Emit(event.Event{Kind: event.CompactionProgress, Text: chunk.Text})
			case provider.ChunkUsage:
				usage = chunk.Usage
			case provider.ChunkError:
				return "", usage, chunk.Err
			}
		}
	}
}

// summarizeOnce performs one application-layer summary request.
func (a *Agent) summarizeOnce(ctx context.Context, fold []provider.Message, instructions string) (string, *provider.Usage, error) {
	return a.summarize(ctx, fold, instructions)
}

// renderTranscript flattens messages into a readable transcript for summarization.
func renderTranscript(msgs []provider.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		if m.LocalOnly {
			continue
		}
		switch m.Role {
		case provider.RoleUser:
			fmt.Fprintf(&b, "[user]\n%s\n\n", messageSearchText(m))
		case provider.RoleAssistant:
			if m.Content != "" {
				fmt.Fprintf(&b, "[assistant]\n%s\n", m.Content)
			}
			for _, tc := range m.ToolCalls {
				fmt.Fprintf(&b, "[assistant calls %s] %s\n", tc.Name, sketchToolArgs(tc.Arguments))
			}
			b.WriteString("\n")
		case provider.RoleTool:
			body := m.Content
			if m.RawContent != "" {
				body = m.RawContent
			}
			fmt.Fprintf(&b, "[tool %s result]\n%s\n\n", m.Name, body)
		case provider.RoleSystem:
			fmt.Fprintf(&b, "[system]\n%s\n\n", m.Content)
		}
		if len(m.Images) > 0 {
			fmt.Fprintf(&b, "[%d image attachment(s) omitted from summary input; preserve only visual/OCR findings already recorded in surrounding text]\n\n", len(m.Images))
		}
	}
	return b.String()
}

// renderTranscriptVerbatim is recall output, not summarizer input: it preserves
// exact tool arguments as well as the canonical full tool body.
func renderTranscriptVerbatim(msgs []provider.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		if m.LocalOnly {
			continue
		}
		switch m.Role {
		case provider.RoleUser:
			fmt.Fprintf(&b, "[user]\n%s\n\n", messageSearchText(m))
		case provider.RoleAssistant:
			if m.Content != "" {
				fmt.Fprintf(&b, "[assistant]\n%s\n", m.Content)
			}
			for _, tc := range m.ToolCalls {
				args := tc.Arguments
				if args == "" {
					args = "(no arguments)"
				}
				fmt.Fprintf(&b, "[assistant calls %s] %s\n", tc.Name, args)
			}
			b.WriteString("\n")
		case provider.RoleTool:
			fmt.Fprintf(&b, "[tool %s result]\n%s\n\n", m.Name, messageSearchText(m))
		case provider.RoleSystem:
			fmt.Fprintf(&b, "[system]\n%s\n\n", m.Content)
		}
	}
	return b.String()
}

// sketchMaxArgValue bounds an argument value kept verbatim in the summarizer
// transcript. Paths, commands and patterns fit far below it; long payloads
// (file bodies, edit text, sub-agent prompts) do not.
const sketchMaxArgValue = 200

// sketchToolArgs renders tool-call arguments for the summarizer transcript.
// Short scalar values are kept verbatim so a digest can name the files and
// commands a fold actually touched — foldFacts derives the changes a digest
// must cover from these same arguments, which the old key-only sketch erased.
// Longer fields are replaced with a length placeholder, preserving #4317's
// guarantee that long argument text never rides into a digest to be
// reproduced into the session.
func sketchToolArgs(args string) string {
	if args == "" {
		return "(no arguments)"
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(args), &parsed); err != nil {
		// Not valid JSON — a short raw value may still be a path or command.
		if len(args) <= sketchMaxArgValue {
			return args
		}
		return summarizeToolArgs(args)
	}
	keys := make([]string, 0, len(parsed))
	for k := range parsed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		switch v := parsed[k].(type) {
		case string:
			if v == "" {
				parts = append(parts, k+"=(empty)")
			} else if len(v) <= sketchMaxArgValue {
				parts = append(parts, k+"="+v)
			} else {
				parts = append(parts, fmt.Sprintf("%s=(%d chars)", k, len(v)))
			}
		default:
			encoded, err := json.Marshal(v)
			if err != nil || len(encoded) > sketchMaxArgValue {
				parts = append(parts, fmt.Sprintf("%s=(%d bytes)", k, len(encoded)))
				continue
			}
			parts = append(parts, k+"="+string(encoded))
		}
	}
	// Short pairs first: even if a downstream consumer re-sketches or clips
	// this text, the identity fields (paths, commands) survive at the head.
	sort.Slice(parts, func(i, j int) bool { return len(parts[i]) < len(parts[j]) })
	return "{" + strings.Join(parts, ", ") + "}"
}

// summarizeToolArgs returns a short summary of tool-call arguments instead of
// the full JSON. This prevents the summarizer from reproducing long argument
// text (like sub-agent task prompts) in the compaction summary, which would
// leak into the session as a user message (#4317).
func summarizeToolArgs(args string) string {
	if args == "" {
		return "(no arguments)"
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(args), &parsed); err != nil {
		// Not valid JSON — return a length hint instead of raw text.
		return fmt.Sprintf("(%d bytes)", len(args))
	}
	keys := make([]string, 0, len(parsed))
	for k := range parsed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return fmt.Sprintf("{%s} (%d keys)", strings.Join(keys, ", "), len(parsed))
}
