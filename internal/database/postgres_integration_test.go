package database

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestInvalidPostgresDoesNotFallBackToSQLite(t *testing.T) {
	t.Setenv(PostgresURLEnv, "invalid://sensitive-sentinel")
	dir := t.TempDir()
	err := InitializeDatabase(dir)
	if err == nil || strings.Contains(err.Error(), "sensitive-sentinel") {
		t.Fatal("expected a redacted database configuration error")
	}
	if _, err := os.Stat(filepath.Join(dir, "database.sqlite")); !os.IsNotExist(err) {
		t.Fatal("explicit PostgreSQL configuration must not fall back to SQLite")
	}
}

func TestPostgresImportAndRuntimeStores(t *testing.T) {
	postgresURL := os.Getenv("OMNILLM_TEST_POSTGRES_URL")
	if postgresURL == "" {
		t.Skip("OMNILLM_TEST_POSTGRES_URL is not set")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	server, err := openPostgres(postgresURL)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	schema := "omnillm_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := server.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := server.Exec(`DROP SCHEMA ` + schema + ` CASCADE`); err != nil {
			t.Error(err)
		}
	}()
	targetURL, err := url.Parse(postgresURL)
	if err != nil {
		t.Fatal("invalid PostgreSQL test URL")
	}
	params := targetURL.Query()
	params.Set("search_path", schema)
	targetURL.RawQuery = params.Encode()
	uri := targetURL.String()
	target, err := openPostgres(uri)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	if err := initializePostgres(target); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	source, err := openSQLite(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	const providerCredential = `{"access_token":"synthetic-provider","refresh_token":"synthetic-refresh"}`
	for _, query := range []string{
		`INSERT INTO config (key, value) VALUES ('response_cache.enabled', 'true')`,
		`INSERT INTO provider_instances (instance_id, provider_id, name) VALUES ('p', 'test', 'Provider')`,
		`INSERT INTO tokens (instance_id, token_data) VALUES ('p', '` + providerCredential + `')`,
		`INSERT INTO access_tokens (id, name, token_hash, prefix, token_plaintext, expires_at) VALUES ('t', 'Token', 'test-hash', 'prefix', 'synthetic-key', '2099-01-01T00:00:00Z')`,
		`INSERT INTO virtual_models (virtual_model_id, name) VALUES ('v', 'Virtual')`,
		`INSERT INTO virtual_model_upstreams (id, virtual_model_id, provider_id, model_id) VALUES (4, 'v', 'p', 'model')`,
		`INSERT INTO request_logs (id, request_id, input_tokens, output_tokens) VALUES (10, 'r', 2, 1), (20, 'deleted', 0, 0)`,
		`DELETE FROM request_logs WHERE id = 20`,
	} {
		if _, err := source.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(dir, "database.sqlite")
	if _, err := target.Exec(`ALTER TABLE tokens ADD CONSTRAINT test_import_rejection CHECK (token_data = '')`); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportSQLiteToPostgres(ctx, snapshot, uri); err == nil {
		t.Fatal("constraint should reject import")
	}
	var count int
	if err := target.QueryRow(`SELECT COUNT(*) FROM config`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed import leaked earlier records: %d, %v", count, err)
	}
	if _, err := target.Exec(`ALTER TABLE tokens DROP CONSTRAINT test_import_rejection`); err != nil {
		t.Fatal(err)
	}
	counts, err := ImportSQLiteToPostgres(ctx, snapshot, uri)
	if err != nil || counts["tokens"] != 1 || counts["access_tokens"] != 1 || counts["request_logs"] != 1 {
		t.Fatalf("unexpected import counts: %v, %v", counts, err)
	}
	if _, err := ImportSQLiteToPostgres(ctx, snapshot, uri); err == nil {
		t.Fatal("second import should reject the populated database")
	}
	t.Setenv(PostgresURLEnv, uri)
	if err := InitializeDatabase(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer func() { StopAsyncWorkers(); _ = GetDatabase().Close() }()
	if value, err := NewConfigStore().Get("response_cache.enabled"); err != nil || value != "true" {
		t.Fatalf("cache configuration not preserved: %v", err)
	}
	credential, err := NewTokenStore().Get("p")
	if err != nil || credential == nil || credential.TokenData != providerCredential {
		t.Fatalf("provider credential not preserved: %v", err)
	}
	access, err := NewAccessTokenStore().ValidateByHash("test-hash")
	if err != nil || access == nil || access.TokenPlaintext != "synthetic-key" || !access.Enabled {
		t.Fatalf("previous access token not accepted: %v", err)
	}
	created := time.Now().UTC()
	if err := GetDatabase().InsertMeteringRecord(MeteringRecord{RequestID: "new", InputTokens: 1, CreatedAt: created}); err != nil {
		t.Fatal(err)
	}
	records, total, err := GetDatabase().ListMeteringRecords(MeteringFilter{Since: created.Add(-time.Minute)}, 10, 0)
	if err != nil || total < 1 || len(records) == 0 || records[0].ID != 21 {
		t.Fatalf("new metering record did not retain identity continuity: %v", err)
	}
}
