package rooms_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"core/api/gen"
	"core/auth"
	"core/db"
	"core/rooms"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJanitorDeletesOnlyIdleUnwatchedRooms(t *testing.T) {
	database, err := db.Open(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	svc := rooms.New(database, "http://localhost:8080", time.Minute, func() time.Time { return now })
	t.Cleanup(svc.Hub().Close)

	_, key, _ := ed25519.GenerateKey(rand.Reader)
	owner := auth.Machine{ID: auth.MachineID(key.Public().(ed25519.PublicKey)), Key: key.Public().(ed25519.PublicKey)}
	ctx := context.Background()
	newRoom := func(k string) {
		_, err := svc.Create(ctx, owner, gen.RoomCreateRequest{PreferredKey: &k})
		require.NoError(t, err)
	}
	newRoom("idle-and-alone")
	newRoom("idle-but-watched")
	now = now.Add(3 * 24 * time.Hour)
	newRoom("recently-active")

	sub := svc.Hub().Subscribe("idle-but-watched", owner.ID)
	defer svc.Hub().Unsubscribe(sub)

	now = now.Add(5 * 24 * time.Hour) // 8 days after the first two, 5 after the last
	deleted, err := svc.Janitor(ctx, 7*24*time.Hour)
	require.NoError(t, err)
	assert.Equal(t, 1, deleted)

	for k, exists := range map[string]bool{"idle-and-alone": false, "idle-but-watched": true, "recently-active": true} {
		_, err := svc.Status(ctx, k)
		assert.Equal(t, exists, err == nil, k)
	}
}
