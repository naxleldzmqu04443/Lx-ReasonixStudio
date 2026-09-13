package tool

import (
	"context"
	"errors"
)

var (
	ErrScheduleDisabled = errors.New("built-in timers are disabled")
	ErrScheduleNotFound = errors.New("timer not found")
)

type ScheduleCreateRequest struct {
	Prompt       string
	AfterSeconds *int64
	At           string
	EverySeconds *int64
}

type ScheduleEntry struct {
	ID           string `json:"id"`
	Prompt       string `json:"prompt"`
	Kind         string `json:"kind"`
	CreatedAt    string `json:"createdAt"`
	NextAt       string `json:"nextAt"`
	AfterSeconds int64  `json:"afterSeconds,omitempty"`
	EverySeconds int64  `json:"everySeconds,omitempty"`
}

type ScheduleSnapshot struct {
	Enabled bool            `json:"enabled"`
	Items   []ScheduleEntry `json:"items"`
	Error   string          `json:"error,omitempty"`
}

type ScheduleRuntime interface {
	CreateSchedule(ScheduleCreateRequest) (ScheduleEntry, error)
	ScheduleSnapshot() ScheduleSnapshot
	DeleteSchedule(string) error
	DeleteAllSchedules() error
}

type scheduleRuntimeKey struct{}

func WithScheduleRuntime(ctx context.Context, runtime ScheduleRuntime) context.Context {
	if runtime == nil {
		return ctx
	}
	return context.WithValue(ctx, scheduleRuntimeKey{}, runtime)
}

func ScheduleRuntimeFromContext(ctx context.Context) (ScheduleRuntime, bool) {
	runtime, ok := ctx.Value(scheduleRuntimeKey{}).(ScheduleRuntime)
	return runtime, ok && runtime != nil
}
