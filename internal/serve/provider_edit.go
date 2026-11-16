// provider_edit.go — changing a source without flattening what it already knows.
package serve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"reasonix/internal/config"
)

// editProvider changes only the fields this panel owns and leaves the rest of
// the entry alone. UpsertProvider replaces an entry wholesale, so building one
// from the form would drop every field the form cannot show — per-model prices,
// effort vocabularies, context windows, headers, the preset it came from.
func (s *Server) editProvider(w http.ResponseWriter, r *http.Request) {
	if !s.grants.providerEdit {
		refuse(w, http.StatusForbidden, "provider.editing_disabled", "provider editing is not enabled on this server", nil)
		return
	}
	// The three compatibility fields are pointers so that "not sent" and "sent
	// empty" stay different answers: a client that does not show them must not
	// silently clear the headers a gateway needs.
	var body struct {
		Name            string                              `json:"name"`
		BaseURL         string                              `json:"baseUrl"`
		APIKey          string                              `json:"apiKey"`
		Models          []string                            `json:"models"`
		Default         string                              `json:"default"`
		Vision          []string                            `json:"vision"`
		ContextWindow   *int                                `json:"contextWindow"`
		MaxOutputTokens *int                                `json:"maxOutputTokens"`
		Thinking        *string                             `json:"thinking"`
		ModelOverrides  *map[string]providerModelLimitsView `json:"modelOverrides"`
		Headers         *map[string]string                  `json:"headers"`
		SessionIDHeader *string                             `json:"sessionIdHeader"`
		ExtraBody       *map[string]any                     `json:"extraBody"`
		// Which request shape this endpoint controls thinking with. No probe
		// answers it — a relay forwards a vendor's models under its own name —
		// so the declaration has to come from whoever knows what is behind it.
		ReasoningProtocol *string `json:"reasoningProtocol"`
	}
	if !decodeProviderBody(w, r, &body) {
		return
	}
	name := strings.TrimSpace(body.Name)
	edit := config.LoadForEdit(config.UserConfigPath())
	entry, ok := edit.Provider(name)
	if !ok {
		notFound(w, "provider", name)
		return
	}
	models := trimmedNonEmpty(body.Models)
	if len(models) == 0 {
		refuse(w, http.StatusBadRequest, "provider.no_models_picked", "pick at least one model", nil)
		return
	}
	def := strings.TrimSpace(body.Default)
	if def != "" && !slices.Contains(models, def) {
		refuse(w, http.StatusBadRequest, "provider.default_not_selected", "the default is not one of the selected models", map[string]any{"model": def})
		return
	}
	if base := strings.TrimSpace(body.BaseURL); base != "" {
		entry.BaseURL = base
	}
	entry.Models = models
	entry.Model = ""
	entry.Default = def
	applyVisionSelection(entry, trimmedNonEmpty(body.Vision))

	if body.ContextWindow != nil {
		// Zero is a real answer here — it turns automatic compaction off for
		// this source — so only a negative one is a mistake.
		if *body.ContextWindow < 0 {
			refuse(w, http.StatusBadRequest, "provider.bad_context_window", "context window cannot be negative", nil)
			return
		}
		entry.ContextWindow = *body.ContextWindow
	}
	if body.MaxOutputTokens != nil || body.Thinking != nil || body.ModelOverrides != nil {
		maxOutput := entry.MaxOutputTokens
		thinking := entry.Thinking
		limits := modelLimitsOf(entry)
		if body.MaxOutputTokens != nil {
			maxOutput = *body.MaxOutputTokens
		}
		if body.Thinking != nil {
			thinking = *body.Thinking
		}
		if body.ModelOverrides != nil {
			limits = *body.ModelOverrides
		}
		if err := applyProviderCompatibility(entry, entry.ContextWindow, maxOutput, thinking, limits); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	if body.Headers != nil {
		entry.Headers = trimmedHeaders(*body.Headers)
	}
	if body.SessionIDHeader != nil {
		value := strings.TrimSpace(*body.SessionIDHeader)
		if value != "" && !sessionIDHeaderRE.MatchString(value) {
			writeErr(w, http.StatusBadRequest, errors.New("session ID header name contains unsupported characters"))
			return
		}
		entry.SessionIDHeader = value
	}
	if body.ReasoningProtocol != nil {
		stored, ok := config.StoredReasoningProtocol(*body.ReasoningProtocol)
		if !ok {
			refuse(w, http.StatusBadRequest, "provider.bad_reasoning_protocol",
				fmt.Sprintf("%q is not a reasoning protocol", *body.ReasoningProtocol),
				map[string]any{"protocol": *body.ReasoningProtocol})
			return
		}
		entry.ReasoningProtocol = stored
	}
	if body.ExtraBody != nil {
		// A null cannot be written to TOML, so it would be dropped on save and
		// the field would silently never reach the wire.
		if path, ok := firstNullPath(*body.ExtraBody, ""); ok {
			refuse(w, http.StatusBadRequest, "provider.extra_body_null",
				fmt.Sprintf("extra body field %q cannot be null", path), map[string]any{"path": path})
			return
		}
		entry.ExtraBody = *body.ExtraBody
	}

	// Storing the key is the whole update: providers ask for it per request, so
	// a session running on an exhausted key picks up its replacement on the next
	// one without a rebuild that would interrupt the conversation.
	if key := strings.TrimSpace(body.APIKey); key != "" {
		if _, err := config.SetCredential(entry.APIKeyEnv, key); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	if err := edit.SaveTo(config.UserConfigPath()); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.applyProviderEditToRuntime(r.Context(), name); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// editProviderModel persists one model row without committing the outer
// connection editor's drafts. The dialog owns this boundary: once this returns,
// the override is on disk and the active runtime has been rebuilt from it.
func (s *Server) editProviderModel(w http.ResponseWriter, r *http.Request) {
	if !s.grants.providerEdit {
		refuse(w, http.StatusForbidden, "provider.editing_disabled", "provider editing is not enabled on this server", nil)
		return
	}
	var body struct {
		Name             string  `json:"name"`
		Model            string  `json:"model"`
		ContextWindow    int     `json:"contextWindow"`
		MaxOutputTokens  int     `json:"maxOutputTokens"`
		CompactRatio     float64 `json:"compactRatio"`
		CustomCompaction *bool   `json:"customCompaction"`
		CompactionEffort *string `json:"compactionEffort"`
		Vision           bool    `json:"vision"`
	}
	if !decodeProviderBody(w, r, &body) {
		return
	}
	name, model := strings.TrimSpace(body.Name), strings.TrimSpace(body.Model)
	if name == "" || model == "" {
		refuse(w, http.StatusBadRequest, "provider.model_required", "provider and model are required", nil)
		return
	}
	if body.ContextWindow < 0 {
		refuse(w, http.StatusBadRequest, "provider.bad_context_window", "context window cannot be negative", nil)
		return
	}
	if body.MaxOutputTokens < -1 {
		refuse(w, http.StatusBadRequest, "provider.bad_max_output", "maximum output tokens must be -1, 0, or a positive number", nil)
		return
	}
	customCompaction := body.CompactRatio != 0
	if body.CustomCompaction != nil {
		customCompaction = *body.CustomCompaction
	}
	if customCompaction {
		if !validDesktopCompactionRatio(body.CompactRatio) {
			refuse(w, http.StatusBadRequest, "compaction_ratio.invalid", "compact ratio must be between 0.10 and 0.90 with at most two decimal places", nil)
			return
		}
	} else {
		// The switch is the authority. Clearing it means inherit globally even
		// if an older UI happened to leave a stale number in its input.
		body.CompactRatio = 0
	}

	edit := config.LoadForEdit(config.UserConfigPath())
	entry, ok := edit.Provider(name)
	if !ok {
		notFound(w, "provider", name)
		return
	}
	models := entry.ChatModelList()
	if !slices.Contains(models, model) {
		models = append(models, model)
		entry.Models = models
		entry.Model = ""
	}
	if strings.TrimSpace(entry.Default) == "" {
		entry.Default = model
	}

	vision := slices.Clone(entry.VisionModels)
	if body.Vision {
		if !slices.Contains(vision, model) {
			vision = append(vision, model)
		}
	} else {
		vision = slices.DeleteFunc(vision, func(candidate string) bool { return candidate == model })
	}
	applyVisionSelection(entry, vision)

	if entry.ModelOverrides == nil {
		entry.ModelOverrides = make(map[string]config.ProviderModelOverride)
	}
	override := entry.ModelOverrides[model]
	override.ContextWindow = body.ContextWindow
	override.MaxOutputTokens = body.MaxOutputTokens
	override.CompactRatio = body.CompactRatio
	if body.CompactionEffort != nil {
		level, err := normalizeCompactionEffort(entry, model, *body.CompactionEffort)
		if err != nil {
			refuse(w, http.StatusBadRequest, "effort.unsupported_level", err.Error(), nil)
			return
		}
		override.CompactionEffort = level
	}
	if override.ContextWindow == 0 && override.MaxOutputTokens == 0 && override.CompactRatio == 0 && override.CompactionEffort == "" &&
		override.Vision == nil && override.ReasoningProtocol == "" && len(override.SupportedEfforts) == 0 && override.DefaultEffort == "" {
		delete(entry.ModelOverrides, model)
	} else {
		entry.ModelOverrides[model] = override
	}
	if len(entry.ModelOverrides) == 0 {
		entry.ModelOverrides = nil
	}

	if err := edit.SaveTo(config.UserConfigPath()); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.applyProviderEditToRuntime(r.Context(), name); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}

	// SaveTo returning nil is the persistence boundary. Re-loading through the
	// runtime/project merge is not a valid verification of the user file: that
	// merge may intentionally present a different provider layer and previously
	// turned successful writes into a permanent false error in this dialog.
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"model":            model,
		"contextWindow":    override.ContextWindow,
		"maxOutputTokens":  override.MaxOutputTokens,
		"compactRatio":     override.CompactRatio,
		"compactionEffort": override.CompactionEffort,
		"customCompaction": customCompaction,
		"vision":           body.Vision,
	})
}

