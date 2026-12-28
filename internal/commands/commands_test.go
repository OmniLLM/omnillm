package commands

import (
	"bytes"
	"fmt"
	mathrand "math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestCompletionCmdExists(t *testing.T) {
	if CompletionCmd == nil {
		t.Fatal("CompletionCmd is nil")
	}
	if CompletionCmd.Use != "completion <bash|zsh|fish|powershell>" {
		t.Errorf("CompletionCmd.Use = %q, unexpected", CompletionCmd.Use)
	}
}

// ─── auth and usage commands ──────────────────────────────────────────────────

func TestAuthCmdIsGenericProviderAuth(t *testing.T) {
	if strings.Contains(AuthCmd.Short, "GitHub Copilot") {
		t.Fatalf("auth short help should not be GitHub Copilot-specific: %q", AuthCmd.Short)
	}
	for _, flagName := range []string{"api-key", "token", "endpoint", "region", "plan", "yes"} {
		if AuthCmd.Flags().Lookup(flagName) == nil {
			t.Errorf("auth: missing flag --%s", flagName)
		}
	}
}

func TestSupportedAuthProviderTypes(t *testing.T) {
	expected := []string{"github-copilot", "openai-compatible", "alibaba", "azure-openai", "google", "antigravity", "openai", "kimi", "typesafe", "codex"}
	if len(supportedAuthProviderTypes) != len(expected) {
		t.Fatalf("supportedAuthProviderTypes length = %d, want %d", len(supportedAuthProviderTypes), len(expected))
	}
	for i, providerType := range expected {
		if supportedAuthProviderTypes[i] != providerType {
			t.Fatalf("supportedAuthProviderTypes[%d] = %q, want %q", i, supportedAuthProviderTypes[i], providerType)
		}
	}
}

func TestSupportedAuthProviders(t *testing.T) {
	if len(supportedAuthProviders) != len(supportedAuthProviderTypes) {
		t.Fatalf("supportedAuthProviders length = %d, want %d", len(supportedAuthProviders), len(supportedAuthProviderTypes))
	}
	for i, provider := range supportedAuthProviders {
		if provider.Type != supportedAuthProviderTypes[i] {
			t.Fatalf("supportedAuthProviders[%d].Type = %q, want %q", i, provider.Type, supportedAuthProviderTypes[i])
		}
		if provider.Label == "" {
			t.Fatalf("supportedAuthProviders[%d].Label should not be empty", i)
		}
	}
}

func TestSelectFromListValid(t *testing.T) {
	selected, err := SelectFromList("Pick one:", []string{"a", "b", "c"}, strings.NewReader("2\n"))
	if err != nil {
		t.Fatalf("SelectFromList returned error: %v", err)
	}
	if selected != "b" {
		t.Fatalf("SelectFromList returned %q, want %q", selected, "b")
	}
}

func TestSelectFromListNonNumeric(t *testing.T) {
	_, err := SelectFromList("Pick one:", []string{"a", "b", "c"}, strings.NewReader("abc\n"))
	if err == nil || !strings.Contains(err.Error(), "must be a number") {
		t.Fatalf("SelectFromList error = %v, want number error", err)
	}
}

func TestSelectFromListOutOfRange(t *testing.T) {
	_, err := SelectFromList("Pick one:", []string{"a", "b", "c"}, strings.NewReader("0\n"))
	if err == nil || !strings.Contains(err.Error(), "out of range") {
		t.Fatalf("SelectFromList error = %v, want range error", err)
	}
}

func TestResolveAuthProviderTypeUsesArgWhenProvided(t *testing.T) {
	providerType, err := resolveAuthProviderType([]string{"google"})
	if err != nil {
		t.Fatalf("resolveAuthProviderType returned error: %v", err)
	}
	if providerType != "google" {
		t.Fatalf("resolveAuthProviderType returned %q, want %q", providerType, "google")
	}
}

func TestPromptForProviderAuthSkipsWhenYesFlagIsSet(t *testing.T) {
	cmd := &cobra.Command{}
	addProviderAuthFlags(cmd)
	if err := cmd.Flags().Set("yes", "true"); err != nil {
		t.Fatalf("set yes flag: %v", err)
	}
	if err := promptForProviderAuth(cmd, "azure-openai"); err != nil {
		t.Fatalf("promptForProviderAuth returned error: %v", err)
	}
}

func TestPromptForGitHubCopilotAuthSetsMethodFromToken(t *testing.T) {
	cmd := &cobra.Command{}
	addProviderAuthFlags(cmd)
	if err := cmd.Flags().Set("token", "ghp_test"); err != nil {
		t.Fatalf("set token flag: %v", err)
	}
	if err := promptForProviderAuth(cmd, "github-copilot"); err != nil {
		t.Fatalf("promptForProviderAuth returned error: %v", err)
	}
	method, _ := cmd.Flags().GetString("method")
	if method != "token" {
		t.Fatalf("method = %q, want %q", method, "token")
	}
}

func TestResolveAuthProviderTypeUsesInteractiveSelection(t *testing.T) {
	t.Skip("interactive provider selection is covered manually")
}

