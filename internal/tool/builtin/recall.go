package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"reasonix/internal/tool"
)

const maxRecallPositions = 8

func init() { tool.RegisterBuiltin(recallContext{}) }

type recallContext struct{}

func (recallContext) Name() string { return "recall" }

func (recallContext) Description() string {
	return "Bring folded conversation back: read #n positions from the folded-work index, or search the whole folded region by query. Prefer re-reading a file over recalling it. One budget per compaction covers both operations."
}

func (recallContext) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"additionalProperties":false,
"properties":{
  "positions":{"type":"array","minItems":1,"maxItems":8,"items":{"type":"integer","minimum":0},"description":"Read these #n addresses, without the '#'."},
  "query":{"type":"string","description":"Search folded user, assistant, tool input, and tool output text."},
  "limit":{"type":"integer","minimum":1,"maximum":20,"description":"Search hits (default 8)."}
}
}`)
}

// ReadOnly is true in the permission/workspace sense: recall only reads this
// session's own canonical transcript.
func (recallContext) ReadOnly() bool { return true }

func (recallContext) PlanModeSafe() bool { return true }

func (recallContext) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var request struct {
		Positions []int  `json:"positions"`
		Query     string `json:"query"`
		Limit     int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &request); err != nil {
		return "", fmt.Errorf("invalid recall args: %w", err)
	}
	query := strings.TrimSpace(request.Query)
	if query != "" && len(request.Positions) > 0 {
		return "", fmt.Errorf("recall: give positions to read or a query to search, not both")
	}
	if query == "" && len(request.Positions) == 0 {
		return "", fmt.Errorf("recall: give positions to read, or a query to search")
	}
	if len(request.Positions) > maxRecallPositions {
		return "", fmt.Errorf("recall: at most %d positions per call", maxRecallPositions)
	}
	recaller, ok := tool.ContextRecallerFromContext(ctx)
	if !ok {
		return "", fmt.Errorf("recall is unavailable outside an active agent session")
	}
	result, err := recaller.RecallContext(ctx, tool.RecallRequest{Positions: request.Positions, Query: query, Limit: request.Limit})
	if err != nil {
		return "", err
	}
	if query != "" {
		return renderRecallSearch(result), nil
	}
	return renderRecall(result), nil
}

func renderRecallSearch(res tool.RecallResult) string {
	var b strings.Builder
	b.WriteString(res.Text)
	fmt.Fprintf(&b, "\n\n[searched %d folded messages; %d tokens; %d left before the next compaction",
		res.Searched, res.Tokens, res.BudgetLeft)
	if len(res.Hits) > 0 {
		b.WriteString("; read exact matches with positions")
	}
	b.WriteString("]")
	return b.String()
}

// renderRecall puts the accounting last: the content is what the model is here
// to read, and a footer keeps the budget visible without framing every line.
func renderRecall(res tool.RecallResult) string {
	var b strings.Builder
	b.WriteString(res.Text)
	if !strings.HasSuffix(res.Text, "\n") {
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "\n[recalled %s; %d tokens; %d left before the next compaction",
		positionList(res.Recalled), res.Tokens, res.BudgetLeft)
	if len(res.Missing) > 0 {
		fmt.Fprintf(&b, "; no longer addressable: %s", positionList(res.Missing))
	}
	b.WriteString("]")
	return b.String()
}

func positionList(positions []int) string {
	if len(positions) == 0 {
		return "nothing"
	}
	parts := make([]string, len(positions))
	for i, p := range positions {
		parts[i] = fmt.Sprintf("#%d", p)
	}
	return strings.Join(parts, ", ")
}
