package db_test

import (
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
	require.NoError(t, database.QueryRow(`SELECT COUNT(*) FROM visits`).Scan(&count))
	assert.Zero(t, count)
}

func TestOpenTwiceKeepsData(t *testing.T) {
	dir := t.TempDir()

	first, err := db.Open(dir)
	require.NoError(t, err)
	_, err = first.Exec(`INSERT INTO visits DEFAULT VALUES`)
	require.NoError(t, err)
	require.NoError(t, first.Close())

	second, err := db.Open(dir)
	require.NoError(t, err)
	t.Cleanup(func() { second.Close() })

	var count int
	require.NoError(t, second.QueryRow(`SELECT COUNT(*) FROM visits`).Scan(&count))
	assert.Equal(t, 1, count)
}
