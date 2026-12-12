// Package db owns extrovert's SQLite database. Open finds or creates extrovert.db in
// the persistence directory and brings it to the latest schema with goose, using
// migrations embedded in the binary, so a fresh directory and an upgraded binary
// both converge with no external tooling.
package db

import (
	"database/sql"
	"embed"
	"fmt"
	"os"
	"path/filepath"

	"core/logging"

	"github.com/pressly/goose/v3"

	_ "modernc.org/sqlite" // pure-Go database/sql driver, registered as "sqlite"
)

// FileName is fixed; only its directory is configurable.
const FileName = "extrovert.db"

//go:embed migrations/*.sql
var migrations embed.FS

// Open creates dir if needed, opens or creates dir/extrovert.db and migrates it.
// The caller closes the returned handle.
func Open(dir string) (*sql.DB, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create persistence dir %s: %w", dir, err)
	}
	path := filepath.Join(dir, FileName)

	database, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if err := applyPragmas(database); err != nil {
		database.Close()
		return nil, fmt.Errorf("apply pragmas: %w", err)
	}
	if err := Migrate(database); err != nil {
		database.Close()
		return nil, err
	}
	return database, nil
}

// applyPragmas configures how SQLite behaves under concurrent access.
//
// TODO(you): decide extrovert's concurrency stance. Many sessions may write at once,
// and SQLite allows only one writer at a time. Questions to settle:
//   - journal_mode=WAL lets readers proceed during a write; the default
//     (rollback journal) blocks them.
//   - busy_timeout: how long a writer waits for the lock before SQLITE_BUSY.
//     0, the default, fails immediately.
//   - foreign_keys=ON: SQLite ignores FKs unless this is set on every connection.
//   - synchronous=NORMAL is safe with WAL and much faster than FULL.
//   - database.SetMaxOpenConns(1) serializes all access in-process: no SQLITE_BUSY,
//     but readers queue behind writers.
//
// Pragmas are per connection, so with a pool, either cap the pool at 1 or pass them
// in the DSN (modernc: "file.db?_pragma=busy_timeout(5000)").
func applyPragmas(database *sql.DB) error {
	return nil
}

// Migrate applies the embedded migrations. goose records them in goose_db_version,
// so a second call does nothing. It is exported for the jet generator and tests.
func Migrate(database *sql.DB) error {
	goose.SetLogger(logging.GooseLogger())
	goose.SetBaseFS(migrations)
	if err := goose.SetDialect("sqlite3"); err != nil {
		return fmt.Errorf("set goose dialect: %w", err)
	}
	if err := goose.Up(database, "migrations"); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	return nil
}