// applyProviderEditToRuntime rebuilds the running session when the edited
// provider is the one it is talking to. Request-shape fields — thinking, the
// reasoning protocol, context windows — are snapshotted into the provider
// client at build time, not read per request (the API key is the exception;
// see editProvider), so a silent save left the conversation on the old shape
// until the next restart. The rebuild is switchModel: it refuses while work is
// running — the save stands and applies on the next rebuild — and carries the
// conversation over intact.
func (s *Server) applyProviderEditToRuntime(ctx context.Context, name string) error {
	ref := currentModelRef(s.ctl())
	provider := ref
	if i := strings.Index(ref, "/"); i > 0 {
		provider = ref[:i]
	}
	if provider != name {
		return nil
	}
	return s.switchModel(ctx, ref)
}

func applyProviderCompatibility(entry *config.ProviderEntry, contextWindow, maxOutputTokens int, thinking string, limits map[string]providerModelLimitsView) error {
	if contextWindow < 0 {
		return errors.New("context window cannot be negative")
	}
	if maxOutputTokens < -1 {
		return errors.New("maximum output tokens must be -1, 0, or a positive number")
	}
	thinking = strings.ToLower(strings.TrimSpace(thinking))
	switch thinking {
	case "", "enabled", "disabled", "adaptive":
	default:
		return fmt.Errorf("unsupported thinking mode %q", thinking)
	}
	entry.ContextWindow = contextWindow
	entry.MaxOutputTokens = maxOutputTokens
	entry.Thinking = thinking
	selected := make(map[string]bool, len(entry.Models))
	for _, model := range entry.Models {
		selected[model] = true
	}
	if entry.ModelOverrides == nil {
		entry.ModelOverrides = make(map[string]config.ProviderModelOverride)
	}
	for model, override := range entry.ModelOverrides {
		if !selected[model] {
			delete(entry.ModelOverrides, model)
			continue
		}
		limit, ok := limits[model]
		if ok {
			if limit.ContextWindow < 0 {
				return fmt.Errorf("model %q context window cannot be negative", model)
			}
			if limit.MaxOutputTokens < -1 {
				return fmt.Errorf("model %q maximum output tokens must be -1, 0, or a positive number", model)
			}
			if limit.CompactRatio != 0 && !validDesktopCompactionRatio(limit.CompactRatio) {
				return fmt.Errorf("model %q compact ratio must be between 0.10 and 0.90 with at most two decimal places", model)
			}
			override.ContextWindow = limit.ContextWindow
			override.MaxOutputTokens = limit.MaxOutputTokens
			override.CompactRatio = limit.CompactRatio
			level, err := normalizeCompactionEffort(entry, model, limit.CompactionEffort)
			if err != nil {
				return err
			}
			override.CompactionEffort = level
		} else {
			override.ContextWindow = 0
			override.MaxOutputTokens = 0
			override.CompactRatio = 0
			override.CompactionEffort = ""
		}
		if override.ContextWindow == 0 && override.MaxOutputTokens == 0 && override.CompactRatio == 0 && override.CompactionEffort == "" && override.Vision == nil && override.ReasoningProtocol == "" && len(override.SupportedEfforts) == 0 && override.DefaultEffort == "" {
			delete(entry.ModelOverrides, model)
		} else {
			entry.ModelOverrides[model] = override
		}
	}
	for model, limit := range limits {
		if !selected[model] {
			continue
		}
		if limit.ContextWindow < 0 {
			return fmt.Errorf("model %q context window cannot be negative", model)
		}
		if limit.MaxOutputTokens < -1 {
			return fmt.Errorf("model %q maximum output tokens must be -1, 0, or a positive number", model)
		}
		if limit.CompactRatio != 0 && !validDesktopCompactionRatio(limit.CompactRatio) {
			return fmt.Errorf("model %q compact ratio must be between 0.10 and 0.90 with at most two decimal places", model)
		}
		level, err := normalizeCompactionEffort(entry, model, limit.CompactionEffort)
		if err != nil {
			return err
		}
		if _, ok := entry.ModelOverrides[model]; !ok && (limit.ContextWindow != 0 || limit.MaxOutputTokens != 0 || limit.CompactRatio != 0 || level != "") {
			entry.ModelOverrides[model] = config.ProviderModelOverride{ContextWindow: limit.ContextWindow, MaxOutputTokens: limit.MaxOutputTokens, CompactRatio: limit.CompactRatio, CompactionEffort: level}
		}
	}
	if len(entry.ModelOverrides) == 0 {
		entry.ModelOverrides = nil
	}
	return nil
}

