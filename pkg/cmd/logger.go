package cmd

import (
	"context"
	"fmt"
	"io"
	"log/slog"

	"github.com/ksysoev/atta/pkg/core"
)

// ContextHandler is a custom slog.Handler that enriches log records with application-specific attributes.
// It embeds a slog.Handler and adds the application name and version, as well as the agent and claim
// identities stored in the context.
type ContextHandler struct {
	slog.Handler
	ver string
	app string
}

// Handle processes a log record by enriching it with context and application-specific attributes.
// It adds "agent_id" and "claim_id" from the context when present, then "app" and "ver",
// before delegating to the embedded handler.
// Returns error if the embedded handler fails.
//
//nolint:gocritic // slog.Handler requires slog.Record to be passed by value
func (h ContextHandler) Handle(ctx context.Context, r slog.Record) error {
	if agentID := core.AgentID(ctx); agentID != "" {
		r.AddAttrs(slog.String("agent_id", agentID))
	}

	if claimID := core.ClaimID(ctx); claimID != "" {
		r.AddAttrs(slog.String("claim_id", claimID))
	}

	r.AddAttrs(slog.String("app", h.app), slog.String("ver", h.ver))

	return h.Handler.Handle(ctx, r)
}

// WithAttrs returns a ContextHandler whose embedded handler has the given attributes added,
// so the context enrichment survives slog.Logger.With.
func (h ContextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	h.Handler = h.Handler.WithAttrs(attrs)

	return h
}

// WithGroup returns a ContextHandler whose embedded handler starts the given group,
// so the context enrichment survives slog.Logger.WithGroup.
func (h ContextHandler) WithGroup(name string) slog.Handler {
	h.Handler = h.Handler.WithGroup(name)

	return h
}

// initLogger sets the default slog logger. Logs are written to w (stderr in the CLI) so stdout
// stays clean for command output. It returns an error if the log level is not recognized.
func initLogger(w io.Writer, cfg *appConfig, build BuildInfo) error {
	var logLevel slog.Level
	if err := logLevel.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		return fmt.Errorf("invalid log level %q: %w", cfg.LogLevel, err)
	}

	options := &slog.HandlerOptions{
		Level: logLevel,
	}

	var logHandler slog.Handler
	if cfg.LogText {
		logHandler = slog.NewTextHandler(w, options)
	} else {
		logHandler = slog.NewJSONHandler(w, options)
	}

	slog.SetDefault(slog.New(ContextHandler{
		Handler: logHandler,
		ver:     build.Version,
		app:     build.AppName,
	}))

	return nil
}
