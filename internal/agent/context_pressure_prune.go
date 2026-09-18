package agent

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"reasonix/internal/provider"
)

const (
	pressurePruneMinBytes  = 8192
	pressurePruneHeadBytes = 4096
	pressurePruneTailBytes = 1024
)

// pruneToolResultsAtPressure makes a deterministic, reversible projection edit
// before paying for a summary. Canonical messages remain exact for recall.
func (a *Agent) pruneToolResultsAtPressure(visible []provider.Message, sourceTokens int, trigger string) (bool, error) {
	a.sess.compactionRunMu.Lock()
	defer a.sess.compactionRunMu.Unlock()
	if providerVisibleFingerprint(provider.ModelMessages(visible)) != providerVisibleFingerprint(provider.ModelMessages(a.modelVisibleMessages())) {
		return false, errCompressStaleContext
	}
	projected := append([]provider.Message(nil), visible...)
	affected := 0
	for i := range projected {
		m := &projected[i]
		if m.Role != provider.RoleTool || len(m.Content) <= pressurePruneMinBytes || strings.HasPrefix(m.Content, snippedMarker) {
			continue
		}
		body := m.Content
		head := firstRunes(body, pressurePruneHeadBytes)
		tail := lastRunes(body, pressurePruneTailBytes)
		m.Content = fmt.Sprintf("%s%s, %d bytes; full original retained in the canonical transcript]\n%s\n[... %d bytes omitted ...]\n%s",
			snippedMarker, m.Name, len(body), head, omittedBytes(body, len(head), len(tail)), tail)
		m.RawContent = ""
		affected++
	}
	if affected == 0 {
		return false, nil
	}
	projected = provider.ProjectionMessages(projected)
	resultTokens := a.estimatedVisibleRequestTokens(projected)
	if resultTokens >= sourceTokens {
		return false, nil
	}

	canonical, transcriptVersion := a.sess.conversation.snapshotMessagesVersion()
	inputHash := a.contextMaintenanceInputHash(visible)
	outputHash := a.contextMaintenanceInputHash(projected)
	a.sess.compactionMu.Lock()
	previous := a.sess.compactionState
	current, currentVersion := a.sess.conversation.snapshotMessagesVersion()
	if currentVersion != transcriptVersion || len(current) != len(canonical) ||
		coveredPrefixHash(current, len(current)) != coveredPrefixHash(canonical, len(canonical)) {
		a.sess.compactionMu.Unlock()
		return false, errCompressStaleContext
	}
	now := time.Now().UTC()
	projectionVersion := previous.Projection.ProjectionVersion + 1
	coveredHash := coveredPrefixHash(canonical, len(canonical))
	receipt := &ContextMaintenanceReceipt{
		OperationID: fmt.Sprintf("prune-%d-%s", projectionVersion, outputHash), Status: "applied",
		Action: "prune", Trigger: trigger, SourceProjection: previous.Projection.ProjectionVersion,
		ProjectionVersion: projectionVersion, CoveredCount: len(canonical), CoveredPrefixHash: coveredHash,
		InputHash: inputHash, OutputHash: outputHash, InputTokens: sourceTokens, ResultTokens: resultTokens,
		SavedTokens: max(0, sourceTokens-resultTokens), AffectedToolResults: affected, CacheBreak: true, CreatedAt: now,
	}
	next := previous
	next.SchemaVersion = compactionStateSchemaCurrent
	next.TranscriptVersion = transcriptVersion
	next.Generation++
	next.PromptCacheKey = a.currentPromptCacheKeyLocked()
	next.Projection = ContextProjection{
		Messages: projected, TranscriptVersion: transcriptVersion, ProjectionVersion: projectionVersion,
		CoveredCount: len(canonical), CoveredPrefixHash: coveredHash,
		CoveredFingerprints: projectionMessageFingerprints(canonical, len(canonical)), SourceTokens: sourceTokens,
		ProjectionTokens: resultTokens, ViewInputHash: inputHash, ViewOutputHash: outputHash, CreatedAt: now,
	}
	next.LastReceipt = receipt
	next.Recall = RecallLedger{}
	next.UpdatedAt = now
	a.sess.compactionState = next
	if err := a.persistCompactionStateLocked(); err != nil {
		a.sess.compactionState = previous
		a.sess.compactionMu.Unlock()
		if errors.Is(err, errCompressStaleContext) {
			return false, err
		}
		return false, fmt.Errorf("persist pressure prune: %w", err)
	}
	a.sess.checkpointState = "applied"
	a.sess.compactionMu.Unlock()
	a.recordProjectionState("projection_installed", "pressure_prune", next, canonical)
	a.emitContextMaintenance(receipt)
	if resultTokens < a.compactTrigger() {
		a.resetCompactionFailures()
	}
	return true, nil
}
