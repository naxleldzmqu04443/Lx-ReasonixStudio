package config

import "strings"

func (e *ProviderEntry) CompactionEffortCapability(model string) EffortCapability {
	cp := *e
	cp.Model = model
	cp.applyModelOverride()
	return EffortCapabilityForEntry(&cp)
}

func (e *ProviderEntry) NormalizeCompactionEffort(model, level string) (string, error) {
	cp := *e
	cp.Model = model
	cp.applyModelOverride()
	return NormalizeEffort(&cp, level)
}

// CompactionEffort resolves independently of the session's interactive effort.
func (e *ProviderEntry) CompactionEffort() (string, error) {
	level := ""
	if ov, ok := e.modelOverrideForModel(e.Model); ok {
		level = strings.TrimSpace(ov.CompactionEffort)
	}
	if level == "" || level == "auto" {
		return EffortCapabilityForEntry(e).Default, nil
	}
	return NormalizeEffort(e, level)
}