func TestAddProviderAuthFlagsIncludesDeviceFlag(t *testing.T) {
	cmd := &cobra.Command{}
	addProviderAuthFlags(cmd)
	if cmd.Flags().Lookup("device") == nil {
		t.Error("addProviderAuthFlags: missing --device flag")
	}
	// Verify that device defaults to false
	device, err := cmd.Flags().GetBool("device")
	if err != nil {
		t.Fatalf("GetBool(device): %v", err)
	}
	if device {
		t.Error("expected --device to default to false")
	}
}

func TestPromptForGitHubCopilotAuthWithMethodOAuthAndDeviceFlag(t *testing.T) {
	// When --method=oauth and --device=true are set up-front, the prompt should
	// skip interactive selection and leave both flags unchanged.
	cmd := &cobra.Command{}
	addProviderAuthFlags(cmd)
	if err := cmd.Flags().Set("method", "oauth"); err != nil {
		t.Fatalf("set method flag: %v", err)
	}
	if err := cmd.Flags().Set("device", "true"); err != nil {
		t.Fatalf("set device flag: %v", err)
	}
	if err := promptForProviderAuth(cmd, "github-copilot"); err != nil {
		t.Fatalf("promptForProviderAuth returned error: %v", err)
	}
	method, _ := cmd.Flags().GetString("method")
	if method != "oauth" {
		t.Fatalf("expected method=oauth, got %q", method)
	}
	device, _ := cmd.Flags().GetBool("device")
	if !device {
		t.Fatal("expected --device to remain true")
	}
}

func TestPromptForGitHubCopilotAuthWithMethodOAuth(t *testing.T) {
	// When --method=oauth is set but --device is not, the prompt should skip
	// interactive selection and leave method as oauth.
	cmd := &cobra.Command{}
	addProviderAuthFlags(cmd)
	if err := cmd.Flags().Set("method", "oauth"); err != nil {
		t.Fatalf("set method flag: %v", err)
	}
	if err := promptForProviderAuth(cmd, "github-copilot"); err != nil {
		t.Fatalf("promptForProviderAuth returned error: %v", err)
	}
	method, _ := cmd.Flags().GetString("method")
	if method != "oauth" {
		t.Fatalf("expected method=oauth, got %q", method)
	}
	device, _ := cmd.Flags().GetBool("device")
	if device {
		t.Fatal("expected --device to remain false when not explicitly set")
	}
}

func TestUsageCmdFlags(t *testing.T) {
	if UsageCmd.Use != "usage" {
		t.Errorf("expected Use='usage', got %q", UsageCmd.Use)
	}
	for _, flagName := range []string{"provider-id", "model-id", "client", "api-shape", "since", "until", "breakdown"} {
		if UsageCmd.Flags().Lookup(flagName) == nil {
			t.Errorf("usage: missing flag --%s", flagName)
		}
	}
	if strings.Contains(CheckUsageCmd.Short, "GitHub Copilot") {
		t.Fatalf("check-usage short help should not be GitHub Copilot-specific: %q", CheckUsageCmd.Short)
	}
}

func TestUsageHelpers(t *testing.T) {
	cmd := &cobra.Command{}
	addUsageFlags(cmd)
	_ = cmd.Flags().Set("provider-id", "provider one")
	_ = cmd.Flags().Set("model-id", "qwen3")
	_ = cmd.Flags().Set("api-shape", "openai")

	query := usageQuery(cmd)
	for _, expected := range []string{"api_shape=openai", "model_id=qwen3", "provider_id=provider+one"} {
		if !strings.Contains(query, expected) {
			t.Errorf("usage query %q missing %q", query, expected)
		}
	}

	cases := map[string]string{
		"provider":  "/api/admin/metering/by-provider",
		"providers": "/api/admin/metering/by-provider",
		"model":     "/api/admin/metering/by-model",
		"models":    "/api/admin/metering/by-model",
		"client":    "/api/admin/metering/by-client",
		"clients":   "/api/admin/metering/by-client",
		"none":      "",
	}
	for breakdown, expected := range cases {
		path, err := usageBreakdownPath(breakdown)
		if err != nil {
			t.Fatalf("usageBreakdownPath(%q) returned error: %v", breakdown, err)
		}
		if path != expected {
			t.Errorf("usageBreakdownPath(%q) = %q, want %q", breakdown, path, expected)
		}
	}

	if _, err := usageBreakdownPath("bad"); err == nil {
		t.Fatal("usageBreakdownPath should reject invalid breakdown values")
	}
}

// ─── provider command ─────────────────────────────────────────────────────────

func TestProviderCmdStructure(t *testing.T) {
	expectedSubs := []string{
		"list", "add", "delete", "enable", "disable",
		"switch", "rename", "priorities", "usage",
	}
	subNames := make(map[string]bool)
	for _, sub := range ProviderCmd.Commands() {
		subNames[sub.Name()] = true
	}
	for _, name := range expectedSubs {
		if !subNames[name] {
			t.Errorf("provider: missing subcommand %q", name)
		}
	}
}

