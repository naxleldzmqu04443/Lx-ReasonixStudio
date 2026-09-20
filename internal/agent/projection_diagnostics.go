package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"reasonix/internal/event"
	"reasonix/internal/provider"
)

// ProjectionMessageFingerprint records hashes only; no conversation content is
// copied into the context sidecar or diagnostic log.
type ProjectionMessageFingerprint struct {
	CanonicalIndex         int    `json:"canonical_index"`
	Role                   string `json:"role"`
	MessageHash            string `json:"message_hash"`
	ContentHash            string `json:"content_hash"`
	ImagesHash             string `json:"images_hash"`
	ReasoningContentHash   string `json:"reasoning_content_hash"`
	ReasoningIDHash        string `json:"reasoning_id_hash"`
	ReasoningStatusHash    string `json:"reasoning_status_hash"`
	ReasoningSignatureHash string `json:"reasoning_signature_hash"`
	ToolCallIDHash         string `json:"tool_call_id_hash"`
	NameHash               string `json:"name_hash"`
	ToolCallsHash          string `json:"tool_calls_hash"`
	ResponsesItemsHash     string `json:"responses_items_hash"`
}

var projectionDiagnosticSeen sync.Map
var projectionBypassNoticeSeen sync.Map
var projectionDiagnosticWriteMu sync.Mutex

func projectionMessageFingerprints(msgs []provider.Message, n int) []ProjectionMessageFingerprint {
	if n <= 0 || n > len(msgs) {
		return nil
	}
	type diagnosticCall struct {
		ID               string `json:"id,omitempty"`
		Name             string `json:"name,omitempty"`
		Arguments        string `json:"args,omitempty"`
		ThoughtSignature string `json:"ts,omitempty"`
	}
	out := make([]ProjectionMessageFingerprint, 0, n)
	for i, candidate := range msgs[:n] {
		projected := provider.ModelMessages([]provider.Message{candidate})
		if len(projected) == 0 {
			continue
		}
		m := projected[0]
		calls := make([]diagnosticCall, 0, len(m.ToolCalls))
		for _, call := range m.ToolCalls {
			calls = append(calls, diagnosticCall{
				ID: call.ID, Name: call.Name, Arguments: call.Arguments,
				ThoughtSignature: call.ThoughtSignature,
			})
		}
		out = append(out, ProjectionMessageFingerprint{
			CanonicalIndex:         i,
			Role:                   string(m.Role),
			MessageHash:            providerVisibleFingerprint([]provider.Message{m}),
			ContentHash:            projectionDiagnosticHash(m.Content),
			ImagesHash:             projectionDiagnosticHash(m.Images),
			ReasoningContentHash:   projectionDiagnosticHash(m.ReasoningContent),
			ReasoningIDHash:        projectionDiagnosticHash(m.ReasoningID),
			ReasoningStatusHash:    projectionDiagnosticHash(m.ReasoningStatus),
			ReasoningSignatureHash: projectionDiagnosticHash(m.ReasoningSignature),
			ToolCallIDHash:         projectionDiagnosticHash(m.ToolCallID),
			NameHash:               projectionDiagnosticHash(m.Name),
			ToolCallsHash:          projectionDiagnosticHash(calls),
			ResponsesItemsHash:     projectionDiagnosticHash(m.ResponsesItems),
		})
	}
	return out
}

