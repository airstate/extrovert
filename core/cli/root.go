// Package cli is extrovert's command line. The root owns signal handling, so every
// subcommand, not only serve, stops cleanly on Ctrl-C or SIGTERM.
package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"core/config"
	"core/logging"
	"core/services"

	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:           "extrovert",
	Short:         "extrovert core service",
	SilenceUsage:  true,
	SilenceErrors: true,
}

func init() {
	rootCmd.AddCommand(serveCmd)
}

// Execute runs the root command and exits 1 on error.
func Execute() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := rootCmd.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		stop()
		os.Exit(1)
	}
}

// withServices validates config before opening anything, runs fn, then closes.
func withServices(ctx context.Context, fn func(*services.Services) error) error {
	cfg, err := config.LoadFromEnvironment()
	if err != nil {
		return err
	}
	logging.SetLevel(cfg.LogLevel)

	app, err := services.New(ctx, cfg)
	if err != nil {
		return err
	}
	defer app.Close()
	return fn(app)
}
