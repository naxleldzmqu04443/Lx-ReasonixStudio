package serve

import (
	"reasonix/internal/config"
	"strings"
)

func normalizeCompactionEffort(entry *config.ProviderEntry, model, level string) (string, error) {
	level = strings.TrimSpace(level)
	if level == "" || level == "auto" {
		return "", nil
	}
	return entry.NormalizeCompactionEffort(model, level)
}
