// Package modelrouting provides sophisticated model routing and provider selection
package modelrouting

import (
	"errors"
	"omnillm/internal/database"
	"omnillm/internal/lib/catalogcache"
	"omnillm/internal/providers/types"
	"omnillm/internal/systemone"
	"regexp"
	"sort"
	"strings"
	"time"
)

var ErrCatalogUnavailable = errors.New("model catalog unavailable")

type ResolvedModelRoute struct {
	SelectedModel      *types.Model     `json:"selectedModel"`
	CandidateProviders []types.Provider `json:"candidateProviders"`
	AvailableModels    []types.Model    `json:"availableModels"`
	// Copilot binds its wire protocol by exact, account-local catalog ID.
	CopilotModelIDs map[string]string `json:"-"`
}

type ModelCache struct{ catalog *catalogcache.Cache }

func NewModelCache() *ModelCache {
	return &ModelCache{catalog: catalogcache.New(5*time.Minute, 0)}
}

func GetCachedOrFetchModels(provider types.Provider, cache *ModelCache) (*types.ModelsResponse, error) {
	// Providers owning freshness must not be wrapped in another TTL.
	if managed, ok := provider.(interface{ ManagesModelCache() bool }); ok && managed.ManagesModelCache() {
		return provider.GetModels()
	}
	return cache.catalog.Get(provider.GetInstanceID(), provider.GetID(), func() (*types.ModelsResponse, error) {
		models, err := provider.GetModels()
		if models != nil && models.Degraded {
			copy := *models
			copy.Degraded = true
			if copy.Source == "" {
				copy.Source = "fallback"
			}
			return &copy, nil
		}
		return models, err
	})
}

func GetEnabledModelsByProvider(providers []types.Provider, cache *ModelCache) (map[string][]types.Model, error) {
	modelsByProvider := make(map[string][]types.Model)
	stateCache := database.GetModelStateCache()
	var discoveryErr error

	for _, provider := range providers {
		providerModels, err := GetCachedOrFetchModels(provider, cache)
		if err != nil || providerModels == nil || len(providerModels.Data) == 0 {
			discoveryErr = ErrCatalogUnavailable
			continue
		}
		if providerModels.Degraded {
			// A fallback catalog can establish availability, but not absence.
			discoveryErr = ErrCatalogUnavailable
		}

		instanceID := provider.GetInstanceID()
		disabledModels := stateCache.GetDisabledModels(instanceID)

		enabledModels := make([]types.Model, 0, len(providerModels.Data))
		for _, m := range providerModels.Data {
			if !disabledModels[m.ID] {
				enabledModels = append(enabledModels, m)
			}
		}
		modelsByProvider[instanceID] = enabledModels
	}

	return modelsByProvider, discoveryErr
}

func SortProvidersByPriority(providers []types.Provider) []types.Provider {
	sorted := make([]types.Provider, len(providers))
	copy(sorted, providers)

	// Load priorities from the in-memory cache (zero DB queries on hot path).
	instances := database.GetModelResolutionCache().GetAllProviderInstances()
	priorityMap := make(map[string]int, len(instances))
	for _, inst := range instances {
		priorityMap[inst.InstanceID] = inst.Priority
	}

	sort.Slice(sorted, func(i, j int) bool {
		pi := priorityMap[sorted[i].GetInstanceID()]
		pj := priorityMap[sorted[j].GetInstanceID()]
		if pi != pj {
			return pi < pj
		}
		// Fall back to alphabetical if same priority
		return sorted[i].GetInstanceID() < sorted[j].GetInstanceID()
	})

	return sorted
}

// ProviderResolver resolves generation against a caller-owned provider snapshot.
// Callers must hold lifecycle leases for the snapshot until execution completes.
func ProviderResolver(providers []types.Provider) func(string, string, string, *ModelCache) (*ResolvedModelRoute, error) {
	return func(requestedModel, normalizedModel, providerID string, cache *ModelCache) (*ResolvedModelRoute, error) {
		return resolveProvidersForOperation(providers, requestedModel, normalizedModel, providerID, cache, false)
	}
}

