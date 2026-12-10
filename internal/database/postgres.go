package database

import (
	"context"
	"crypto/x509"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

const PostgresURLEnv = "OMNILLM_DATABASE_URL"

var errPostgresConnectionRefused = errors.New("configured PostgreSQL host refused the connection")

// The connection wrapper bridges the small, fixed SQLite SQL vocabulary used by
// the existing stores, including statements issued within database/sql transactions.
// Parameters still travel separately; callers never interpolate input into SQL.
type postgresConnector struct{ driver.Connector }

func (c postgresConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		var dns *net.DNSError
		var hostname x509.HostnameError
		var trust x509.UnknownAuthorityError
		var invalid x509.CertificateInvalidError
		var transport net.Error
		var state interface{ SQLState() string }
		switch {
		case errors.Is(err, syscall.ECONNREFUSED):
			return nil, errPostgresConnectionRefused
		case errors.As(err, &dns):
			return nil, errors.New("cannot resolve configured PostgreSQL host")
		case errors.As(err, &hostname):
			return nil, errors.New("PostgreSQL TLS certificate does not match configured host")
		case errors.As(err, &trust), errors.As(err, &invalid):
			return nil, errors.New("PostgreSQL TLS certificate could not be verified")
		case errors.As(err, &state):
			return nil, fmt.Errorf("PostgreSQL connection rejected (SQLSTATE %s)", state.SQLState())
		case errors.As(err, &transport) && transport.Timeout():
			return nil, errors.New("connection to configured PostgreSQL host timed out")
		default:
			return nil, errors.New("cannot connect to configured PostgreSQL database")
		}
	}
	return postgresConn{conn.(*stdlib.Conn)}, nil
}

type postgresConn struct{ *stdlib.Conn }

func (c postgresConn) Prepare(query string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), query)
}

func (c postgresConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	return c.Conn.PrepareContext(ctx, postgresStatement(query))
}

func (c postgresConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	result, err := c.Conn.ExecContext(ctx, postgresStatement(query), args)
	return result, safePostgresError(err)
}

func (c postgresConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := c.Conn.QueryContext(ctx, postgresStatement(query), args)
	return rows, safePostgresError(err)
}

func safePostgresError(err error) error {
	if err == nil || errors.Is(err, driver.ErrBadConn) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var state interface{ SQLState() string }
	if errors.As(err, &state) {
		return fmt.Errorf("PostgreSQL statement failed (SQLSTATE %s)", state.SQLState())
	}
	return errors.New("PostgreSQL statement failed")
}

var postgresSyntax = strings.NewReplacer(
	"datetime('now')", "CURRENT_TIMESTAMP",
	"json_set(token_data, '$.refresh_token', '')", `jsonb_set(token_data::jsonb, '{refresh_token}', '""'::jsonb)::text`,
	"json_extract(token_data, '$.refresh_token')", "(token_data::jsonb ->> 'refresh_token')",
)

func postgresStatement(query string) string {
	query = postgresSyntax.Replace(query)
	var sql strings.Builder
	parameter := 0
	for {
		before, after, found := strings.Cut(query, "?")
		sql.WriteString(before)
		if !found {
			return sql.String()
		}
		parameter++
		sql.WriteByte('$')
		sql.WriteString(strconv.Itoa(parameter))
		query = after
	}
}

func openPostgres(uri string) (*sql.DB, error) {
	if !strings.HasPrefix(uri, "postgresql://") && !strings.HasPrefix(uri, "postgres://") {
		return nil, errors.New("OMNILLM_DATABASE_URL must be a PostgreSQL URL")
	}
	config, err := pgx.ParseConfig(uri)
	if err != nil {
		return nil, errors.New("invalid OMNILLM_DATABASE_URL")
	}
	config.ConnectTimeout = 5 * time.Second
	config.DefaultQueryExecMode = pgx.QueryExecModeExec
	config.RuntimeParams["timezone"] = "UTC"
	db := sql.OpenDB(postgresConnector{stdlib.GetConnector(*config)})
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	return db, nil
}

func initializePostgres(db *sql.DB) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tx, err := beginPostgresInitialization(ctx, db)
	if err != nil {
		return fmt.Errorf("initialize PostgreSQL: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(313784009)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS omnillm_schema (version INTEGER PRIMARY KEY)`); err != nil {
		return err
	}
	var version int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM omnillm_schema`).Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if err := createPostgresSchema(tx, ctx); err != nil {
			return err
		}
	case 1:
	default:
		return fmt.Errorf("unsupported OmniLLM PostgreSQL schema version %d", version)
	}
	return safePostgresError(tx.Commit())
}

func beginPostgresInitialization(ctx context.Context, db *sql.DB) (*sql.Tx, error) {
	// A newly scheduled pod can start before its service or network policy is
	// programmed. Retry that transient refusal, but fail immediately on auth errors.
	for delay := 200 * time.Millisecond; ; delay = min(delay*2, 2*time.Second) {
		tx, err := db.BeginTx(ctx, nil)
		if !errors.Is(err, errPostgresConnectionRefused) {
			return tx, err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, err
		case <-timer.C:
		}
	}
}

func createPostgresSchema(tx *sql.Tx, ctx context.Context) error {
	// Version 1 maps the SQLite v17 application schema. PostgreSQL maintains
	// independent migration bookkeeping and uses native timestamps and identities.
	dialect := strings.NewReplacer(
		"DATETIME", "TIMESTAMPTZ",
		"INTEGER PRIMARY KEY AUTOINCREMENT", "BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY",
		"REFERENCES virtual_models (virtual_model_id) ON DELETE CASCADE", "REFERENCES virtual_models (virtual_model_id) ON UPDATE CASCADE ON DELETE CASCADE",
	)
	for _, query := range baseTables()[1:] {
		if _, err := tx.ExecContext(ctx, dialect.Replace(query)); err != nil {
			return fmt.Errorf("create PostgreSQL table: %w", err)
		}
	}
	for _, query := range baseIndexes() {
		if _, err := tx.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("create PostgreSQL index: %w", err)
		}
	}
	for _, query := range []string{
		`CREATE TABLE access_tokens (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, token_hash TEXT NOT NULL UNIQUE,
			prefix TEXT NOT NULL, created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
			expires_at TIMESTAMPTZ, last_used_at TIMESTAMPTZ,
			enabled INTEGER NOT NULL DEFAULT 1, token_plaintext TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX idx_access_tokens_enabled ON access_tokens (enabled)`,
		`CREATE INDEX idx_request_logs_client_created_at ON request_logs (client, created_at)`,
		`INSERT INTO omnillm_schema (version) VALUES (1)`,
	} {
		if _, err := tx.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("finish PostgreSQL schema: %w", err)
		}
	}
	return nil
}
