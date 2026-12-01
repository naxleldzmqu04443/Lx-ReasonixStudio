package boot

import (
	"reasonix/internal/agentpreset"
	"reasonix/internal/tool"
)

// Canonical Agent role-setting identifiers re-exported for frontends that
// already import boot. Prefer agentpreset directly in new code.
const (
	AgentPresetBalanced = string(agentpreset.Balanced)
	AgentPresetDelivery = string(agentpreset.Delivery)
)

// Deprecated TokenMode constants — one compatibility version. Prefer
// AgentPreset* and NormalizeAgentPreset.
const (
	TokenModeFull     = "full"
	TokenModeEconomy  = "economy"
	TokenModeDelivery = "delivery"
)

// NormalizeAgentPreset maps free-form and legacy values to a canonical
// agent role setting. Empty/unknown → balanced.
func NormalizeAgentPreset(raw string) string {
	return string(agentpreset.Normalize(raw))
}

// NormalizeTokenMode is the deprecated alias that returns legacy tokenMode
// names (economy/full/delivery) for dual-write and older clients.
func NormalizeTokenMode(mode string) string {
	return agentpreset.LegacyTokenMode(agentpreset.Normalize(mode))
}

// AgentPresetFromTokenMode maps a legacy tokenMode onto a role setting.
func AgentPresetFromTokenMode(mode string) string {
	return string(agentpreset.FromLegacyTokenMode(mode))
}

// TokenModeFromAgentPreset maps a role setting onto the dual-write tokenMode.
func TokenModeFromAgentPreset(preset string) string {
	return agentpreset.LegacyTokenMode(agentpreset.Normalize(preset))
}

// CoreProviderToolNames is the stable top-level tool surface shared by every
// Agent role setting under identical configuration. Host-control tools
// (ask, update_goal, todo_write, complete_step) are appended when enabled.
func CoreProviderToolNames() []string {
	return []string{
		"bash",
		"bash_output",
		"browser_open",
		"browser_read",
		"browser_find",
		"browser_act",
		"kill_shell",
		"wait",
		"read_file",
		"view_image",
		"show_image",
		"edit_file",
		"write_file",
		"compress",
		"recall",
		"context_budget",
		"schedule_create",
		"schedule_list",
		"schedule_delete",
		"use_capability",
	}
}

// HostControlToolNames are collaboration/contract tools that may appear in the
// provider schema independently of the Agent role setting.
func HostControlToolNames() []string {
	return []string{
		"ask",
		"update_goal",
		"todo_write",
		"complete_step",
	}
}

// GoalOnlyToolNames are host-control tools whose contract exists only inside a
// Goal turn. An assembly that can never arm one drops them from the schema
// rather than shipping a definition the model can only fail to call.
func GoalOnlyToolNames() []string {
	return []string{"update_goal"}
}

// UnifiedProviderToolNames returns the provider-visible allowlist for a boot
// with host-control tools enabled.
func UnifiedProviderToolNames() []string {
	core := CoreProviderToolNames()
	host := HostControlToolNames()
	out := make([]string, 0, len(core)+len(host))
	out = append(out, core...)
	out = append(out, host...)
	return out
}

// applyUnifiedProviderToolSurface restricts Schemas/ContractEntries to the
// shared core + host-control tools. use_capability can still Get every
// registered tool, including those hidden from the provider schema.
func applyUnifiedProviderToolSurface(reg *tool.Registry, goalTurnsUnreachable bool) {
	if reg == nil {
		return
	}
	unreachable := map[string]bool{}
	if goalTurnsUnreachable {
		for _, name := range GoalOnlyToolNames() {
			unreachable[name] = true
		}
	}
	allow := make([]string, 0, 16)
	for _, name := range UnifiedProviderToolNames() {
		if unreachable[name] {
			continue
		}
		if _, ok := reg.Get(name); ok {
			allow = append(allow, name)
		}
	}
	// Always keep use_capability if somehow only that remains.
	if len(allow) == 0 {
		if _, ok := reg.Get("use_capability"); ok {
			allow = []string{"use_capability"}
		}
	}
	reg.SetProviderVisibleTools(allow)
}

func applyBuiltinTimerSetting(reg *tool.Registry, enabled bool) {
	if reg != nil && !enabled {
		reg.RemovePrefix("schedule_")
	}
}
