package config_test

import (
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

func TestLoadRejectsBadValues(t *testing.T) {
	cases := map[string]string{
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
