package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"reasonix/internal/tool"
)

func init() {
	tool.RegisterBuiltin(scheduleCreate{})
	tool.RegisterBuiltin(scheduleList{})
	tool.RegisterBuiltin(scheduleDelete{})
}

type scheduleCreate struct{}

func (scheduleCreate) Name() string { return "schedule_create" }
func (scheduleCreate) Description() string {
	return "Create one durable reminder for this conversation. Use after_seconds for relative requests such as 'in 3 minutes', at for an exact RFC3339 time, or every_seconds for a repeating reminder (minimum 300 seconds). The reminder is delivered only when the current turn is idle, so it never interrupts tools or an approval prompt."
}
func (scheduleCreate) Schema() json.RawMessage {
	return json.RawMessage(`{"additionalProperties":false,"properties":{"after_seconds":{"minimum":1,"type":"integer"},"at":{"description":"Exact future time in RFC3339 form, including timezone.","type":"string"},"every_seconds":{"minimum":300,"type":"integer"},"prompt":{"description":"What to remind the user about.","minLength":1,"type":"string"}},"required":["prompt"],"type":"object"}`)
}
func (scheduleCreate) ReadOnly() bool { return false }
func (scheduleCreate) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var args struct {
		Prompt       string `json:"prompt"`
		AfterSeconds *int64 `json:"after_seconds"`
		At           string `json:"at"`
		EverySeconds *int64 `json:"every_seconds"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("schedule_create arguments: %w", err)
	}
	runtime, ok := tool.ScheduleRuntimeFromContext(ctx)
	if !ok {
		return "", fmt.Errorf("schedule_create is unavailable outside the root conversation")
	}
	entry, err := runtime.CreateSchedule(tool.ScheduleCreateRequest{Prompt: strings.TrimSpace(args.Prompt), AfterSeconds: args.AfterSeconds, At: strings.TrimSpace(args.At), EverySeconds: args.EverySeconds})
	if err != nil {
		return "", err
	}
	return marshalSchedule(entry)
}

type scheduleList struct{}

func (scheduleList) Name() string { return "schedule_list" }
func (scheduleList) Description() string {
	return "List active reminders for this conversation, including their ids and next trigger times."
}
func (scheduleList) Schema() json.RawMessage {
	return json.RawMessage(`{"additionalProperties":false,"properties":{},"type":"object"}`)
}
func (scheduleList) ReadOnly() bool     { return true }
func (scheduleList) PlanModeSafe() bool { return true }
func (scheduleList) Execute(ctx context.Context, _ json.RawMessage) (string, error) {
	runtime, ok := tool.ScheduleRuntimeFromContext(ctx)
	if !ok {
		return "", fmt.Errorf("schedule_list is unavailable outside the root conversation")
	}
	return marshalSchedule(runtime.ScheduleSnapshot())
}

type scheduleDelete struct{}

func (scheduleDelete) Name() string { return "schedule_delete" }
func (scheduleDelete) Description() string {
	return "Stop one reminder by id, or stop every reminder in this conversation with all=true."
}
func (scheduleDelete) Schema() json.RawMessage {
	return json.RawMessage(`{"additionalProperties":false,"properties":{"all":{"description":"Stop all active reminders.","type":"boolean"},"id":{"description":"Timer id returned by schedule_create or schedule_list.","type":"string"}},"type":"object"}`)
}
func (scheduleDelete) ReadOnly() bool { return false }
func (scheduleDelete) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var args struct {
		ID  string `json:"id"`
		All bool   `json:"all"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("schedule_delete arguments: %w", err)
	}
	runtime, ok := tool.ScheduleRuntimeFromContext(ctx)
	if !ok {
		return "", fmt.Errorf("schedule_delete is unavailable outside the root conversation")
	}
	if args.All {
		if err := runtime.DeleteAllSchedules(); err != nil {
			return "", err
		}
		return `{"status":"stopped","all":true}`, nil
	}
	id := strings.TrimSpace(args.ID)
	if id == "" {
		return "", fmt.Errorf("schedule_delete requires id or all=true")
	}
	if err := runtime.DeleteSchedule(id); err != nil {
		return "", err
	}
	return marshalSchedule(map[string]any{"status": "stopped", "id": id})
}

func marshalSchedule(value any) (string, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode schedule result: %w", err)
	}
	return string(body), nil
}
