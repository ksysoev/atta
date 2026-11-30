package cmd

import (
	"context"
	"fmt"
	"io"
	"log/slog"

	"github.com/ksysoev/atta/pkg/core"
)

// ContextHandler is a slog.Handler that enriches every record with the application name and
// version, and with the agent and claim identities stored in the record's context. These
// attributes are always added at the top level, even when the logger was derived with
// slog.Logger.WithGroup.
type ContextHandler struct {
	base slog.Handler
	// derived is base with every derive step applied; used for records without context attributes.
	derived slog.Handler
	// derive replays the WithAttrs and WithGroup calls made on this handler, in order,
	// on top of base once the context attributes are added.
	derive []func(slog.Handler) slog.Handler
}

// NewContextHandler returns a ContextHandler that writes through h and tags each record with
// app and ver.
func NewContextHandler(h slog.Handler, app, ver string) *ContextHandler {
	base := h.WithAttrs([]slog.Attr{slog.String("app", app), slog.String("ver", ver)})

	return &ContextHandler{base: base, derived: base}
}

// Enabled reports whether the underlying handler handles records at the given level.
func (h *ContextHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.base.Enabled(ctx, level)
}

// Handle adds "agent_id" and "claim_id" from ctx when present, then writes the record through
// the underlying handler with the attributes and groups added by WithAttrs and WithGroup.
// It returns the error of the underlying handler.
//
//nolint:gocritic // slog.Handler requires slog.Record to be passed by value
func (h *ContextHandler) Handle(ctx context.Context, r slog.Record) error {
	var ctxAttrs []slog.Attr
	if agentID := core.AgentID(ctx); agentID != "" {
		ctxAttrs = append(ctxAttrs, slog.String("agent_id", agentID))
	}

	if claimID := core.ClaimID(ctx); claimID != "" {
		ctxAttrs = append(ctxAttrs, slog.String("claim_id", claimID))
	}

	if len(ctxAttrs) == 0 {
		return h.derived.Handle(ctx, r)
	}

	handler := h.base.WithAttrs(ctxAttrs)
	for _, derive := range h.derive {
		handler = derive(handler)
	}

	return handler.Handle(ctx, r)
}

// WithAttrs returns a ContextHandler that adds attrs to every record.
func (h *ContextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}

	return h.with(func(next slog.Handler) slog.Handler { return next.WithAttrs(attrs) })
}

// WithGroup returns a ContextHandler that puts the record's own attributes in the named group.
func (h *ContextHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}

	return h.with(func(next slog.Handler) slog.Handler { return next.WithGroup(name) })
}

// with returns a copy of h with one more derivation step.
func (h *ContextHandler) with(step func(slog.Handler) slog.Handler) *ContextHandler {
	derive := make([]func(slog.Handler) slog.Handler, 0, len(h.derive)+1)
	derive = append(derive, h.derive...)

	return &ContextHandler{base: h.base, derived: step(h.derived), derive: append(derive, step)}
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

	slog.SetDefault(slog.New(NewContextHandler(logHandler, build.AppName, build.Version)))

	return nil
}