// EvaluationResolver resolves evaluation against a caller-owned provider snapshot.
func EvaluationResolver(providers []types.Provider) func(string, string, string, *ModelCache) (*ResolvedModelRoute, error) {
	return func(requestedModel, normalizedModel, providerID string, cache *ModelCache) (*ResolvedModelRoute, error) {
		return resolveProvidersForOperation(providers, requestedModel, normalizedModel, providerID, cache, true)
	}
}

func resolveProvidersForOperation(providers []types.Provider, requestedModel, normalizedModel, providerID string, cache *ModelCache, evaluation bool) (*ResolvedModelRoute, error) {
	activeProviders := make([]types.Provider, 0)
	for _, p := range providers {
		_, native := p.(systemone.Evaluator)
		if native != evaluation {
			if p.GetInstanceID() == providerID && !evaluation {
				return nil, systemone.ErrUnsupported
			}
			continue
		}
		activeProviders = append(activeProviders, p)
	}

	// If a specific provider is requested, filter to only that provider.
	if providerID != "" {
		filtered := make([]types.Provider, 0, 1)
		for _, p := range activeProviders {
			if p.GetInstanceID() == providerID {
				filtered = append(filtered, p)
				break
			}
		}
		if len(filtered) == 0 {
			return &ResolvedModelRoute{
				SelectedModel:      nil,
				CandidateProviders: []types.Provider{},
			}, nil
		}
		activeProviders = filtered
	}

	if len(activeProviders) == 0 {
		if len(providers) > 0 {
			return &ResolvedModelRoute{CandidateProviders: []types.Provider{}}, nil
		}
		return nil, ErrCatalogUnavailable
	}

	// When a specific provider is pinned (e.g. from a virtual model upstream), skip
	// the model-list check entirely. The /models API may be unavailable or may not
	// list the model (e.g. DeepSeek stripped from the Alibaba hardcoded fallback when
	// /models returns 401), but the provider can still serve the model. Synthesise a
	// passthrough entry so the request proceeds. Copilot still needs discovery
	// on pinned routes because the catalog supplies its wire protocol.
	if providerID != "" && len(activeProviders) == 1 && activeProviders[0].GetID() != string(types.ProviderGitHubCopilot) {
		provider := activeProviders[0]
		pinned := types.Model{
			ID:       requestedModel,
			Name:     requestedModel,
			Provider: provider.GetInstanceID(),
		}
		return &ResolvedModelRoute{
			SelectedModel:      &pinned,
			CandidateProviders: []types.Provider{provider},
		}, nil
	}

	modelsByProvider, discoveryErr := GetEnabledModelsByProvider(activeProviders, cache)
	route := &ResolvedModelRoute{CopilotModelIDs: make(map[string]string)}
	alias := alternateClaudeVersion(requestedModel)
	for _, provider := range activeProviders {
		id := provider.GetInstanceID()
		models := modelsByProvider[id]
		route.AvailableModels = append(route.AvailableModels, models...)
		alternative := normalizedModel
		if provider.GetID() == string(types.ProviderGitHubCopilot) {
			alternative = alias
		}
		match := catalogMatch(models, requestedModel, alternative)
		if match == nil {
			continue
		}
		if provider.GetID() == string(types.ProviderAlibaba) {
			if modes := modelAPIModes(*match); len(modes) > 0 && !containsString(modes, "openai-compatible") {
				continue
			}
		}
		if provider.GetID() == string(types.ProviderGitHubCopilot) {
			route.CopilotModelIDs[id] = match.ID
		}
		if route.SelectedModel == nil || (route.SelectedModel.ID != requestedModel && match.ID == requestedModel) {
			route.SelectedModel = match
		}
		route.CandidateProviders = append(route.CandidateProviders, provider)
	}
	if len(route.CandidateProviders) == 0 && discoveryErr != nil && !evaluation {
		return nil, discoveryErr
	}
	route.CandidateProviders = SortProvidersByPriority(route.CandidateProviders)
	return route, nil
}

