package boot

import (
	"reasonix/internal/agent"
	"reasonix/internal/config"
)

// compactionBudgets carries the user's fold bounds to every agent the boot
// assembles, parent and sub-agent alike, so a setting does not silently stop
// applying one delegation down.
func compactionBudgets(cfg *config.Config) agent.CompactionBudgets {
	if cfg == nil {
		return agent.CompactionBudgets{}
	}
	return agent.CompactionBudgets{
		UserTurnKeepTokens: cfg.Agent.UserTurnKeepTokens,
		FirstTurnPinTokens: cfg.Agent.FirstTurnPinTokens,
	}
}