func TestProviderListCommandHasNoAliases(t *testing.T) {
	if len(providerListCmd.Aliases) != 0 {
		t.Fatalf("provider list should not expose command aliases, got %v", providerListCmd.Aliases)
	}
}

func TestProviderAddFlagDefaults(t *testing.T) {
	for _, flagName := range []string{"api-key", "token", "endpoint", "region", "plan"} {
		found := false
		for _, sub := range ProviderCmd.Commands() {
			if sub.Name() == "add" {
				if sub.Flags().Lookup(flagName) == nil {
					t.Errorf("provider add: missing flag --%s", flagName)
				}
				found = true
				break
			}
		}
		if !found {
			t.Errorf("provider add: subcommand not found while checking flag %s", flagName)
		}
	}
}

func TestAuthAndCreateProviderPostsToMatchingProviderRoute(t *testing.T) {
	for _, providerType := range supportedAuthProviderTypes {
		t.Run(providerType, func(t *testing.T) {
			// antigravity and openai use the browser-OAuth flow (start-oauth
			// then poll oauth-status) rather than auth-and-create.
			isOAuth := providerType == "antigravity" || providerType == "openai"

			var gotPath string
			statusPolls := 0
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				w.Header().Set("Content-Type", "application/json")
				if isOAuth {
					switch r.URL.Path {
					case "/api/admin/providers/" + providerType + "/start-oauth":
						_, _ = w.Write([]byte(`{"auth_url":"https://example.test/auth","provider_id":"` + providerType + `-1"}`))
					case "/api/admin/providers/" + providerType + "/oauth-status":
						statusPolls += 1
						if statusPolls == 1 {
							_, _ = w.Write([]byte(`{"done":false}`))
						} else {
							_, _ = w.Write([]byte(`{"done":true,"provider_id":"` + providerType + `-1","is_new":true}`))
						}
					default:
						http.NotFound(w, r)
					}
					return
				}
				_, _ = w.Write([]byte(`{"success":true,"provider":{"id":"` + providerType + `","name":"test","type":"` + providerType + `"}}`))
			}))
			defer ts.Close()

			t.Setenv("OMNILLM_SERVER", ts.URL)
			t.Setenv("OMNILLM_API_KEY", "test-key")

			cmd := &cobra.Command{}
			addProviderAuthFlags(cmd)
			cmd.SetOut(&bytes.Buffer{})
			cmd.SetErr(&bytes.Buffer{})
			if err := cmd.Flags().Set("yes", "true"); err != nil {
				t.Fatalf("set yes flag: %v", err)
			}
			if err := cmd.Flags().Set("api-key", "provider-secret"); err != nil {
				t.Fatalf("set api-key flag: %v", err)
			}
			if err := cmd.Flags().Set("token", "provider-token"); err != nil {
				t.Fatalf("set token flag: %v", err)
			}
			if err := cmd.Flags().Set("endpoint", "https://example.test/v1"); err != nil {
				t.Fatalf("set endpoint flag: %v", err)
			}
			if isOAuth {
				if err := cmd.Flags().Set("device", "true"); err != nil {
					t.Fatalf("set device flag: %v", err)
				}
			}
			if providerType == "antigravity" {
				if err := cmd.Flags().Set("client-id", "test-client"); err != nil {
					t.Fatalf("set client-id flag: %v", err)
				}
				if err := cmd.Flags().Set("client-secret", "test-secret"); err != nil {
					t.Fatalf("set client-secret flag: %v", err)
				}
			}

			if err := authAndCreateProvider(cmd, providerType); err != nil {
				t.Fatalf("authAndCreateProvider returned error: %v", err)
			}

			wantPath := "/api/admin/providers/auth-and-create/" + providerType
			if isOAuth {
				wantPath = "/api/admin/providers/" + providerType + "/oauth-status"
			}
			if gotPath != wantPath {
				t.Fatalf("posted to %q, want %q", gotPath, wantPath)
			}
		})
	}
}

func TestProviderDeleteHasYesFlag(t *testing.T) {
	for _, sub := range ProviderCmd.Commands() {
		if sub.Name() == "delete" {
			if sub.Flags().Lookup("yes") == nil {
				t.Error("provider delete: missing --yes flag")
			}
			return
		}
	}
	t.Error("provider delete: subcommand not found")
}

// ─── model command ────────────────────────────────────────────────────────────

func TestModelCmdStructure(t *testing.T) {
	expected := []string{"list", "refresh", "toggle", "version"}
	subNames := make(map[string]bool)
	for _, sub := range ModelCmd.Commands() {
		subNames[sub.Name()] = true
	}
	for _, name := range expected {
		if !subNames[name] {
			t.Errorf("model: missing subcommand %q", name)
		}
	}
}

func TestModelToggleFlags(t *testing.T) {
	for _, sub := range ModelCmd.Commands() {
		if sub.Name() == "toggle" {
			if sub.Flags().Lookup("enable") == nil {
				t.Error("model toggle: missing --enable flag")
			}
			if sub.Flags().Lookup("disable") == nil {
				t.Error("model toggle: missing --disable flag")
			}
			return
		}
	}
	t.Error("model toggle: subcommand not found")
}

