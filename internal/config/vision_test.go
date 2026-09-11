package config

import "testing"

// A relay forwards someone else's models under its own name, so nothing here
// labels them. EffectiveVision answers no — the right default for deciding
// whether to send pixels — but the user has to be told which no it is, or the
// composer states a limitation of Claude that was never established.
func TestVisionDeclaredSeparatesNoFromNobodySaid(t *testing.T) {
	relay := &ProviderEntry{Name: "relay", Kind: "openai", BaseURL: "https://relay.example.com/v1", Model: "claude-sonnet-4-5"}
	if EffectiveVision(relay) {
		t.Fatal("an unlabelled relay model must not be sent images by default")
	}
	if VisionDeclared(relay) {
		t.Fatal("nobody labelled this model, so the panel must not report a settled answer")
	}

	ticked := &ProviderEntry{Name: "relay", Kind: "openai", BaseURL: "https://relay.example.com/v1",
		Model: "claude-sonnet-4-5", Models: []string{"claude-sonnet-4-5"}, VisionModels: []string{"claude-sonnet-4-5"}}
	if !EffectiveVision(ticked) || !VisionDeclared(ticked) {
		t.Fatal("ticking the model in the panel is what settles it, and it did not")
	}

	// An unconfigured official endpoint is also undecided: the user can explicitly
	// declare a newer model before the built-in catalog knows about it.
	deepseek := &ProviderEntry{Name: "deepseek", Kind: "openai", BaseURL: "https://api.deepseek.com", Model: "deepseek-v4"}
	if EffectiveVision(deepseek) || VisionDeclared(deepseek) {
		t.Fatal("an unconfigured DeepSeek model must stay off without being locked")
	}
}

func TestDeepSeekVisionCanBeDecidedPerModel(t *testing.T) {
	entry := func(model string) *ProviderEntry {
		return &ProviderEntry{
			Name: "deepseek", Kind: "openai", BaseURL: "https://api.deepseek.com", Model: model,
			Models: []string{model}, VisionModels: []string{model},
		}
	}

	for _, model := range []string{"deepseek-v4-flash-vision-exp", "deepseek-v4-flash", "deepseek-v4-pro", "deepseek-v5-vision"} {
		configured := entry(model)
		if !CanConfigureVision(configured) || !EffectiveVision(configured) || !VisionDeclared(configured) {
			t.Fatalf("an explicit image declaration for %s must be authoritative", model)
		}
	}

	auto := &ProviderEntry{Name: "deepseek", Kind: "openai", BaseURL: "https://api.deepseek.com", Model: "deepseek-v4-flash-vision-exp"}
	if !EffectiveVision(auto) || !VisionDeclared(auto) {
		t.Fatal("the built-in DeepSeek image model must remain enabled by default")
	}
	auto.VisionModels = []string{}
	if EffectiveVision(auto) || !VisionDeclared(auto) || !ModelVisionConfigured(auto) {
		t.Fatal("an explicit image-input disable must override the built-in catalog")
	}

	// A gateway that reimplements the wire is still the user's call to make.
	relay := &ProviderEntry{
		Name: "relay", Kind: "openai", BaseURL: "https://relay.example.com/v1",
		Model: "deepseek-v4-pro", Models: []string{"deepseek-v4-pro"}, VisionModels: []string{"deepseek-v4-pro"},
	}
	if !CanConfigureVision(relay) {
		t.Fatal("a custom gateway may implement its own multimodal translation")
	}
}
