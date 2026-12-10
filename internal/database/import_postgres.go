package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

// Parents precede their children. This is the complete durable SQLite v17 schema.
var importTables = []string{
	"config", "provider_instances", "tokens", "provider_model_states",
	"provider_configs", "model_configs", "provider_models_cache", "chat_sessions",
	"chat_messages", "virtual_models", "virtual_model_upstreams", "request_logs", "access_tokens",
}

// ImportSQLiteToPostgres copies a verified snapshot into an empty application database.
// It does not initialize global state and never opens the source for writing.
func ImportSQLiteToPostgres(ctx context.Context, snapshot, postgresURL string) (map[string]int64, error) {
	path, err := filepath.Abs(snapshot)
	if err != nil || snapshot == "" {
		return nil, errors.New("an explicit SQLite snapshot path is required")
	}
	if _, err := os.Stat(path + "-wal"); !os.IsNotExist(err) {
		return nil, errors.New("SQLite source has a WAL sidecar; supply a standalone backup")
	}
	sourceURI := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&immutable=1"}
	source, err := sql.Open("sqlite", sourceURI.String())
	if err != nil {
		return nil, errors.New("cannot open SQLite snapshot")
	}
	defer source.Close()
	read, err := source.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, errors.New("cannot begin SQLite snapshot read")
	}
	defer read.Rollback()
	if err := verifySQLiteSnapshot(ctx, read); err != nil {
		return nil, err
	}
	target, err := openPostgres(postgresURL)
	if err != nil {
		return nil, err
	}
	defer target.Close()
	if err := initializePostgres(target); err != nil {
		return nil, err
	}
	write, err := target.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.New("cannot start PostgreSQL import transaction")
	}
	defer write.Rollback()
	if _, err := write.ExecContext(ctx, `LOCK TABLE `+strings.Join(importTables, ", ")+` IN ACCESS EXCLUSIVE MODE`); err != nil {
		return nil, errors.New("cannot lock the PostgreSQL import destination")
	}
	for _, table := range importTables {
		var populated bool
		if err := write.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+`)`).Scan(&populated); err != nil || populated {
			return nil, fmt.Errorf("PostgreSQL destination table %s is populated or unavailable", table)
		}
	}
	counts := make(map[string]int64, len(importTables))
	for _, table := range importTables {
		count, err := importTable(ctx, read, write, table)
		if err != nil {
			return nil, fmt.Errorf("import %s: %w", table, err)
		}
		counts[table] = count
	}
	for _, table := range []string{"request_logs", "virtual_model_upstreams"} {
		if err := restoreIdentity(ctx, read, write, table); err != nil {
			return nil, fmt.Errorf("restore identity for %s: %w", table, err)
		}
	}
	if err := safePostgresError(write.Commit()); err != nil {
		return nil, err
	}
	return counts, nil
}

func verifySQLiteSnapshot(ctx context.Context, tx *sql.Tx) error {
	var status string
	if err := tx.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&status); err != nil || status != "ok" {
		return errors.New("SQLite snapshot failed its integrity check")
	}
	rows, err := tx.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return errors.New("cannot verify SQLite foreign keys")
	}
	violation := rows.Next() || rows.Err() != nil
	_ = rows.Close()
	if violation {
		return errors.New("SQLite snapshot failed its foreign key check")
	}
	var minVersion, maxVersion, versionCount int
	if err := tx.QueryRowContext(ctx, `SELECT MIN(version), MAX(version), COUNT(*) FROM schema_migrations`).Scan(&minVersion, &maxVersion, &versionCount); err != nil || minVersion != 1 || maxVersion != 17 || versionCount != 17 {
		return errors.New("the importer requires a SQLite snapshot at schema version 17")
	}
	rows, err = tx.QueryContext(ctx, `SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite!_%' ESCAPE '!' AND name <> 'schema_migrations'`)
	if err != nil {
		return errors.New("cannot inspect SQLite application tables")
	}
	defer rows.Close()
	found := make(map[string]bool, len(importTables))
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return errors.New("cannot identify SQLite application table")
		}
		found[name] = true
	}
	if rows.Err() != nil || len(found) != len(importTables) {
		return errors.New("SQLite snapshot has an unexpected application schema")
	}
	for _, table := range importTables {
		if !found[table] {
			return fmt.Errorf("SQLite snapshot is missing %s", table)
		}
	}
	return nil
}

