package cli

import (
	"context"
	"errors"
	nethttp "net/http"
	"strconv"
	"time"

	"core/http"
	"core/services"

	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"
)

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start the HTTP server",
	RunE: func(cmd *cobra.Command, args []string) error {
		return withServices(cmd.Context(), func(app *services.Services) error {
			return serve(cmd.Context(), app)
		})
	},
}

// serve runs until ctx (root's signal context) is cancelled, then drains.
func serve(ctx context.Context, app *services.Services) error {
	server := &nethttp.Server{
		Addr:    ":" + strconv.Itoa(app.Config.Port),
		Handler: http.Build(app),
	}
	// Shutdown waits for idle connections and an SSE stream never idles: end them first
	// (each gets event: reconnect with a jittered retry).
	server.RegisterOnShutdown(app.Rooms.Hub().Close)

	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error {
		log.Info().Int("port", app.Config.Port).Msg("listening")
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, nethttp.ErrServerClosed) {
			return err
		}
		return nil
	})
	group.Go(func() error {
		janitor(groupCtx, app)
		return nil
	})
	group.Go(func() error {
		<-groupCtx.Done()
		log.Info().Dur("grace", app.Config.ShutdownGrace).Msg("shutting down")
		// The parent is already cancelled; the drain gets its own deadline.
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(groupCtx), app.Config.ShutdownGrace)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	})

	if err := group.Wait(); err != nil {
		return err
	}
	log.Info().Msg("stopped")
	return nil
}

// janitor deletes idle rooms and expired request nonces every hour until ctx ends.
func janitor(ctx context.Context, app *services.Services) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if n, err := app.Rooms.Janitor(ctx, app.Config.RoomTTL); err != nil {
			log.Error().Err(err).Msg("janitor: rooms")
		} else if n > 0 {
			log.Info().Int("deleted", n).Msg("janitor: deleted idle rooms")
		}
		if err := app.Verifier.PruneNonces(ctx); err != nil {
			log.Error().Err(err).Msg("janitor: nonces")
		}
		if err := app.Verifier.PruneIdentities(ctx); err != nil {
			log.Error().Err(err).Msg("janitor: identities")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