// applyVisionSelection makes the panel's list the whole answer. The provider-wide
// flag answers for every model a whitelist omits, and a per-model override beats
// both, so a toggle that only wrote the list would leave the user flipping a
// switch that changes nothing.
func applyVisionSelection(entry *config.ProviderEntry, vision []string) {
	entry.VisionModels = vision
	entry.Vision = false
	for _, model := range entry.Models {
		override, ok := entry.ModelOverrides[model]
		if !ok || override.Vision == nil {
			continue
		}
		reads := slices.Contains(vision, model)
		override.Vision = &reads
		entry.ModelOverrides[model] = override
	}
}

// trimmedHeaders drops blank names and values: a header with an empty name is
// not a header, and one with an empty value is a line the user was still typing.
func trimmedHeaders(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k != "" && v != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// firstNullPath reports the first null anywhere in the object, named by its
// path so the message points at the line to fix rather than at the whole field.
func firstNullPath(v any, path string) (string, bool) {
	switch t := v.(type) {
	case nil:
		return path, true
	case map[string]any:
		for k, inner := range t {
			at := k
			if path != "" {
				at = path + "." + k
			}
			if found, ok := firstNullPath(inner, at); ok {
				return found, true
			}
		}
	case []any:
		for i, inner := range t {
			if found, ok := firstNullPath(inner, fmt.Sprintf("%s[%d]", path, i)); ok {
				return found, true
			}
		}
	}
	return "", false
}

func trimmedNonEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// visionModelsOf answers per model rather than reading the whitelist, so a
// provider-wide flag or a per-model override shows up as the checkbox it is.
func visionModelsOf(cfg *config.Config, p *config.ProviderEntry) []string {
	out := make([]string, 0, len(p.Models))
	for _, model := range p.ChatModelList() {
		if entry, ok := cfg.ResolveModel(p.Name + "/" + model); ok && config.EffectiveVision(entry) {
			out = append(out, model)
		}
	}
	return out
}

// visionSettableOf is which models on this connection the kernel would honour a
// vision flag for. Resolved per model rather than per endpoint: DeepSeek serves
// an image-taking model beside text-only ones, and a connection-wide answer
// would speak for models it was never asked about.
func visionSettableOf(cfg *config.Config, p *config.ProviderEntry) []string {
	out := make([]string, 0, len(p.Models))
	for _, model := range p.ChatModelList() {
		if entry, ok := cfg.ResolveModel(p.Name + "/" + model); ok && config.CanConfigureVision(entry) {
			out = append(out, model)
		}
	}
	return out
}

// setProviderThinking pins or releases the plain-chat request shape. Relays
// that reject an unknown thinking/reasoning_effort field fail every request
// until this is off, and the endpoint's own error rarely names the field.
func (s *Server) setProviderThinking(w http.ResponseWriter, r *http.Request) {
	if !s.grants.providerEdit {
		refuse(w, http.StatusForbidden, "provider.editing_disabled", "provider editing is not enabled on this server", nil)
		return
	}
	var body struct {
		Name string `json:"name"`
		On   bool   `json:"on"`
	}
	if !decodeProviderBody(w, r, &body) {
		return
	}
	edit := config.LoadForEdit(config.UserConfigPath())
	entry, ok := edit.Provider(strings.TrimSpace(body.Name))
	if !ok {
		notFound(w, "provider", body.Name)
		return
	}
	if !config.CanConfigureThinkingParams(entry) {
		refuse(w, http.StatusBadRequest, "provider.no_thinking_param", "this protocol never sends thinking parameters", nil)
		return
	}
	config.SetThinkingParams(entry, body.On)
	if err := edit.SaveTo(config.UserConfigPath()); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.applyProviderEditToRuntime(r.Context(), strings.TrimSpace(body.Name)); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setProviderWebSearch records the tri-state for the endpoint-executed search
// tool. It is a real per-entry choice, unlike the protocol: the wire format is
// what makes it available, and this only says whether to use it.
func (s *Server) setProviderWebSearch(w http.ResponseWriter, r *http.Request) {
	if !s.grants.providerEdit {
		refuse(w, http.StatusForbidden, "provider.editing_disabled", "provider editing is not enabled on this server", nil)
		return
	}
	var body struct {
		Name string `json:"name"`
		On   bool   `json:"on"`
	}
	if !decodeProviderBody(w, r, &body) {
		return
	}
	edit := config.LoadForEdit(config.UserConfigPath())
	entry, ok := edit.Provider(strings.TrimSpace(body.Name))
	if !ok {
		notFound(w, "provider", body.Name)
		return
	}
	if !config.SupportsServerWebSearch(entry) {
		refuse(w, http.StatusBadRequest, "provider.no_websearch_wire", "this protocol has no wire format for a provider-executed web search", nil)
		return
	}
	on := body.On
	entry.WebSearch = &on
	if err := edit.SaveTo(config.UserConfigPath()); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.applyProviderEditToRuntime(r.Context(), strings.TrimSpace(body.Name)); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
