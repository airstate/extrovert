// Package db owns extrovert's SQLite database. Open finds or creates extrovert.db in
// the persistence directory and brings it to the latest schema with goose, using
// migrations embedded in the binary, so a fresh directory and an upgraded binary
// both converge with no external tooling.
package db

import (
	"database/sql"
	"embed"
	"fmt"
	"net/url"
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

	database, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if err := Migrate(database); err != nil {
		database.Close()
		return nil, err
	}
	return database, nil
}

// connectionPragmas make concurrent writers wait instead of failing. They ride in
// the DSN because pragmas are per connection and database/sql pools connections.
//   - WAL lets reads proceed during a write; NORMAL sync is durable enough under WAL.
//   - busy_timeout makes a writer wait up to 5s for the lock instead of SQLITE_BUSY.
//   - foreign_keys is off in SQLite unless set on every connection.
var connectionPragmas = []string{
	"journal_mode(WAL)",
	"synchronous(NORMAL)",
	"busy_timeout(5000)",
	"foreign_keys(1)",
}

// dsn builds the modernc DSN for path. _txlock=immediate takes the write lock at
// BEGIN: a deferred transaction that later writes cannot wait out busy_timeout and
// fails with SQLITE_BUSY instead.
func dsn(path string) string {
	query := url.Values{"_txlock": {"immediate"}}
	for _, pragma := range connectionPragmas {
		query.Add("_pragma", pragma)
	}
	return path + "?" + query.Encode()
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