func importTable(ctx context.Context, source, target *sql.Tx, table string) (int64, error) {
	destination, err := target.QueryContext(ctx, `SELECT * FROM `+table+` LIMIT 0`)
	if err != nil {
		return 0, err
	}
	columns, err := destination.ColumnTypes()
	_ = destination.Close()
	if err != nil {
		return 0, errors.New("cannot inspect target columns")
	}
	rows, err := source.QueryContext(ctx, `SELECT * FROM `+table)
	if err != nil {
		return 0, errors.New("cannot read source table")
	}
	defer rows.Close()
	sourceColumns, err := rows.Columns()
	if err != nil || len(sourceColumns) != len(columns) {
		return 0, errors.New("source and destination columns differ")
	}
	columnTypes := make(map[string]string, len(columns))
	for _, column := range columns {
		columnTypes[column.Name()] = column.DatabaseTypeName()
	}
	placeholders := make([]string, len(columns))
	quoted := make([]string, len(columns))
	for i, name := range sourceColumns {
		if _, ok := columnTypes[name]; !ok {
			return 0, errors.New("destination is missing a source column")
		}
		quoted[i] = `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
		placeholders[i] = "?"
	}
	list := strings.Join(quoted, ", ")
	insert := `INSERT INTO ` + table + ` (` + list + `) VALUES (` + strings.Join(placeholders, ", ") + `) RETURNING ` + list
	sourceValues, sourceScan := scanSlots(len(columns))
	targetValues, targetScan := scanSlots(len(columns))
	var count int64
	for rows.Next() {
		if err := rows.Scan(sourceScan...); err != nil {
			return 0, errors.New("cannot decode source row")
		}
		for i, name := range sourceColumns {
			if columnTypes[name] == "TIMESTAMPTZ" && sourceValues[i] != nil {
				value, ok := sourceValues[i].(time.Time)
				if !ok {
					value = parseTime(fmt.Sprint(sourceValues[i]))
					if value.IsZero() {
						return 0, errors.New("cannot parse source timestamp")
					}
				}
				sourceValues[i] = value.UTC().Truncate(time.Microsecond)
			}
		}
		if err := target.QueryRowContext(ctx, insert, sourceValues...).Scan(targetScan...); err != nil {
			return 0, errors.New("failed to insert and read back destination row")
		}
		for i, want := range sourceValues {
			got := targetValues[i]
			if stamp, ok := got.(time.Time); ok {
				got = stamp.UTC()
			}
			if !reflect.DeepEqual(want, got) {
				return 0, fmt.Errorf("destination value mismatch in column %s", sourceColumns[i])
			}
		}
		count++
	}
	if rows.Err() != nil {
		return 0, errors.New("SQLite row iteration failed")
	}
	var destinationCount int64
	if err := target.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&destinationCount); err != nil || destinationCount != count {
		return 0, errors.New("destination row count did not match")
	}
	return count, nil
}

func scanSlots(size int) ([]any, []any) {
	values := make([]any, size)
	pointers := make([]any, size)
	for i := range values {
		pointers[i] = &values[i]
	}
	return values, pointers
}

func restoreIdentity(ctx context.Context, source, target *sql.Tx, table string) error {
	var highWater int64
	if err := source.QueryRowContext(ctx, `SELECT MAX(COALESCE((SELECT seq FROM sqlite_sequence WHERE name = ?), 0), COALESCE((SELECT MAX(id) FROM `+table+`), 0))`, table).Scan(&highWater); err != nil || highWater == math.MaxInt64 {
		return errors.New("cannot restore SQLite sequence high-water mark")
	}
	_, err := target.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE %s ALTER COLUMN id RESTART WITH %d`, table, highWater+1))
	return err
}
