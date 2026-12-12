package config_test

import (
	"strings"
	"testing"
	"time"

	"core/config"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func load(values map[string]string) (config.Config, error) {
	return config.Load(func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	})
}

func TestLoadEmptyUsesDefaults(t *testing.T) {
	cfg, err := load(map[string]string{})
	require.NoError(t, err)
	assert.Equal(t, config.DefaultPersistenceDir, cfg.PersistenceDir)
	assert.Equal(t, config.DefaultPort, cfg.Port)
	assert.Equal(t, config.DefaultLogLevel, cfg.LogLevel)
	assert.Equal(t, config.DefaultShutdownGrace, cfg.ShutdownGrace)
}

func TestLoadReadsEveryValue(t *testing.T) {
	cfg, err := load(map[string]string{
		"EXTROVERT_PERSISTENCE_DIR": "/somewhere",
		"PORT":                      "9999",
		"LOG_LEVEL":                 "DEBUG",
		"SHUTDOWN_GRACE":            "3s",
	})
	require.NoError(t, err)
	assert.Equal(t, "/somewhere", cfg.PersistenceDir)
	assert.Equal(t, 9999, cfg.Port)
	assert.Equal(t, zerolog.DebugLevel, cfg.LogLevel)
	assert.Equal(t, 3*time.Second, cfg.ShutdownGrace)
}

func TestLoadBlankCountsAsUnset(t *testing.T) {
	cfg, err := load(map[string]string{"EXTROVERT_PERSISTENCE_DIR": "   "})
	require.NoError(t, err)
	assert.Equal(t, config.DefaultPersistenceDir, cfg.PersistenceDir)
}

func TestLoadPort(t *testing.T) {
	cases := map[string]struct {
		values map[string]string
		want   int
	}{
		"only PORT":            {map[string]string{"PORT": "7001"}, 7001},
		"only EXTROVERT_PORT":  {map[string]string{"EXTROVERT_PORT": "7002"}, 7002},
		"EXTROVERT_PORT wins":  {map[string]string{"EXTROVERT_PORT": "7002", "PORT": "7001"}, 7002},
		"blank EXTROVERT_PORT": {map[string]string{"EXTROVERT_PORT": " ", "PORT": "7001"}, 7001},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cfg, err := load(tc.values)
			require.NoError(t, err)
			assert.Equal(t, tc.want, cfg.Port)
		})
	}
}

// A valid fallback must not hide a bad EXTROVERT_PORT.
func TestLoadBadExtrovertPortIsNotMaskedByPort(t *testing.T) {
	_, err := load(map[string]string{"EXTROVERT_PORT": "abc", "PORT": "7001"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "EXTROVERT_PORT")
}

func TestLoadRejectsBadValues(t *testing.T) {
	cases := map[string]string{
		"EXTROVERT_PORT": "abc",
		"PORT":           "abc",
		"LOG_LEVEL":      "loud",
		"SHUTDOWN_GRACE": "-1s",
	}
	for key, value := range cases {
		t.Run(key, func(t *testing.T) {
			_, err := load(map[string]string{key: value})
			require.Error(t, err)
			assert.Contains(t, err.Error(), key)
		})
	}
}

func TestLoadReportsEveryProblemAtOnce(t *testing.T) {
	_, err := load(map[string]string{"PORT": "0", "LOG_LEVEL": "loud"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "PORT")
	assert.Contains(t, err.Error(), "LOG_LEVEL")
}

func TestLoadUIDevURL(t *testing.T) {
	cfg, err := load(map[string]string{"EXTROVERT_UI_DEV_URL": "http://localhost:5173/"})
	require.NoError(t, err)
	assert.Equal(t, "http://localhost:5173", cfg.UIDevURL)

	_, err = load(map[string]string{"EXTROVERT_UI_DEV_URL": "localhost:5173"})
	assert.ErrorContains(t, err, "EXTROVERT_UI_DEV_URL")
}

func TestLoadPublicBaseURL(t *testing.T) {
	cfg, err := load(map[string]string{"EXTROVERT_PUBLIC_BASE_URL": "HTTPS://Extroverted.AirState.dev/"})
	require.NoError(t, err)
	assert.Equal(t, "https://extroverted.airstate.dev", cfg.PublicBaseURL)

	for _, bad := range []string{"extroverted.airstate.dev", "https://x.dev/path", "ftp://x.dev"} {
		_, err = load(map[string]string{"EXTROVERT_PUBLIC_BASE_URL": bad})
		assert.ErrorContains(t, err, "EXTROVERT_PUBLIC_BASE_URL", bad)
	}
}

func TestLoadRoomTTL(t *testing.T) {
	cfg, err := load(map[string]string{"EXTROVERT_ROOM_TTL": "48h"})
	require.NoError(t, err)
	assert.Equal(t, 48*time.Hour, cfg.RoomTTL)

	for _, bad := range []string{"soon", "5m"} {
		_, err = load(map[string]string{"EXTROVERT_ROOM_TTL": bad})
		assert.ErrorContains(t, err, "EXTROVERT_ROOM_TTL", bad)
	}
}

func TestLoadAgentNote(t *testing.T) {
	cfg, err := load(map[string]string{"EXTROVERT_AGENT_NOTE": " Extrovert is the product. "})
	require.NoError(t, err)
	assert.Equal(t, "Extrovert is the product.", cfg.AgentNote)

	_, err = load(map[string]string{"EXTROVERT_AGENT_NOTE": strings.Repeat("x", 4097)})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "EXTROVERT_AGENT_NOTE")
}

func TestLoadDevCLI(t *testing.T) {
	cfg, err := load(map[string]string{"EXTROVERT_DEV_CLI": " node /repo/cli.js --insecure "})
	require.NoError(t, err)
	assert.Equal(t, "node /repo/cli.js --insecure", cfg.DevCLI)
}
