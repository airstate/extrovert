// Package config reads and validates the environment once at startup. Load reports
// every problem in a single error, so a fresh deployment sees the whole list at once
// rather than one failure per restart.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog"
)

const (
	DefaultPersistenceDir = "./data"
	DefaultPort           = 8080
	DefaultLogLevel       = zerolog.InfoLevel
	DefaultShutdownGrace  = 10 * time.Second
)

var allowedLogLevels = []string{"trace", "debug", "info", "warn", "error"}

type Config struct {
	// PersistenceDir holds extrovert.db. It is created on boot if missing.
	PersistenceDir string
	Port           int
	LogLevel       zerolog.Level
	ShutdownGrace  time.Duration
	// Spikes enables the temporary Phase 0 spike routes. Removed when Phase 0 ends.
	Spikes bool
}

// Load builds a Config from lookup, which tests satisfy with a map. A blank value
// counts as unset.
func Load(lookup func(string) (string, bool)) (Config, error) {
	var problems []string
	note := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	get := func(key string) string {
		value, _ := lookup(key)
		return strings.TrimSpace(value)
	}

	cfg := Config{
		PersistenceDir: DefaultPersistenceDir,
		Port:           DefaultPort,
		LogLevel:       DefaultLogLevel,
		ShutdownGrace:  DefaultShutdownGrace,
	}

	if raw := get("EXTROVERT_PERSISTENCE_DIR"); raw != "" {
		cfg.PersistenceDir = raw
	}

	// EXTROVERT_PORT wins; PORT is the generic fallback hosts like Railway set.
	portKey := "EXTROVERT_PORT"
	if get(portKey) == "" {
		portKey = "PORT"
	}
	if raw := get(portKey); raw != "" {
		port, err := strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 {
			note("%s must be an integer between 1 and 65535, got %q", portKey, raw)
		} else {
			cfg.Port = port
		}
	}

	if raw := get("LOG_LEVEL"); raw != "" {
		level, err := zerolog.ParseLevel(strings.ToLower(raw))
		if err != nil || !allowed(level.String()) {
			note("LOG_LEVEL must be one of %s, got %q", strings.Join(allowedLogLevels, ", "), raw)
		} else {
			cfg.LogLevel = level
		}
	}

	if raw := get("SHUTDOWN_GRACE"); raw != "" {
		grace, err := time.ParseDuration(raw)
		if err != nil || grace <= 0 {
			note("SHUTDOWN_GRACE must be a positive duration such as 10s, got %q", raw)
		} else {
			cfg.ShutdownGrace = grace
		}
	}

	if raw := get("EXTROVERT_SPIKES"); raw != "" {
		spikes, err := strconv.ParseBool(raw)
		if err != nil {
			note("EXTROVERT_SPIKES must be a boolean such as 1 or 0, got %q", raw)
		} else {
			cfg.Spikes = spikes
		}
	}

	if len(problems) > 0 {
		return Config{}, fmt.Errorf("invalid environment:\n  - %s", strings.Join(problems, "\n  - "))
	}
	return cfg, nil
}

// LoadFromEnvironment is Load over the process environment.
func LoadFromEnvironment() (Config, error) {
	return Load(os.LookupEnv)
}

func allowed(level string) bool {
	for _, candidate := range allowedLogLevels {
		if candidate == level {
			return true
		}
	}
	return false
}
