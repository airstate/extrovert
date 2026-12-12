// Package services holds the process's long-lived dependencies in one container,
// built once at startup, so nothing hides behind a package-level singleton.
package services

import (
	"context"
	"database/sql"
	"time"

	"core/config"
	"core/db"

	"github.com/rs/zerolog/log"
)

const probeTimeout = 3 * time.Second

type Services struct {
	Config config.Config
	DB     *sql.DB
}

// New opens and migrates the database. A bad persistence dir therefore fails at
// boot, before a port is bound, not on the first request.
func New(ctx context.Context, cfg config.Config) (*Services, error) {
	database, err := db.Open(cfg.PersistenceDir)
	if err != nil {
		return nil, err
	}
	log.Info().Str("dir", cfg.PersistenceDir).Msg("database ready")
	return &Services{Config: cfg, DB: database}, nil
}

// Close logs rather than returns: at shutdown nothing is left to handle the error.
func (s *Services) Close() {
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
