package config

import (
	"net/url"
	"slices"
	"strings"

	"reasonix/internal/provider/openai"
)

var mimoVisionModels = map[string]bool{
	"mimo-v2.5":    true,
	"mimo-v2-omni": true,
}

// InferVisionModels returns model IDs that look like chat models with image-input
// support. It is intentionally conservative and meant for Settings defaults; an
// explicit provider vision_models list remains the source of truth.
func InferVisionModels(models []string) []string {
	out := make([]string, 0, len(models))
	seen := map[string]bool{}
	for _, model := range models {
		model = strings.TrimSpace(model)
		if model == "" || seen[model] || !IsLikelyChatModel(model) || !IsLikelyVisionModel(model) {
			continue
		}
		seen[model] = true
		out = append(out, model)
	}
	return out
}

func IsLikelyVisionModel(model string) bool {
	model = strings.TrimSpace(model)
	if model == "" {
		return false
	}
	lower := strings.ToLower(model)
	if mimoVisionModels[lower] {
		return true
	}
	tokens := strings.FieldsFunc(lower, modelTokenSeparator)
	if slices.Contains(tokens, "audio") {
		return false
	}
	if strings.HasPrefix(lower, "gpt-4o") {
		return true
	}
	for _, token := range tokens {
		switch token {
		case "vl", "vision", "visual", "multimodal", "omni":
			return true
		}
	}
	return false
}

func modelTokenSeparator(r rune) bool {
	return r == '-' || r == '_' || r == '.' || r == '/' || r == ':'
}

// CanConfigureVision reports whether Settings may expose per-model image-input
// controls. An explicit user selection is authoritative for every provider;
// whether the remote endpoint really accepts pixels is ultimately its contract.
func CanConfigureVision(e *ProviderEntry) bool {
	return e != nil
}

// EffectiveVision resolves whether the selected model accepts image input.
// Explicit model metadata always wins, including on official vendor endpoints.
// Without an explicit choice, known vendor catalogs remain safe defaults.
func EffectiveVision(e *ProviderEntry) bool {
	if e == nil {
		return false
	}
	if enabled, explicit := explicitModelVision(e); explicit {
		return enabled
	}
	if e.Vision {
		return true
	}
	if openai.IsDeepSeek(e.BaseURL) {
		return e.VisionModels == nil && openai.DeepSeekTakesImages(e.Model)
	}
	return isOfficialMimoVisionEntry(e)
}

// VisionDeclared reports whether anything answers the image question for this
// entry at all, as opposed to nobody having said. EffectiveVision folds "no"
// and "unlabelled" into one false — the right default for deciding whether to
// send pixels, and the wrong thing to tell a user, because a relay's model is
// not text-only, it is undeclared.
func VisionDeclared(e *ProviderEntry) bool {
	if e == nil {
		return false
	}
	if _, explicit := explicitModelVision(e); explicit {
		return true
	}
	if e.Vision || isOfficialMimoVisionEntry(e) {
		return true
	}
	return openai.IsDeepSeek(e.BaseURL) && openai.DeepSeekTakesImages(e.Model)
}

// ExplicitModelVision reports whether the selected model has an explicit,
// positive image capability declaration that the endpoint is allowed to use.
// Keep this query separate from EffectiveVision so callers can distinguish a
// model-scoped capability from provider-wide or endpoint-inferred support.
func ExplicitModelVision(e *ProviderEntry) bool {
	if e == nil {
		return false
	}
	enabled, explicit := explicitModelVision(e)
	return explicit && enabled
}

// ModelVisionConfigured distinguishes a user's explicit yes or no from an
// unconfigured model that should still receive catalog defaults.
func ModelVisionConfigured(e *ProviderEntry) bool {
	if e == nil {
		return false
	}
	if e.Vision {
		return true
	}
	_, explicit := explicitModelVision(e)
	return explicit
}

func explicitModelVision(e *ProviderEntry) (enabled, explicit bool) {
	if e == nil {
		return false, false
	}
	if e.visionOverride != nil {
		return *e.visionOverride, true
	}
	if e.HasVisionModel(e.Model) {
		return true, true
	}
	if e.VisionModels != nil && !e.Vision {
		return false, true
	}
	return false, false
}

func (e *ProviderEntry) HasVisionModel(model string) bool {
	model = strings.TrimSpace(model)
	if model == "" {
		return false
	}
	for _, candidate := range e.VisionModels {
		if strings.EqualFold(strings.TrimSpace(candidate), model) {
			return true
		}
	}
	return false
}

func isOfficialMimoVisionEntry(e *ProviderEntry) bool {
	if !isOpenAIProviderKind(e) || !mimoVisionModels[strings.ToLower(strings.TrimSpace(e.Model))] {
		return false
	}
	switch officialMimoHost(e.BaseURL) {
	case "api.xiaomimimo.com", "token-plan-cn.xiaomimimo.com":
		return true
	default:
		return false
	}
}

func officialMimoHost(baseURL string) string {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}