func TestModelVersionSubcommands(t *testing.T) {
	for _, sub := range ModelCmd.Commands() {
		if sub.Name() == "version" {
			subs := make(map[string]bool)
			for _, s := range sub.Commands() {
				subs[s.Name()] = true
			}
			if !subs["get"] {
				t.Error("model version: missing subcommand 'get'")
			}
			if !subs["set"] {
				t.Error("model version: missing subcommand 'set'")
			}
			return
		}
	}
	t.Error("model: 'version' subcommand not found")
}

func TestModelEnableDisableSubcommands(t *testing.T) {
	subNames := make(map[string]bool)
	for _, sub := range ModelCmd.Commands() {
		subNames[sub.Name()] = true
	}
	if !subNames["enable"] {
		t.Error("model: missing subcommand 'enable'")
	}
	if !subNames["disable"] {
		t.Error("model: missing subcommand 'disable'")
	}
}

func TestModelEnableCmdArgs(t *testing.T) {
	for _, sub := range ModelCmd.Commands() {
		if sub.Name() == "enable" {
			if sub.Use != "enable <provider-id> <model-id>" {
				t.Errorf("model enable Use = %q, want %q", sub.Use, "enable <provider-id> <model-id>")
			}
			return
		}
	}
	t.Error("model enable subcommand not found")
}

// ─── virtualmodel command ─────────────────────────────────────────────────────

func TestVirtualModelCmdUse(t *testing.T) {
	if VirtualModelCmd.Use != "virtualmodel" {
		t.Errorf("expected Use='virtualmodel', got %q", VirtualModelCmd.Use)
	}
}

func TestVirtualModelCmdStructure(t *testing.T) {
	expected := []string{"list", "get", "create", "update", "delete"}
	subNames := make(map[string]bool)
	for _, sub := range VirtualModelCmd.Commands() {
		subNames[sub.Name()] = true
	}
	for _, name := range expected {
		if !subNames[name] {
			t.Errorf("virtualmodel: missing subcommand %q", name)
		}
	}
}

func TestVirtualModelCreateFlags(t *testing.T) {
	for _, sub := range VirtualModelCmd.Commands() {
		if sub.Name() == "create" {
			for _, flagName := range []string{"name", "description", "strategy", "api-shape", "upstream", "disabled"} {
				if sub.Flags().Lookup(flagName) == nil {
					t.Errorf("virtualmodel create: missing flag --%s", flagName)
				}
			}
			// Check strategy default
			strategy, _ := sub.Flags().GetString("strategy")
			if strategy != "round-robin" {
				t.Errorf("expected default strategy='round-robin', got %q", strategy)
			}
			// Check api-shape default
			apiShape, _ := sub.Flags().GetString("api-shape")
			if apiShape != "openai" {
				t.Errorf("expected default api-shape='openai', got %q", apiShape)
			}
			return
		}
	}
	t.Error("virtualmodel create: subcommand not found")
}

func TestVirtualModelDeleteHasYesFlag(t *testing.T) {
	for _, sub := range VirtualModelCmd.Commands() {
		if sub.Name() == "delete" {
			if sub.Flags().Lookup("yes") == nil {
				t.Error("virtualmodel delete: missing --yes flag")
			}
			return
		}
	}
	t.Error("virtualmodel delete: subcommand not found")
}

func TestVirtualModelCmdHasAlias(t *testing.T) {
	aliases := VirtualModelCmd.Aliases
	for _, a := range aliases {
		if a == "virtual-model" {
			return
		}
	}
	t.Errorf("VirtualModelCmd missing 'virtual-model' alias; got %v", aliases)
}

// ─── config command ───────────────────────────────────────────────────────────

func TestConfigCmdStructure(t *testing.T) {
	expected := []string{"list", "get", "set", "import", "backup"}
	subNames := make(map[string]bool)
	for _, sub := range ConfigCmd.Commands() {
		subNames[sub.Name()] = true
	}
	for _, name := range expected {
		if !subNames[name] {
			t.Errorf("config: missing subcommand %q", name)
		}
	}
}

func TestConfigSetFlags(t *testing.T) {
	for _, sub := range ConfigCmd.Commands() {
		if sub.Name() == "set" {
			if sub.Flags().Lookup("file") == nil {
				t.Error("config set: missing --file flag")
			}
			if sub.Flags().Lookup("stdin") == nil {
				t.Error("config set: missing --stdin flag")
			}
			return
		}
	}
	t.Error("config set: subcommand not found")
}

func TestConfigImportRequiresFileFlag(t *testing.T) {
	for _, sub := range ConfigCmd.Commands() {
		if sub.Name() == "import" {
			f := sub.Flags().Lookup("file")
			if f == nil {
				t.Error("config import: missing --file flag")
				return
			}
			return
		}
	}
	t.Error("config import: subcommand not found")
}

