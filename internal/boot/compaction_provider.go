package boot

import (
	"fmt"

	"reasonix/internal/config"
	"reasonix/internal/netclient"
	"reasonix/internal/provider"
)

func resolveCompactionProvider(resolver provider.Resolver, cfg *config.Config, proxy netclient.ProxySpec, entry *config.ProviderEntry, ref string) (provider.Provider, error) {
	effort, err := entry.CompactionEffort()
	if err != nil {
		return nil, fmt.Errorf("compaction effort for %s: %w", ref, err)
	}
	if effort == "" {
		return nil, nil
	}
	return resolveProvider(resolver, cfg, proxy, provider.Selection{Ref: ref, Effort: &effort})
}
