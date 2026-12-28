package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"omnillm/internal/commands"
)

func TestMain(m *testing.M) {
	configureRootCommand()
	m.Run()
}

func TestProviderLoginUsesServerEnvironment(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/admin/providers/login" || r.Header.Get("Authorization") != "Bearer synthetic-admin" {
			t.Errorf("unexpected login request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"complete","provider_id":"local-fixture"}`))
	}))
	defer server.Close()
	t.Setenv("OMNILLM_SERVER", server.URL+"///")
	t.Setenv("OMNILLM_API_KEY", "synthetic-admin")
	if got := commands.NewClient(rootCmd).BaseURL; got != server.URL {
		t.Fatalf("refusing to send fixture login to %q, want %q", got, server.URL)
	}
	var output bytes.Buffer
	rootCmd.SetOut(&output)
	rootCmd.SetErr(&output)
	rootCmd.SetArgs([]string{"provider", "login", "--new", "google", "--yes", "--api-key", "synthetic-provider"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "local-fixture") {
		t.Fatalf("missing login response: %s", output.String())
	}
}

func TestRootCommandTreeExecutes(t *testing.T) {
	var output bytes.Buffer
	rootCmd.SetOut(&output)
	rootCmd.SetErr(&output)
	rootCmd.SetArgs([]string{"--help"})

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("execute root command: %v", err)
	}
	for _, command := range []string{"start", "stop", "restart"} {
		if !strings.Contains(output.String(), command) {
			t.Fatalf("root help does not advertise %q:\n%s", command, output.String())
		}
	}

	providerModel, _, err := rootCmd.Find([]string{"provider", "model"})
	if err != nil {
		t.Fatalf("find provider model command: %v", err)
	}
	if providerModel.CommandPath() != "omnillm provider model" {
		t.Fatalf("provider model command path = %q", providerModel.CommandPath())
	}

	legacyModel, _, err := rootCmd.Find([]string{"model"})
	if err != nil {
		t.Fatalf("find legacy model command: %v", err)
	}
	if !legacyModel.Hidden {
		t.Fatal("root model compatibility command must remain hidden")
	}

	output.Reset()
	rootCmd.SetArgs([]string{"model", "--help"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("execute legacy model help: %v", err)
	}
}