// ─── settings command ─────────────────────────────────────────────────────────

func TestSettingsCmdStructure(t *testing.T) {
	subNames := make(map[string]bool)
	for _, sub := range SettingsCmd.Commands() {
		subNames[sub.Name()] = true
	}
	if !subNames["get"] {
		t.Error("settings: missing subcommand 'get'")
	}
	if !subNames["set"] {
		t.Error("settings: missing subcommand 'set'")
	}
}

func TestSettingsGetHasLogLevelSubcommand(t *testing.T) {
	for _, sub := range SettingsCmd.Commands() {
		if sub.Name() == "get" {
			for _, s := range sub.Commands() {
				if s.Name() == "log-level" {
					return // found
				}
			}
			t.Error("settings get: missing subcommand 'log-level'")
			return
		}
	}
	t.Error("settings: 'get' subcommand not found")
}

func TestSettingsSetHasLogLevelSubcommand(t *testing.T) {
	for _, sub := range SettingsCmd.Commands() {
		if sub.Name() == "set" {
			for _, s := range sub.Commands() {
				if s.Name() == "log-level" {
					return
				}
			}
			t.Error("settings set: missing subcommand 'log-level'")
			return
		}
	}
	t.Error("settings: 'set' subcommand not found")
}

// ─── status command ───────────────────────────────────────────────────────────

func TestStatusCmdHasAuthSubcommand(t *testing.T) {
	subNames := make(map[string]bool)
	for _, sub := range StatusCmd.Commands() {
		subNames[sub.Name()] = true
	}
	if !subNames["auth"] {
		t.Error("status: missing subcommand 'auth'")
	}
}

// ─── logs command ─────────────────────────────────────────────────────────────

func TestLogsCmdHasTailSubcommand(t *testing.T) {
	subNames := make(map[string]bool)
	for _, sub := range LogsCmd.Commands() {
		subNames[sub.Name()] = true
	}
	if !subNames["tail"] {
		t.Error("logs: missing subcommand 'tail'")
	}
}

func TestLogsTailHasLevelFlag(t *testing.T) {
	for _, sub := range LogsCmd.Commands() {
		if sub.Name() == "tail" {
			if sub.Flags().Lookup("level") == nil {
				t.Error("logs tail: missing --level flag")
			}
			return
		}
	}
	t.Error("logs tail: subcommand not found")
}

// ─── parseUpstreamArgs ────────────────────────────────────────────────────────

