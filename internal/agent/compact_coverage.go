package agent

import (
	"encoding/json"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"reasonix/internal/evidence"
	"reasonix/internal/provider"
	"reasonix/internal/shellparse"
)

// Acceptance used to ask a digest one question: is it smaller? A digest that
// summarized nothing answers yes. So a fold is also measured on the two losses
// that hurt — a change forgotten, and a failure forgotten and so repeated.

// foldCoverage is what one digest kept of the facts a fold had to carry.
type foldCoverage struct {
	Mutations  []string // files the fold changed
	Failures   []string // commands the fold saw fail
	MissingMut []string
	MissingFai []string
}

// Required is how many facts the digest had to carry.
func (c foldCoverage) Required() int { return len(c.Mutations) + len(c.Failures) }

// Missing is how many it dropped.
func (c foldCoverage) Missing() int { return len(c.MissingMut) + len(c.MissingFai) }

// LostAChange reports a forgotten change — the severity line, and one the
// mechanism owns rather than a ratio someone picked: a forgotten change makes
// the agent wrong, a forgotten failure only makes it slow.
func (c foldCoverage) LostAChange() bool { return len(c.MissingMut) > 0 }

// LostEveryChange reports a digest that carried none of the fold's changes.
// That is not a quality judgment needing a threshold — it is a broken digest.
func (c foldCoverage) LostEveryChange() bool {
	return len(c.Mutations) > 0 && len(c.MissingMut) == len(c.Mutations)
}

// Reason names what went missing, for the receipt and the retry instruction.
func (c foldCoverage) Reason() string {
	var parts []string
	if len(c.MissingMut) > 0 {
		parts = append(parts, "changed files not mentioned: "+strings.Join(c.MissingMut, ", "))
	}
	if len(c.MissingFai) > 0 {
		parts = append(parts, "failures not mentioned: "+strings.Join(c.MissingFai, ", "))
	}
	return strings.Join(parts, "; ")
}

// foldFacts derives what a fold must carry forward, through the same pure
// classifier the ledger uses — the live ledger is per-task and never spans a
// fold. readOnly decides whether a call counts as a change.
func foldFacts(region []provider.Message, readOnly func(string) bool) foldCoverage {
	var cov foldCoverage
	seenMut, seenFail := map[string]bool{}, map[string]bool{}
	calls := map[string]provider.ToolCall{}
	for _, m := range region {
		for _, tc := range m.ToolCalls {
			calls[tc.ID] = tc
		}
		if m.Role != provider.RoleTool {
			continue
		}
		call, ok := calls[m.ToolCallID]
		if !ok {
			continue
		}
		failed := isErrorMessage(m)
		rec := evidence.ReceiptFromToolCall(call.Name, json.RawMessage(call.Arguments), !failed, readOnly(call.Name))
		if !failed && rec.Mutation && len(rec.Paths) > 0 {
			for _, p := range rec.Paths {
				if p = strings.TrimSpace(p); p != "" && !seenMut[p] {
					seenMut[p] = true
					cov.Mutations = append(cov.Mutations, p)
				}
			}
		}
		if failed {
			if cmd := commandSignature(rec.Command); cmd != "" && !seenFail[cmd] {
				seenFail[cmd] = true
				cov.Failures = append(cov.Failures, cmd)
			}
		}
	}
	sort.Strings(cov.Mutations)
	sort.Strings(cov.Failures)
	return cov
}

// measureFoldCoverage checks a digest against the facts its fold produced.
func measureFoldCoverage(region []provider.Message, readOnly func(string) bool, digest string) foldCoverage {
	cov := foldFacts(region, readOnly)
	haystack := strings.ToLower(digest)
	for _, p := range cov.Mutations {
		if !mentionsPath(haystack, p) {
			cov.MissingMut = append(cov.MissingMut, p)
		}
	}
	for _, c := range cov.Failures {
		if !strings.Contains(haystack, strings.ToLower(c)) {
			cov.MissingFai = append(cov.MissingFai, c)
		}
	}
	return cov
}

// mentionsPath accepts the full path or the bare file name: insisting on the
// full path would fail a digest that did its job.
func mentionsPath(haystack, p string) bool {
	lower := strings.ToLower(p)
	if strings.Contains(haystack, lower) {
		return true
	}
	base := path.Base(filepath.ToSlash(lower))
	return base != "" && base != "." && base != "/" && strings.Contains(haystack, base)
}

// commandSignature reduces a command to what a digest would repeat: the program
// and its first argument.
func commandSignature(command string) string {
	fields, malformed := shellparse.StaticFields(strings.TrimSpace(command))
	if malformed != "" || len(fields) == 0 {
		if trimmed := strings.TrimSpace(command); trimmed != "" {
			return firstLine(trimmed)
		}
		return ""
	}
	if len(fields) > 2 {
		fields = fields[:2]
	}
	return strings.Join(fields, " ")
}

