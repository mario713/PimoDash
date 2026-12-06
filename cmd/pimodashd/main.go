package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/mario713/pimodash/internal/app"
	"github.com/mario713/pimodash/internal/config"
	"github.com/mario713/pimodash/internal/server"
)

const flagConfig = "config"

var (
	version = "dev"
	commit  = "unknown"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	context.AfterFunc(ctx, stop)

	build := server.Build{Version: version, Commit: commit, GoVersion: runtime.Version()}
	err := newRootCommand(build, os.Environ(), os.Stderr).ExecuteContext(ctx)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "pimodashd:", err)
		os.Exit(1)
	}
}

func newRootCommand(build server.Build, environ []string, logs io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:           "pimodashd",
		Short:         "gRPC service for Pimoroni Inky Impression e-ink displays",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(
		newServeCommand(build, environ, logs),
		newTestPatternCommand(environ, logs),
		newDetectCommand(),
		newVersionCommand(build),
	)
	return root
}

func addConfigFlags(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.String(flagConfig, "", "path to the YAML configuration file")
	flags.String(config.FlagDriver, "", "panel driver: auto or mock")
	flags.String(config.FlagModel, "", "panel model to use when the board EEPROM cannot be read")
	flags.String(config.FlagLogLevel, "", "log level: debug, info, warn or error")
}

func loadConfig(cmd *cobra.Command, environ []string) (config.Config, error) {
	path, err := cmd.Flags().GetString(flagConfig)
	if err != nil {
		return config.Config{}, err
	}
	return config.Load(path, cmd.Flags(), environ)
}

func newServeCommand(build server.Build, environ []string, logs io.Writer) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the gRPC service",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig(cmd, environ)
			if err != nil {
				return err
			}
			logger, err := app.NewLogger(cfg.Log, logs)
			if err != nil {
				return err
			}
			service, err := app.New(cfg, build, logger)
			if err != nil {
				return err
			}
			return service.Run(cmd.Context())
		},
	}
	addConfigFlags(cmd)
	cmd.Flags().String(config.FlagListen, "", "listen address: host:port or unix:///path")
	return cmd
}

func newTestPatternCommand(environ []string, logs io.Writer) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "test-pattern",
		Short: "Show one vertical band per ink on the panel (stop the service first)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig(cmd, environ)
			if err != nil {
				return err
			}
			logger, err := app.NewLogger(cfg.Log, logs)
			if err != nil {
				return err
			}
			return app.ShowTestPattern(cmd.Context(), cfg.Display, logger)
		},
	}
	addConfigFlags(cmd)
	return cmd
}

func newDetectCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "detect",
		Short: "Print the Raspberry Pi and Inky board that were detected",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return app.Detect(cmd.OutOrStdout())
		},
	}
}

func newVersionCommand(build server.Build) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version information",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "pimodashd %s (commit %s, %s, API %s)\n",
				build.Version, build.Commit, build.GoVersion, server.APIVersion)
			return err
		},
	}
}
