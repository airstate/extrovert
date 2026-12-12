// Package services holds the process's long-lived dependencies in one container,
// built once at startup, so nothing hides behind a package-level singleton.
package services

import (
	"context"
	"database/sql"
	"time"

	"core/api"
	"core/auth"
	"core/config"
	"core/db"
	"core/rooms"

	"github.com/rs/zerolog/log"
)

const (
	probeTimeout = 3 * time.Second
	// PresenceGrace hides monitor restarts: a member counts as gone only after this long offline.
	PresenceGrace = 10 * time.Second
)

type Services struct {
	Config    config.Config
	DB        *sql.DB
	Validator *api.Validator
	Verifier  *auth.Verifier
	Rooms     *rooms.Service
}

// New opens and migrates the database. A bad persistence dir therefore fails at
// boot, before a port is bound, not on the first request.
func New(ctx context.Context, cfg config.Config) (*Services, error) {
	database, err := db.Open(cfg.PersistenceDir)
	if err != nil {
		return nil, err
	}
	validator, err := api.NewValidator()
	if err != nil {
		_ = database.Close()
		return nil, err
	}
	log.Info().Str("dir", cfg.PersistenceDir).Msg("database ready")
	return &Services{
		Config:    cfg,
		DB:        database,
		Validator: validator,
		Verifier:  auth.NewVerifier(cfg.PublicBaseURL, database, time.Now),
		Rooms:     rooms.New(database, cfg.PublicBaseURL, PresenceGrace, time.Now),
	}, nil
}

// Close logs rather than returns: at shutdown nothing is left to handle the error.
func (s *Services) Close() {
	s.Rooms.Hub().Close()
	if err := s.DB.Close(); err != nil {
		log.Warn().Err(err).Msg("close database")
	}
}

// Probe reports whether the database answers, for /health.
func (s *Services) Probe(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	return s.DB.PingContext(ctx)
}
