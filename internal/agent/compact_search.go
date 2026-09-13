package agent

import (
	"fmt"
	"sort"
	"strings"

	"reasonix/internal/provider"
	"reasonix/internal/retrieval"
	"reasonix/internal/tool"
)

const (
	defaultRecallSearchLimit = 8
	maxRecallSearchLimit     = 20
	recallSnippetRunes       = 240
	recallSearchNoise        = 0.25
	recallKindUser           = "user_text"
	recallKindAssistant      = "assistant_text"
	recallKindToolIn         = "tool_input"
	recallKindToolOut        = "tool_output"
)

type recallDoc struct {
	position int
	kind     string
	tool     string
	text     string
	counts   map[string]int
	length   int
}

func buildRecallDocs(region []provider.Message) []recallDoc {
	callAt := map[string]int{}
	callName := map[string]string{}
	var docs []recallDoc
	add := func(pos int, kind, toolName, text string) {
		if strings.TrimSpace(text) == "" {
			return
		}
		terms := retrieval.Tokens(text)
		if len(terms) == 0 {
			return
		}
		docs = append(docs, recallDoc{position: pos, kind: kind, tool: toolName, text: text, counts: retrieval.Counts(terms), length: len(terms)})
	}
	for i, m := range region {
		if m.LocalOnly {
			continue
		}
		for _, tc := range m.ToolCalls {
			callAt[tc.ID], callName[tc.ID] = i, tc.Name
			add(i, recallKindToolIn, tc.Name, tc.Name+" "+string(tc.Arguments))
		}
		switch m.Role {
		case provider.RoleUser:
			if !isCompactionSummary(m) {
				add(i, recallKindUser, "", messageSearchText(m))
			}
		case provider.RoleAssistant:
			add(i, recallKindAssistant, "", m.Content)
		case provider.RoleTool:
			if pos, ok := callAt[m.ToolCallID]; ok {
				add(pos, recallKindToolOut, callName[m.ToolCallID], messageSearchText(m))
			}
		}
	}
	return docs
}

func messageSearchText(m provider.Message) string {
	if m.RawContent != "" {
		return m.RawContent
	}
	return m.Content
}

func searchFoldedRegion(region []provider.Message, query string, limit int) ([]tool.RecallHit, error) {
	terms, err := retrieval.QueryTerms(query)
	if err != nil {
		return nil, fmt.Errorf("recall: %w", err)
	}
	docs := buildRecallDocs(region)
	counts := make([]map[string]int, 0, len(docs))
	avgLen := 0.0
	for _, d := range docs {
		counts = append(counts, d.counts)
		avgLen += float64(d.length)
	}
	if len(docs) > 0 {
		avgLen /= float64(len(docs))
	}
	df := retrieval.DocumentFrequency(counts)
	type scored struct {
		doc   recallDoc
		score float64
	}
	var ranked []scored
	for _, d := range docs {
		if score := retrieval.BM25Score(d.counts, d.length, terms, df, len(docs), avgLen); score > 0 {
			ranked = append(ranked, scored{doc: d, score: score})
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].doc.position < ranked[j].doc.position
	})
	ranked = retrieval.KeepTopRelativeScore(ranked, recallSearchNoise, func(s scored) float64 { return s.score })
	hits := make([]tool.RecallHit, 0, limit)
	seen := map[string]bool{}
	for _, s := range ranked {
		if len(hits) >= limit {
			break
		}
		key := fmt.Sprintf("%d\x00%s", s.doc.position, s.doc.kind)
		if seen[key] {
			continue
		}
		seen[key] = true
		hits = append(hits, tool.RecallHit{Position: s.doc.position, Kind: s.doc.kind, Tool: s.doc.tool, Snippet: retrieval.MakeSnippet(s.doc.text, query, terms, recallSnippetRunes)})
	}
	return hits, nil
}

func normalizeRecallLimit(limit int) int {
	if limit <= 0 {
		return defaultRecallSearchLimit
	}
	return min(limit, maxRecallSearchLimit)
}

func renderRecallHits(query string, hits []tool.RecallHit) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Folded context matching %q:\n", query)
	for _, h := range hits {
		fmt.Fprintf(&b, "\n#%d %s", h.Position, h.Kind)
		if h.Tool != "" {
			b.WriteString(" " + h.Tool)
		}
		b.WriteString("\n" + h.Snippet + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func (a *Agent) searchRecallLocked(region []provider.Message, query string, req tool.RecallRequest, budget, left int) (tool.RecallResult, error) {
	hits, err := searchFoldedRegion(region, query, normalizeRecallLimit(req.Limit))
	if err != nil {
		return tool.RecallResult{BudgetLeft: left}, err
	}
	if len(hits) == 0 {
		return tool.RecallResult{Text: fmt.Sprintf("No folded message matches %q. The %d folded messages were all searched.", query, len(region)), Searched: len(region), BudgetLeft: left}, nil
	}
	text := renderRecallHits(query, hits)
	cost := a.textTokens(text)
	if cost > left {
		return tool.RecallResult{BudgetLeft: left}, fmt.Errorf("recall: %d tokens exceeds the %d left in this generation's recall budget — ask for fewer results", cost, left)
	}
	a.sess.compactionState.Recall.SpentTokens += cost
	return tool.RecallResult{Text: text, Hits: hits, Searched: len(region), Tokens: cost, BudgetLeft: budget - a.sess.compactionState.Recall.SpentTokens}, nil
}
