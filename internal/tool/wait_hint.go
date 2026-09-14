package tool

import "context"

type waitTimeoutHintKey struct{}

// WithWaitTimeoutHint stamps whether the desktop wait-hint switch is on, so
// the wait tool can default a missing timeout_seconds when it is and keep the
// original wait-until-finished behavior when it is not.
func WithWaitTimeoutHint(ctx context.Context, enabled bool) context.Context {
	return context.WithValue(ctx, waitTimeoutHintKey{}, enabled)
}

// WaitTimeoutHintEnabled reports the stamped switch; an unstamped context is
// treated as off so legacy headless behavior is exactly preserved.
func WaitTimeoutHintEnabled(ctx context.Context) bool {
	v, _ := ctx.Value(waitTimeoutHintKey{}).(bool)
	return v
}