// coverageRequirementInstruction tells the first call exactly what the
// validator will require. It is deliberately a checklist, not a second copy of
// the fold, and is derived before summarizer-only pruning can hide evidence.
func coverageRequirementInstruction(cov foldCoverage) string {
	if cov.Required() == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Mandatory coverage checklist: the digest must explicitly mention every item below; do not infer that a grouped description is enough.\n")
	if len(cov.Mutations) > 0 {
		b.WriteString("Changed files:\n")
		for _, p := range cov.Mutations {
			b.WriteString("- " + p + "\n")
		}
	}
	if len(cov.Failures) > 0 {
		b.WriteString("Failed commands:\n")
		for _, c := range cov.Failures {
			b.WriteString("- `" + c + "`\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// coverageRepairInput carries the existing digest plus only the tool evidence
// for facts it missed. The canonical fold remains untouched and continues to
// back search, recall, resume, and rewind.
func coverageRepairInput(region []provider.Message, readOnly func(string) bool, cov foldCoverage, digest string) []provider.Message {
	calls := map[string]provider.ToolCall{}
	for _, m := range region {
		for _, tc := range m.ToolCalls {
			calls[tc.ID] = tc
		}
	}
	missingMut := map[string]bool{}
	for _, p := range cov.MissingMut {
		missingMut[strings.TrimSpace(p)] = true
	}
	missingFail := map[string]bool{}
	for _, c := range cov.MissingFai {
		missingFail[c] = true
	}
	relevant := map[string]bool{}
	for _, m := range region {
		if m.Role != provider.RoleTool {
			continue
		}
		call, ok := calls[m.ToolCallID]
		if !ok {
			continue
		}
		failed := isErrorMessage(m)
		rec := evidence.ReceiptFromToolCall(call.Name, json.RawMessage(call.Arguments), !failed, readOnly(call.Name))
		if failed {
			relevant[m.ToolCallID] = missingFail[commandSignature(rec.Command)]
			continue
		}
		if !rec.Mutation {
			continue
		}
		for _, p := range rec.Paths {
			if missingMut[strings.TrimSpace(p)] {
				relevant[m.ToolCallID] = true
				break
			}
		}
	}
	out := []provider.Message{{
		Role:    provider.RoleUser,
		Content: "Existing digest (preserve it; produce only the missing addendum):\n" + strings.TrimSpace(digest),
	}}
	for _, m := range region {
		switch m.Role {
		case provider.RoleAssistant:
			selected := make([]provider.ToolCall, 0, len(m.ToolCalls))
			for _, tc := range m.ToolCalls {
				if relevant[tc.ID] {
					selected = append(selected, tc)
				}
			}
			if len(selected) > 0 {
				out = append(out, provider.Message{Role: provider.RoleAssistant, ToolCalls: selected})
			}
		case provider.RoleTool:
			if relevant[m.ToolCallID] {
				m.LocalOnly = false
				out = append(out, m)
			}
		}
	}
	return out
}

// coverageRetryInstruction names only the gap. Its result is appended to the
// first digest, so the repair cannot erase facts that were already preserved.
func coverageRetryInstruction(cov foldCoverage) string {
	var b strings.Builder
	b.WriteString("Produce only a concise addendum for the missing facts below. Use `## Files & code` and/or `## Errors & fixes` headings as appropriate. Do not rewrite the existing digest.\n")
	for _, p := range cov.MissingMut {
		b.WriteString("- the change made to " + p + ": what was changed and why\n")
	}
	for _, c := range cov.MissingFai {
		b.WriteString("- the failure of `" + c + "`: what failed and how it was resolved, or that it was not\n")
	}
	return b.String()
}

// coverageLedger is a deterministic local addendum for facts the generated
// digest omitted. Exact paths and failure signatures are sufficient for recall
// to find the canonical evidence, and unlike a second model request this cannot
// omit every change, time out, or consume another large prompt.
func coverageLedger(cov foldCoverage) string {
	if cov.Missing() == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Canonical coverage index\n")
	if len(cov.MissingMut) > 0 {
		b.WriteString("Changed files retained in canonical history:\n")
		for _, p := range cov.MissingMut {
			b.WriteString("- " + p + "\n")
		}
	}
	if len(cov.MissingFai) > 0 {
		b.WriteString("Failed commands retained in canonical history:\n")
		for _, c := range cov.MissingFai {
			b.WriteString("- `" + c + "`\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// toolIsReadOnly answers for this agent's registry. An unknown tool reads as
// read-only: over-counting changes buys repair calls for facts no digest can
// carry, and a check that only adds cost should ask for less.
func (a *Agent) toolIsReadOnly(name string) bool {
	if a == nil || a.svc.tools == nil {
		return true
	}
	t, ok := a.svc.tools.Get(name)
	if !ok {
		return true
	}
	return t.ReadOnly()
}

// coverageDemands reports whether a call is one the digest must carry, so the
// index can take everything else and nothing falls between the two.
func coverageDemands(rec evidence.Receipt, failed bool) bool {
	if failed {
		return commandSignature(rec.Command) != ""
	}
	return rec.Mutation && len(rec.Paths) > 0
}
