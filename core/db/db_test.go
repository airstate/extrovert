package db_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"core/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpenCreatesMissingDirAndFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "deeper")

	database, err := db.Open(dir)
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	_, err = os.Stat(filepath.Join(dir, db.FileName))
	assert.NoError(t, err)

	var count int
	require.NoError(t, database.QueryRow(`SELECT COUNT(*) FROM rooms`).Scan(&count))
	assert.Zero(t, count)
}

func TestOpenTwiceKeepsData(t *testing.T) {
	dir := t.TempDir()

	first, err := db.Open(dir)
	require.NoError(t, err)
	_, err = first.Exec(`INSERT INTO rooms (key, owner_id, owner_identity_key, max_participants) VALUES ('kept-room-key', 'o', x'00', 2)`)
	require.NoError(t, err)
	require.NoError(t, first.Close())

	second, err := db.Open(dir)
	require.NoError(t, err)
	t.Cleanup(func() { second.Close() })

	var count int
	require.NoError(t, second.QueryRow(`SELECT COUNT(*) FROM rooms`).Scan(&count))
	assert.Equal(t, 1, count)
}

// Pragmas are per connection, so check one the pool opened after the first.
func TestEveryPooledConnectionGetsThePragmas(t *testing.T) {
	database, err := db.Open(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	ctx := context.Background()
	held, err := database.Conn(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { held.Close() })
	fresh, err := database.Conn(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { fresh.Close() })

	var journal string
	var busy, foreignKeys int
	require.NoError(t, fresh.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&journal))
	require.NoError(t, fresh.QueryRowContext(ctx, `PRAGMA busy_timeout`).Scan(&busy))
	require.NoError(t, fresh.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&foreignKeys))
	assert.Equal(t, "wal", journal)
	assert.Equal(t, 5000, busy)
	assert.Equal(t, 1, foreignKeys)
}

// Many writers at once all succeed: they queue on the lock rather than fail.
func TestConcurrentWritersAllSucceed(t *testing.T) {
	database, err := db.Open(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	const writers = 50
	errs := make(chan error, writers)
	for i := range writers {
		go func() {
			tx, err := database.Begin()
			if err != nil {
				errs <- err
				return
			}
			if _, err := tx.Exec(`INSERT INTO rooms (key, owner_id, owner_identity_key, max_participants) VALUES (?, 'o', x'00', 2)`, fmt.Sprintf("concurrent-%03d", i)); err != nil {
				tx.Rollback()
				errs <- err
				return
			}
			errs <- tx.Commit()
		}()
	}
	for range writers {
		require.NoError(t, <-errs)
	}

	var count int
	require.NoError(t, database.QueryRow(`SELECT COUNT(*) FROM rooms`).Scan(&count))
	assert.Equal(t, writers, count)
}
