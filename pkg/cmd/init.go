// Package cmd implements atta's command-line interface: the root cobra command, its flags,
// configuration loading, logging setup and the exit-code mapping shared by every subcommand.
package cmd

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/ksysoev/atta/pkg/core"
)

// BuildInfo describes the binary being run; it is set at build time in main.
type BuildInfo struct {
	Version string
	AppName string
}

// session holds what the root command prepares for its subcommands before they run.
type session struct {
	// cfg is the loaded configuration; nil until the root command's pre-run has finished.
	cfg *appConfig
}

// InitCommand initializes the root command of the CLI application with its subcommands and flags.
// Before any command runs, the configuration is loaded, the default logger is set to write
// to the command's stderr, and the agent identity is stored in the command's context.
func InitCommand(build BuildInfo) *cobra.Command {
	sess := &session{}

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

			agent := cfg.Agent
			if agent == "" {
				agent = defaultAgentID()
			}

			cmd.SetContext(core.WithAgentID(cmd.Context(), agent))

			sess.cfg = cfg

			slog.DebugContext(cmd.Context(), "config loaded",
				slog.String("file", cfg.file),
				slog.String("log_level", cfg.LogLevel),
				slog.Bool("log_text", cfg.LogText),
				slog.String("queue", cfg.QueueName),
				slog.String("store", cfg.Store.Type),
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
	flags.String(configFlags["queue_name"], core.DefaultQueue, "queue to work on, matching [a-z0-9_-]+")
	flags.String(configFlags["agent"], "", "agent identity recorded on changes (default hostname:pid)")

	cmd.AddCommand(
		newQueueInitCmd(sess),
		newAddCmd(sess),
		newShowCmd(sess),
		newBlockCmd(sess),
		newReadyCmd(sess),
		newTreeCmd(sess),
	)

	return cmd
}

// defaultAgentID returns "hostname:pid", the agent identity used when none is configured.
func defaultAgentID() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown"
	}

	return host + ":" + strconv.Itoa(os.Getpid())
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
