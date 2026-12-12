// Package logging installs zerolog as the process's single structured logger: JSON
// on stderr, with the standard library log, log/slog and goose redirected into the
// same stream. Call sites use github.com/rs/zerolog/log directly.
package logging

import (
	standardlog "log"
	"log/slog"
	"os"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// Init installs the global logger at info level. Config is not loaded yet, so the
// configured level is applied later with SetLevel.
func Init() {
	log.Logger = zerolog.New(os.Stderr).With().Timestamp().Str("service", "extrovert").Logger()
	zerolog.SetGlobalLevel(zerolog.InfoLevel)

	standardlog.SetFlags(0)
	standardlog.SetOutput(log.Logger)
	slog.SetDefault(slog.New(zerolog.NewSlogHandler(log.Logger)))
}

// SetLevel applies the validated LOG_LEVEL from config.
func SetLevel(level zerolog.Level) {
	zerolog.SetGlobalLevel(level)
}

// GooseLogger adapts goose's Logger interface (Printf/Fatalf) to zerolog.
func GooseLogger() gooseLogger {
	return gooseLogger{}
}

type gooseLogger struct{}

func (gooseLogger) Printf(format string, values ...any) {
	log.Info().Msgf(trimNewline(format), values...)
}

func (gooseLogger) Fatalf(format string, values ...any) {
	log.Fatal().Msgf(trimNewline(format), values...)
}

// goose appends "\n" to some formats; keep it out of the JSON message.
func trimNewline(format string) string {
	if len(format) > 0 && format[len(format)-1] == '\n' {
		return format[:len(format)-1]
	}
	return format
}