var claudeVersion = regexp.MustCompile(`^(claude-(?:sonnet|opus|haiku)-[0-9]+)([.-])([0-9]+)$`)

func alternateClaudeVersion(id string) string {
	parts := claudeVersion.FindStringSubmatch(id)
	if parts == nil {
		return ""
	}
	separator := "."
	if parts[2] == "." {
		separator = "-"
	}
	return parts[1] + separator + parts[3]
}

func catalogMatch(models []types.Model, requested, alternative string) *types.Model {
	var fallback *types.Model
	for i := range models {
		if models[i].ID == requested {
			return &models[i]
		}
		if alternative != "" && models[i].ID == alternative {
			fallback = &models[i]
		}
	}
	return fallback
}

func modelAPIModes(model types.Model) []string {
	if model.Capabilities == nil {
		return nil
	}
	raw, ok := model.Capabilities["api_modes"]
	if !ok {
		return nil
	}
	switch value := raw.(type) {
	case []string:
		return value
	case []interface{}:
		result := make([]string, 0, len(value))
		for _, item := range value {
			if text, ok := item.(string); ok && text != "" {
				result = append(result, text)
			}
		}
		return result
	default:
		return nil
	}
}

func providerConfig(provider types.Provider) map[string]interface{} {
	type configProvider interface {
		GetConfig() map[string]interface{}
	}
	if configured, ok := provider.(configProvider); ok {
		return configured.GetConfig()
	}
	return nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// ParseProviderPrefix splits a model string of the form "<instanceID>/<modelID>"
// into the provider instance ID and the bare model ID.
//
// If the input contains no "/" the returned providerID is empty and modelID
// equals the original input, so callers can always use modelID as the real
// model name regardless of whether a prefix was supplied.
//
// Examples:
//
//	"copilot-jzhu-abk/gpt-4o-mini"  → ("copilot-jzhu-abk", "gpt-4o-mini")
//	"gpt-4o-mini"                    → ("", "gpt-4o-mini")
func ParseProviderPrefix(modelName string) (providerID, modelID string) {
	if before, after, found := strings.Cut(modelName, "/"); found {
		return before, after
	}
	return "", modelName
}

func NormalizeModelName(modelName string) string {
	normalizedModel := strings.TrimSpace(strings.ToLower(modelName))

	// Model name normalization - maps aliases and dated versions to canonical names
	switch normalizedModel {
	case "gpt-4":
		return "gpt-4o"
	case "gpt-3.5-turbo":
		return "gpt-4o-mini"
	case "claude-3-sonnet":
		return "claude-3-5-sonnet-20241022"
	case "haiku", "haiku-4.5", "claude-haiku", "claude-haiku-4.5", "claude-haiku-4-5":
		return "claude-haiku-4.5"
	case "sonnet", "sonnet-4", "claude-sonnet", "claude-sonnet-4":
		return "claude-sonnet-4"
	case "sonnet-4.5", "sonnet-4-5", "claude-sonnet-4.5", "claude-sonnet-4-5":
		return "claude-sonnet-4.5"
	case "sonnet-4.6", "sonnet-4-6", "claude-sonnet-4.6", "claude-sonnet-4-6":
		return "claude-sonnet-4.6"
	case "opus", "opus-4.6", "opus-4-6", "claude-opus", "claude-opus-4.6", "claude-opus-4-6":
		return "claude-opus-4.6"
	default:
		switch {
		case strings.HasPrefix(normalizedModel, "claude-haiku-4-5"):
			return "claude-haiku-4.5"
		case strings.HasPrefix(normalizedModel, "claude-sonnet-4-5"):
			return "claude-sonnet-4.5"
		case strings.HasPrefix(normalizedModel, "claude-sonnet-4-6"):
			return "claude-sonnet-4.6"
		case strings.HasPrefix(normalizedModel, "claude-opus-4-6"):
			return "claude-opus-4.6"
		default:
			return modelName
		}
	}
}
