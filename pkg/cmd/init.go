// Package cmd implements atta's command-line interface: the root cobra command, its flags,
// configuration loading, logging setup and the exit-code mapping shared by every subcommand.
package cmd

import (
	"fmt"
	"log/slog"

	"github.com/spf13/cobra"
)

// BuildInfo describes the binary being run; it is set at build time in main.
type BuildInfo struct {
	Version string
	AppName string
}

// InitCommand initializes the root command of the CLI application with its subcommands and flags.
// Before any command runs, the configuration is loaded and the default logger is set to write
// to the command's stderr.
func InitCommand(build BuildInfo) *cobra.Command {
	cmd := &cobra.Command{
		Use:           build.AppName,
		Short:         "A task colony for coding agents: claim, lock, and share context",
		Version:       build.Version,
		Args:          usageArgs(cobra.NoArgs),
		SilenceErrors: true,
		SilenceUsage:  true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig(cmd.Flags())
			if err != nil {
				return err
			}

			if err := initLogger(cmd.ErrOrStderr(), cfg, build); err != nil {
				err = fmt.Errorf("failed to init logger: %w", err)
				if cmd.Flags().Changed(configFlags["log_level"]) {
					return NewUsageError(err)
				}

				return err
			}

			slog.DebugContext(cmd.Context(), "config loaded",
				slog.String("file", cfg.file),
				slog.String("log_level", cfg.LogLevel),
				slog.Bool("log_text", cfg.LogText),
			)

			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}

	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return NewUsageError(err)
	})

	flags := cmd.PersistentFlags()
	flags.String("config", defaultConfigPath, "path to the configuration file (YAML or JSON)")
	flags.String(configFlags["log_level"], "info", "log level (debug, info, warn, error)")
	flags.Bool(configFlags["log_text"], true, "log in text format, otherwise JSON")
	flags.Bool("json", false, "print command output as JSON")

	return cmd
}

// usageArgs wraps a cobra positional-argument validator so its errors are reported as usage errors.
func usageArgs(validate cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := validate(cmd, args); err != nil {
			return NewUsageError(err)
		}

		return nil
	}
}
