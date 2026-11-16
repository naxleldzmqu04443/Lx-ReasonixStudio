package control

import (
	"context"
	"errors"

	"reasonix/internal/agent"
)

var ErrNoInterruptedResponse = errors.New("there is no interrupted model response to continue")

func (c *Controller) ContinueResponse() error {
	if c.Running() {
		return ErrTurnRunning
	}
	previous, ok := c.executor.InterruptedResponse()
	if !ok {
		return ErrNoInterruptedResponse
	}
	if c.runGuardedInbox(func(ctx context.Context) error {
		return newTurnOrchestrator(c).runTurnLoopWithPreparedTurn(
			ctx,
			orchestratedTurn{raw: agent.UserMessageText(previous), synthetic: true, continueResponse: true, images: &turnImages{}},
		)
	}, nil) != turnStarted {
		return ErrTurnRunning
	}
	return nil
}
