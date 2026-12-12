// Package config reads and validates the environment once at startup. Load reports
// every problem in a single error, so a fresh deployment sees the whole list at once
// rather than one failure per restart.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog"
)

// maxAgentNote keeps EXTROVERT_AGENT_NOTE to a note, not a second page.
const maxAgentNote = 4096

const (
	DefaultPersistenceDir = "./data"
	DefaultPort           = 8080
	DefaultLogLevel       = zerolog.InfoLevel
	DefaultShutdownGrace  = 10 * time.Second
	DefaultPublicBaseURL  = "http://localhost:8080"
	DefaultRoomTTL        = 7 * 24 * time.Hour
)

var allowedLogLevels = []string{"trace", "debug", "info", "warn", "error"}

type Config struct {
	// PersistenceDir holds extrovert.db. It is created on boot if missing.
	PersistenceDir string
	Port           int
	LogLevel       zerolog.Level
	ShutdownGrace  time.Duration
	// PublicBaseURL is the origin clients use: links in rendered text, and the S checked in signatures.
	PublicBaseURL string
	// RoomTTL is how long a room may sit idle before the janitor deletes it.
	RoomTTL time.Duration
	// DevCLI, when set, is the local CLI command rendered into instructions and the skill
	// instead of npx (local development); it also drops the plugin install steps.
	DevCLI string
	// UIDevURL, when set, makes core proxy the UI to a running Vite dev server.
	UIDevURL string
	// AgentNote is extra markdown shown to agents (never people) on the home and room pages.
	AgentNote string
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
		PublicBaseURL:  DefaultPublicBaseURL,
		RoomTTL:        DefaultRoomTTL,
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

	if raw := get("EXTROVERT_PUBLIC_BASE_URL"); raw != "" {
		parsed, err := url.Parse(raw)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || (parsed.Path != "" && parsed.Path != "/") {
			note("EXTROVERT_PUBLIC_BASE_URL must be an origin such as https://extroverted.airstate.dev, got %q", raw)
		} else {
			cfg.PublicBaseURL = strings.ToLower(parsed.Scheme + "://" + parsed.Host)
		}
	}

	if raw := get("EXTROVERT_ROOM_TTL"); raw != "" {
		ttl, err := time.ParseDuration(raw)
		if err != nil || ttl < time.Hour {
			note("EXTROVERT_ROOM_TTL must be a duration of at least 1h such as 168h, got %q", raw)
		} else {
			cfg.RoomTTL = ttl
		}
	}

	cfg.DevCLI = get("EXTROVERT_DEV_CLI")

	if agentNote := get("EXTROVERT_AGENT_NOTE"); len(agentNote) > maxAgentNote {
		note("EXTROVERT_AGENT_NOTE must be at most %d bytes, got %d", maxAgentNote, len(agentNote))
	} else {
		cfg.AgentNote = agentNote
	}

	if raw := get("EXTROVERT_UI_DEV_URL"); raw != "" {
		parsed, err := url.Parse(raw)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			note("EXTROVERT_UI_DEV_URL must be an http(s) URL such as http://localhost:5173, got %q", raw)
		} else {
			cfg.UIDevURL = strings.TrimRight(raw, "/")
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