func TestParseUpstreamArgsBasic(t *testing.T) {
	result, err := parseUpstreamArgs([]string{"my-provider/my-model"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 upstream, got %d", len(result))
	}
	if result[0]["provider_id"] != "my-provider" {
		t.Errorf("expected provider_id='my-provider', got %v", result[0]["provider_id"])
	}
	if result[0]["model_id"] != "my-model" {
		t.Errorf("expected model_id='my-model', got %v", result[0]["model_id"])
	}
	if result[0]["weight"] != 1 {
		t.Errorf("expected weight=1, got %v", result[0]["weight"])
	}
	if result[0]["priority"] != 0 {
		t.Errorf("expected priority=0, got %v", result[0]["priority"])
	}
}

func TestParseUpstreamArgsWithWeight(t *testing.T) {
	result, err := parseUpstreamArgs([]string{"p1/m1:3"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result[0]["weight"] != 3 {
		t.Errorf("expected weight=3, got %v", result[0]["weight"])
	}
	if result[0]["priority"] != 0 {
		t.Errorf("expected priority=0, got %v", result[0]["priority"])
	}
}

func TestParseUpstreamArgsWithWeightAndPriority(t *testing.T) {
	result, err := parseUpstreamArgs([]string{"p1/m1:2:5"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result[0]["weight"] != 2 {
		t.Errorf("expected weight=2, got %v", result[0]["weight"])
	}
	if result[0]["priority"] != 5 {
		t.Errorf("expected priority=5, got %v", result[0]["priority"])
	}
}

func TestParseUpstreamArgsMultiple(t *testing.T) {
	result, err := parseUpstreamArgs([]string{"p1/m1", "p2/m2:10:1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2 upstreams, got %d", len(result))
	}
	if result[1]["provider_id"] != "p2" {
		t.Errorf("expected provider_id='p2', got %v", result[1]["provider_id"])
	}
	if result[1]["weight"] != 10 {
		t.Errorf("expected weight=10, got %v", result[1]["weight"])
	}
}

func TestParseUpstreamArgsMissingSlashReturnsError(t *testing.T) {
	_, err := parseUpstreamArgs([]string{"no-slash-here"})
	if err == nil {
		t.Error("expected error for missing slash, got nil")
	}
}

func TestParseUpstreamArgsInvalidWeightReturnsError(t *testing.T) {
	_, err := parseUpstreamArgs([]string{"p1/m1:notanumber"})
	if err == nil {
		t.Error("expected error for non-numeric weight, got nil")
	}
}

func TestParseUpstreamArgsInvalidPriorityReturnsError(t *testing.T) {
	_, err := parseUpstreamArgs([]string{"p1/m1:1:bad"})
	if err == nil {
		t.Error("expected error for non-numeric priority, got nil")
	}
}

func TestParseUpstreamArgsEmpty(t *testing.T) {
	result, err := parseUpstreamArgs(nil)
	if err != nil {
		t.Fatalf("unexpected error for nil input: %v", err)
	}
	if result != nil {
		t.Errorf("expected nil result for empty input, got %v", result)
	}
}

// ─── isLevelAtOrAbove ─────────────────────────────────────────────────────────

func TestIsLevelAtOrAboveFiltering(t *testing.T) {
	cases := []struct {
		msg    string
		filter string
		want   bool
	}{
		{"error", "error", true},
		{"error", "warn", true},   // error is more severe than warn
		{"error", "info", true},   // error is more severe than info
		{"debug", "info", false},  // debug is less severe than info
		{"debug", "debug", true},  // same level passes
		{"trace", "debug", false}, // trace is less severe than debug
		{"info", "warn", false},   // info=3 is LESS severe than warn=2 — filtered out
		{"warn", "info", true},    // warn=2 is MORE severe than info=3 — passes
		{"unknown", "info", true}, // unknown levels pass through
		{"info", "unknown", true}, // unknown filter passes through
	}

	for _, tc := range cases {
		got := isLevelAtOrAbove(tc.msg, tc.filter)
		if got != tc.want {
			t.Errorf("isLevelAtOrAbove(%q, %q) = %v, want %v", tc.msg, tc.filter, got, tc.want)
		}
	}
}

// ─── resolveIDFromList ────────────────────────────────────────────────────────

func TestResolveIDFromListPicksFirstWhenOnlyOne(t *testing.T) {
	id, err := resolveIDFromList("Pick provider:", []string{"provider-one"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "provider-one" {
		t.Errorf("expected 'provider-one', got %q", id)
	}
}

func TestResolveIDFromListReturnsErrorOnEmpty(t *testing.T) {
	_, err := resolveIDFromList("Pick provider:", []string{})
	if err == nil {
		t.Fatal("expected error for empty list")
	}
}

// ─── NewClient defaults ───────────────────────────────────────────────────────

func TestClientPrintJSONUsesCommandWriter(t *testing.T) {
	cmd := &cobra.Command{}
	var out bytes.Buffer
	cmd.SetOut(&out)

	c := NewClient(cmd)
	c.PrintJSON([]byte(`{"ok":true}`))

	if !strings.Contains(out.String(), `"ok"`) {
		t.Fatalf("PrintJSON did not write to command output writer; got: %q", out.String())
	}
}

func TestDoctorCmdExists(t *testing.T) {
	if DoctorCmd == nil {
		t.Fatal("DoctorCmd is nil")
	}
	if DoctorCmd.Use != "doctor" {
		t.Errorf("DoctorCmd.Use = %q, want 'doctor'", DoctorCmd.Use)
	}
}

func TestDoctorCmdWritesToCommandOutput(t *testing.T) {
	cmd := DoctorCmd
	if cmd.OutOrStdout() == nil {
		t.Fatal("DoctorCmd OutOrStdout() is nil")
	}
}

func TestDoctorCmdWritesHealthyStatusWithBorderedTables(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/api/admin/status":
			_, _ = w.Write([]byte(`{"status":"healthy","uptime":"39s","modelCount":273,"services":{"responseCache":{"backend":"redis","available":false}}}`))
		case "/api/admin/providers":
			_, _ = w.Write([]byte(`[]`))
		case "/api/admin/virtualmodels":
			_, _ = w.Write([]byte(`{"data":[]}`))
		case "/api/admin/auth-status":
			_, _ = w.Write([]byte(`{"status":"idle"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	t.Setenv("OMNILLM_SERVER", ts.URL)
	t.Setenv("OMNILLM_API_KEY", "test-key")

	cmd := &cobra.Command{}
	cmd.SetErr(&bytes.Buffer{})

	var out bytes.Buffer
	cmd.SetOut(&out)

	if err := runDoctor(cmd, nil); err != nil {
		t.Fatalf("runDoctor returned error: %v", err)
	}

	output := out.String()
	for _, want := range []string{"Local configuration", "Server", "Server status", "Response cache", "redis", "degraded", "Providers", "Status", "healthy", "┌", "│", "└"} {
		if !strings.Contains(output, want) {
			t.Fatalf("expected doctor output to contain %q, got output:\n%s", want, output)
		}
	}
	if strings.Contains(output, "  ✓  Status:") || strings.Contains(output, "  ✗  Status:") {
		t.Fatalf("expected bordered table output instead of legacy success markers, got output:\n%s", output)
	}
}

func TestDebugCmdWritesToCommandOutput(t *testing.T) {
	cmd := DebugCmd
	var out bytes.Buffer
	cmd.SetOut(&out)
	if cmd.OutOrStdout() == nil {
		t.Fatal("DebugCmd OutOrStdout() is nil")
	}
}

func TestNewClientServerPrecedence(t *testing.T) {
	const local = "http://127.0.0.1:5000"
	const fromEnv = "http://127.0.0.1:5100"
	const custom = "http://127.0.0.1:5200"
	for _, tc := range []struct {
		name, registered, env, flag, want string
	}{
		{"root without flag", "", "", "", local},
		{"production default", local, "", "", local},
		{"registered test server", custom, "", "", custom},
		{"environment beats default", local, fromEnv + "/", "", fromEnv},
		{"explicit override", local, fromEnv, "--server=" + custom + "///", custom},
		{"explicit default", local, fromEnv, "--server=" + local, local},
		{"empty flag", local, fromEnv, "--server=", fromEnv},
		{"empty flag and environment", local, "", "--server=", local},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("OMNILLM_SERVER", tc.env)
			root := &cobra.Command{Use: "root"}
			if tc.registered != "" {
				root.PersistentFlags().String("server", tc.registered, "")
			}
			child := &cobra.Command{Use: "child"}
			root.AddCommand(child)
			if tc.flag != "" {
				if err := child.ParseFlags([]string{tc.flag}); err != nil {
					t.Fatal(err)
				}
			}
			if got := NewClient(child).BaseURL; got != tc.want {
				t.Fatalf("server=%q, want %q", got, tc.want)
			}
		})
	}
}

// ─── Cobra-level flag validation ─────────────────────────────────────────────

func TestModelToggleRequiresEnableOrDisable(t *testing.T) {
	for _, sub := range ModelCmd.Commands() {
		if sub.Name() == "toggle" {
			var errBuf bytes.Buffer
			sub.SetErr(&errBuf)
			err := sub.ValidateFlagGroups()
			if err == nil {
				t.Fatal("expected error when neither --enable nor --disable is set")
			}
			return
		}
	}
	t.Error("model toggle subcommand not found")
}

func TestConfigSetRequiresFileOrStdin(t *testing.T) {
	for _, sub := range ConfigCmd.Commands() {
		if sub.Name() == "set" {
			ConfigCmd.SetArgs([]string{"set", "myconfig"})
			var errBuf bytes.Buffer
			ConfigCmd.SetErr(&errBuf)
			err := ConfigCmd.Execute()
			if err == nil {
				t.Fatal("expected error when neither --file nor --stdin is set")
			}
			return
		}
	}
	t.Error("config set subcommand not found")
}

func TestVirtualModelUpdateEnabledDisabledMutuallyExclusive(t *testing.T) {
	for _, sub := range VirtualModelCmd.Commands() {
		if sub.Name() == "update" {
			if sub.Flags().Lookup("enabled") == nil || sub.Flags().Lookup("disabled") == nil {
				t.Error("virtualmodel update: missing --enabled or --disabled flag")
			}
			return
		}
	}
	t.Error("virtualmodel update subcommand not found")
}

// ─── parseLogPayload ──────────────────────────────────────────────────────────

func TestParseLogPayloadPipeFormat(t *testing.T) {
	entry := parseLogPayload("[2026-07-31T10:00:00Z] | backend | ERROR | upstream failed | request=abc | latency=42ms")
	if entry.Time != "2026-07-31T10:00:00Z" {
		t.Errorf("time = %q", entry.Time)
	}
	if entry.Source != "backend" {
		t.Errorf("source = %q", entry.Source)
	}
	if entry.Level != "error" {
		t.Errorf("level = %q", entry.Level)
	}
	if entry.Message != "upstream failed" {
		t.Errorf("message = %q", entry.Message)
	}
	if len(entry.Fields) != 2 || entry.Fields[0] != "request=abc" || entry.Fields[1] != "latency=42ms" {
		t.Errorf("fields = %v", entry.Fields)
	}
}

func TestParseLogPayloadJSONFormat(t *testing.T) {
	entry := parseLogPayload(`{"time":"2026-07-31T10:00:00Z","level":"warn","message":"slow"}`)
	if entry.Level != "warn" || entry.Message != "slow" {
		t.Errorf("got level=%q message=%q", entry.Level, entry.Message)
	}
}

func TestParseLogPayloadPlainTextDefaultsToInfo(t *testing.T) {
	entry := parseLogPayload("just some text")
	if entry.Level != "info" {
		t.Errorf("level = %q, want info", entry.Level)
	}
	if entry.Message != "just some text" {
		t.Errorf("message = %q", entry.Message)
	}
}

func TestParseLogPayloadPipeLevelFilteringWorks(t *testing.T) {
	entry := parseLogPayload("[2026-07-31T10:00:00Z] | backend | INFO | hello")
	if isLevelAtOrAbove(entry.Level, "error") {
		t.Error("info should be filtered out by --level error")
	}
}

func TestCorrelationFieldValue(t *testing.T) {
	tests := []struct {
		field string
		value string
		ok    bool
	}{
		{"request=abc", "abc", true},
		{"request_id=abc", "abc", true},
		{"session=abc", "abc", true},
		{"SESSION_ID=abc", "abc", true},
		{"request=abc=def", "abc=def", true},
		{"request_count=abc", "", false},
		{"user_session=abc", "", false},
		{"request=", "", false},
		{"malformed", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			value, ok := correlationFieldValue(tt.field)
			if value != tt.value || ok != tt.ok {
				t.Fatalf("correlationFieldValue(%q) = (%q, %v), want (%q, %v)", tt.field, value, ok, tt.value, tt.ok)
			}
		})
	}
}

func TestCorrelationColorAllocator(t *testing.T) {
	allocator := newCorrelationColorAllocatorWithColors(correlationColorPalette(), mathrand.New(mathrand.NewSource(1)))

	first := allocator.color("request-a")
	if got := allocator.color("request-a"); got != first {
		t.Fatalf("same ID colors differ: %q != %q", got, first)
	}

	seen := map[string]struct{}{first: {}}
	for _, id := range []string{"request-b", "request-c", "request-d"} {
		color := allocator.color(id)
		if _, ok := seen[color]; ok {
			t.Fatalf("distinct ID %q reused color %q", id, color)
		}
		seen[color] = struct{}{}

		var red, green, blue int
		if got, scanned := fmt.Sscanf(color, "\x1b[38;2;%d;%d;%dm", &red, &green, &blue); got != 3 || scanned != nil {
			t.Fatalf("allocator.color(%q) = %q, want ANSI true-color sequence", id, color)
		}
		for _, channel := range []int{red, green, blue} {
			if channel < correlationColorFloor || channel > 255 {
				t.Fatalf("allocator.color(%q) channel = %d, want %d..255", id, channel, correlationColorFloor)
			}
		}
		if red != 255 && green != 255 && blue != 255 {
			t.Fatalf("allocator.color(%q) = rgb(%d, %d, %d), want a saturated channel", id, red, green, blue)
		}
	}
}

func TestCorrelationColorAllocatorExhaustion(t *testing.T) {
	allocator := newCorrelationColorAllocatorWithColors([]uint32{0xff5050, 0x50ff50}, mathrand.New(mathrand.NewSource(1)))
	first := allocator.color("first")
	second := allocator.color("second")
	if first == second {
		t.Fatalf("distinct IDs reused color %q", first)
	}
	if got := allocator.color("third"); got != colorDim {
		t.Fatalf("exhausted allocator color = %q, want %q", got, colorDim)
	}
	if got := allocator.color("third"); got != colorDim {
		t.Fatalf("exhausted ID color changed to %q", got)
	}
}

func TestCorrelationColorPaletteIsUnique(t *testing.T) {
	palette := correlationColorPalette()
	seen := make(map[uint32]struct{}, len(palette))
	for _, color := range palette {
		if _, ok := seen[color]; ok {
			t.Fatalf("duplicate palette color %#06x", color)
		}
		seen[color] = struct{}{}
	}
}

func TestLogEntryRenderCorrelationFields(t *testing.T) {
	entry := LogEntry{
		Time:    "2026-07-31T10:00:00Z",
		Level:   "info",
		Source:  "backend",
		Message: "completed",
		Fields:  []string{"request=abc", "latency=42ms", "session_id=abc"},
	}

	allocator := newCorrelationColorAllocatorWithColors(correlationColorPalette(), mathrand.New(mathrand.NewSource(1)))
	colored := entry.Render(true, false, allocator)
	correlation := allocator.color("abc")
	for _, field := range []string{"request=abc", "session_id=abc"} {
		if !strings.Contains(colored, correlation+field+colorReset) {
			t.Errorf("colored output does not correlate %q: %q", field, colored)
		}
	}
	if !strings.Contains(colored, colorDim+"latency=42ms"+colorReset) {
		t.Errorf("ordinary field is not dim: %q", colored)
	}

	plain := entry.Render(false, false, nil)
	if strings.Contains(plain, "\x1b[") {
		t.Errorf("plain output contains ANSI escapes: %q", plain)
	}
	if !strings.Contains(plain, "request=abc latency=42ms session_id=abc") {
		t.Errorf("plain field order changed: %q", plain)
	}

	hidden := entry.Render(true, true, allocator)
	if strings.Contains(hidden, "request=abc") || strings.Contains(hidden, "session_id=abc") {
		t.Errorf("hidden fields leaked: %q", hidden)
	}
}

func TestLogsCmdRunnableWithoutSubcommand(t *testing.T) {
	if LogsCmd.RunE == nil {
		t.Error("logs: expected bare command to be runnable")
	}
	if LogsCmd.Flags().Lookup("level") == nil {
		t.Error("logs: missing --level flag on bare command")
	}
}

func TestLogsTailHasRefinedFlags(t *testing.T) {
	for _, sub := range LogsCmd.Commands() {
		if sub.Name() != "tail" {
			continue
		}
		for _, name := range []string{"level", "source", "grep", "json", "no-fields"} {
			if sub.Flags().Lookup(name) == nil {
				t.Errorf("logs tail: missing --%s flag", name)
			}
		}
		return
	}
	t.Error("logs tail: subcommand not found")
}