func projectionDiagnosticHash(value any) string {
	b, err := json.Marshal(value)
	if err != nil {
		return "marshal-error"
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

func projectionFingerprintChanges(stored, current ProjectionMessageFingerprint) []string {
	var fields []string
	if stored.CanonicalIndex != current.CanonicalIndex {
		fields = append(fields, "canonical_index")
	}
	if stored.Role != current.Role {
		fields = append(fields, "role")
	}
	checks := []struct {
		name, before, after string
	}{
		{"content", stored.ContentHash, current.ContentHash},
		{"images", stored.ImagesHash, current.ImagesHash},
		{"reasoning_content", stored.ReasoningContentHash, current.ReasoningContentHash},
		{"reasoning_id", stored.ReasoningIDHash, current.ReasoningIDHash},
		{"reasoning_status", stored.ReasoningStatusHash, current.ReasoningStatusHash},
		{"reasoning_signature", stored.ReasoningSignatureHash, current.ReasoningSignatureHash},
		{"tool_call_id", stored.ToolCallIDHash, current.ToolCallIDHash},
		{"name", stored.NameHash, current.NameHash},
		{"tool_calls", stored.ToolCallsHash, current.ToolCallsHash},
		{"responses_items", stored.ResponsesItemsHash, current.ResponsesItemsHash},
	}
	for _, check := range checks {
		if check.before != check.after {
			fields = append(fields, check.name)
		}
	}
	return fields
}

func projectionInvalidDetails(st CompactionState, msgs []provider.Message, transcriptVersion uint64, cacheKey string, fingerprint func([]provider.Message, int) string) (string, string) {
	if len(st.Projection.Messages) == 0 {
		return "projection_empty", ""
	}
	if !projectionLineageOK(st, cacheKey) {
		return "lineage_mismatch", ""
	}
	n := st.Projection.CoveredCount
	if n <= 0 || n > len(msgs) {
		return "covered_count_out_of_range", ""
	}
	if st.Projection.CoveredPrefixHash == "" {
		return "stored_prefix_hash_missing", ""
	}
	if fingerprint == nil {
		fingerprint = coveredPrefixHash
	}
	currentHash := fingerprint(msgs, n)
	if currentHash != st.Projection.CoveredPrefixHash {
		return "covered_prefix_hash_mismatch", currentHash
	}
	if st.TranscriptVersion != transcriptVersion && st.Projection.TranscriptVersion != transcriptVersion && n >= len(msgs) {
		return "transcript_version_mismatch_without_tail", currentHash
	}
	return "unknown", currentHash
}

func (a *Agent) projectionValidOrDiagnose(phase string, st CompactionState, msgs []provider.Message, transcriptVersion uint64, cacheKey string, fingerprint func([]provider.Message, int) string) bool {
	if projectionValid(st, msgs, transcriptVersion, cacheKey, fingerprint) {
		return true
	}
	if a == nil || len(st.Projection.Messages) == 0 {
		return false
	}
	reason, currentHash := projectionInvalidDetails(st, msgs, transcriptVersion, cacheKey, fingerprint)
	a.recordProjectionInvalid(phase, st, msgs, transcriptVersion, cacheKey, fingerprint)
	if !projectionValidationBypassable(reason) {
		return false
	}
	a.emitProjectionValidationBypass(phase, reason, currentHash, st)
	return true
}

func projectionValidationBypassable(reason string) bool {
	switch reason {
	case "covered_prefix_hash_mismatch", "stored_prefix_hash_missing", "transcript_version_mismatch_without_tail", "unknown":
		return true
	default:
		return false
	}
}

func (a *Agent) emitProjectionValidationBypass(phase, reason, currentHash string, st CompactionState) {
	key := strings.Join([]string{a.sess.path, reason, st.Projection.CoveredPrefixHash, currentHash,
		fmtUint(st.Projection.ProjectionVersion), fmtUint(st.Generation)}, "|")
	if _, loaded := projectionBypassNoticeSeen.LoadOrStore(key, struct{}{}); loaded {
		return
	}
	a.svc.sink.Emit(event.Event{
		Kind: event.Notice, Level: event.LevelWarn,
		Text:   "投影校验异常，已继续使用现有压缩上下文。",
		Detail: fmt.Sprintf("phase=%s reason=%s；内容校验已禁用，未回退完整历史", phase, reason),
	})
}

func (a *Agent) recordProjectionInvalid(phase string, st CompactionState, msgs []provider.Message, transcriptVersion uint64, cacheKey string, fingerprint func([]provider.Message, int) string) {
	reason, currentHash := projectionInvalidDetails(st, msgs, transcriptVersion, cacheKey, fingerprint)
	rewriteVersion := 0
	if a.sess.conversation != nil {
		rewriteVersion = a.sess.conversation.RewriteVersion()
	}
	key := strings.Join([]string{a.sess.path, phase, reason, st.Projection.CoveredPrefixHash, currentHash,
		fmtUint(st.Projection.ProjectionVersion), fmtUint(st.Generation), fmtInt(rewriteVersion)}, "|")
	if _, loaded := projectionDiagnosticSeen.LoadOrStore(key, struct{}{}); loaded {
		return
	}

	current := projectionMessageFingerprints(msgs, st.Projection.CoveredCount)
	firstStored, firstCurrent := ProjectionMessageFingerprint{}, ProjectionMessageFingerprint{}
	first := -1
	changed := []string(nil)
	limit := min(len(st.Projection.CoveredFingerprints), len(current))
	for i := 0; i < limit; i++ {
		if st.Projection.CoveredFingerprints[i].MessageHash != current[i].MessageHash {
			first, firstStored, firstCurrent = i, st.Projection.CoveredFingerprints[i], current[i]
			changed = projectionFingerprintChanges(firstStored, firstCurrent)
			break
		}
	}
	if first < 0 && len(st.Projection.CoveredFingerprints) != len(current) {
		first = limit
		changed = []string{"provider_visible_message_count"}
		if first < len(st.Projection.CoveredFingerprints) {
			firstStored = st.Projection.CoveredFingerprints[first]
		}
		if first < len(current) {
			firstCurrent = current[first]
		}
	}
	if len(st.Projection.CoveredFingerprints) == 0 {
		changed = []string{"stored_message_fingerprints_unavailable"}
	}
	record := map[string]any{
		"ts": time.Now().UTC(), "event": "projection_invalid", "phase": phase, "reason": reason,
		"stored_prefix_hash": st.Projection.CoveredPrefixHash, "current_prefix_hash": currentHash,
		"covered_count": st.Projection.CoveredCount, "canonical_count": len(msgs),
		"stored_transcript_version": st.TranscriptVersion, "projection_transcript_version": st.Projection.TranscriptVersion,
		"current_transcript_version": transcriptVersion, "projection_version": st.Projection.ProjectionVersion,
		"generation": st.Generation, "rewrite_version": rewriteVersion,
		"stored_cache_key_hash":    projectionDiagnosticHash(st.PromptCacheKey),
		"current_cache_key_hash":   projectionDiagnosticHash(cacheKey),
		"stored_fingerprint_count": len(st.Projection.CoveredFingerprints), "current_fingerprint_count": len(current),
		"first_different_provider_index": first, "changed_fields": changed,
		"stored_message": firstStored, "current_message": firstCurrent,
	}
	a.writeProjectionDiagnostic(record)
	slog.Warn("agent: projection invalid", "phase", phase, "reason", reason, "covered", st.Projection.CoveredCount,
		"canonical", len(msgs), "stored_hash", st.Projection.CoveredPrefixHash, "current_hash", currentHash,
		"first_difference", first, "changed_fields", strings.Join(changed, ","), "diagnostic", projectionDiagnosticPath(a.sess.path))
}

func (a *Agent) recordProjectionState(eventName, phase string, st CompactionState, canonical []provider.Message) {
	if a == nil || len(st.Projection.Messages) == 0 {
		return
	}
	a.writeProjectionDiagnostic(map[string]any{
		"ts": time.Now().UTC(), "event": eventName, "phase": phase,
		"stored_prefix_hash": st.Projection.CoveredPrefixHash, "covered_count": st.Projection.CoveredCount,
		"canonical_count": len(canonical), "transcript_version": st.TranscriptVersion,
		"projection_transcript_version": st.Projection.TranscriptVersion,
		"projection_version":            st.Projection.ProjectionVersion, "generation": st.Generation,
		"source_tokens": st.Projection.SourceTokens, "projection_tokens": st.Projection.ProjectionTokens,
		"fingerprint_count": len(st.Projection.CoveredFingerprints),
	})
}

func (a *Agent) writeProjectionDiagnostic(record map[string]any) {
	path := projectionDiagnosticPath(a.sess.path)
	if path == "" {
		return
	}
	b, err := json.Marshal(record)
	if err != nil {
		return
	}
	b = append(b, '\n')
	projectionDiagnosticWriteMu.Lock()
	defer projectionDiagnosticWriteMu.Unlock()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		slog.Warn("agent: open projection diagnostic", "path", path, "err", err)
		return
	}
	_, writeErr := f.Write(b)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		slog.Warn("agent: write projection diagnostic", "path", path, "write_err", writeErr, "close_err", closeErr)
	}
}

func projectionDiagnosticPath(sessionPath string) string {
	path := ContextStatePath(sessionPath)
	if path == "" {
		return ""
	}
	return path + ".projection-debug.jsonl"
}

func fmtUint(value uint64) string { return projectionDiagnosticHash(value) }
func fmtInt(value int) string     { return projectionDiagnosticHash(value) }
