package modelrouting

import (
	"errors"
	"testing"

	"omnillm/internal/providers/types"
)

type copilotCatalog struct{ *mockProvider }

func (*copilotCatalog) GetID() string { return string(types.ProviderGitHubCopilot) }

func TestCopilotCatalogSpelling(t *testing.T) {
	provider := func(id string, ids ...string) types.Provider {
		models := &types.ModelsResponse{}
		for _, name := range ids {
			models.Data = append(models.Data, types.Model{ID: name, Provider: id})
		}
		return &copilotCatalog{&mockProvider{instanceID: id, models: models}}
	}
	resolve := ProviderResolver([]types.Provider{
		provider("dot", "claude-sonnet-4.6", "claude-opus-5.6", "gpt-4o"),
		provider("both", "claude-sonnet-4.6", "claude-sonnet-4-6"),
		provider("dash", "claude-haiku-4-5"),
	})
	route, err := resolve("claude-sonnet-4-6", "claude-sonnet-4.6", "", NewModelCache())
	if err != nil || route.CopilotModelIDs["dot"] != "claude-sonnet-4.6" || route.CopilotModelIDs["both"] != "claude-sonnet-4-6" {
		t.Fatalf("wrong per-instance IDs: %+v, %v", route, err)
	}
	for _, tc := range []struct{ requested, pin, want string }{
		{"claude-sonnet-4-6", "dot", "claude-sonnet-4.6"},
		{"claude-sonnet-4-6", "both", "claude-sonnet-4-6"},
		{"claude-haiku-4.5", "dash", "claude-haiku-4-5"},
		{"claude-opus-4-7", "dot", ""},
		{"claude-opus-5-6", "both", ""},
		{"claude-sonnet-4-6-preview", "dot", ""},
		{"claude-sonnet-4-6-20261010", "dot", ""},
		{"gpt-4", "dot", ""},
		{"team/claude-sonnet-4-6", "dot", ""},
	} {
		route, err := resolve(tc.requested, NormalizeModelName(tc.requested), tc.pin, NewModelCache())
		if err != nil {
			t.Fatal(err)
		}
		if tc.want == "" {
			if len(route.CandidateProviders) != 0 {
				t.Errorf("unexpected match for %+v", tc)
			}
			continue
		}
		if len(route.CandidateProviders) != 1 || route.CandidateProviders[0].GetInstanceID() != tc.pin || route.SelectedModel.ID != tc.want {
			t.Errorf("%+v: got %+v", tc, route)
		}
	}
}

func TestDegradedCatalogCannotConfirmAbsence(t *testing.T) {
	p := &mockProvider{instanceID: "degraded", models: &types.ModelsResponse{Degraded: true, Data: []types.Model{{ID: "present"}}}}
	resolve := ProviderResolver([]types.Provider{p})
	cache := NewModelCache()
	if route, err := resolve("present", "present", "", cache); err != nil || len(route.CandidateProviders) != 1 {
		t.Fatalf("expected usable fallback: %v, %v", route, err)
	}
	if _, err := resolve("missing", "missing", "", cache); !errors.Is(err, ErrCatalogUnavailable) {
		t.Fatalf("expected discovery error, got %v", err)
	}
}
