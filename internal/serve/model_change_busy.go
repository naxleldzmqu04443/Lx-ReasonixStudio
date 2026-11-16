package serve

import (
	"context"
	"time"

	"reasonix/internal/control"
)

func controllerBlocksModelChange(ctx context.Context, ctrl control.SessionAPI) bool {
	if ctrl == nil {
		return false
	}
	timeout := time.NewTimer(500 * time.Millisecond)
	defer timeout.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		status := ctrl.RuntimeStatus()
		if status.Cancellable || status.PendingPrompt || status.BackgroundJobs > 0 {
			return true
		}
		if !status.Running {
			return false
		}
		select {
		case <-ctx.Done():
			return true
		case <-timeout.C:
			return true
		case <-tick.C:
		}
	}
}
