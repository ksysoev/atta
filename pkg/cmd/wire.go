package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ksysoev/atta/pkg/core"
	"github.com/ksysoev/atta/pkg/repo/memory"
	"github.com/ksysoev/atta/pkg/repo/sqlite"
)

// memoryLocation is reported as the location of a queue kept in memory.
const memoryLocation = "memory"

// safeShellChars are the characters shellQuote leaves unquoted.
const safeShellChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-./:"

// openService builds the core service on the backend selected by cfg.Store.Type, for the queue
// cfg.QueueName. The returned func releases the backend and must be called when done.
// It returns a usage error for an invalid queue name, a plain error for an unknown store type
// (a configuration problem, not a command-line one), and an error with a hint to
// run init when the queue does not exist.
func openService(ctx context.Context, cfg *appConfig) (svc *core.Service, closeFn func() error, err error) {
	if err := core.ValidateQueueName(cfg.QueueName); err != nil {
		return nil, nil, NewUsageError(err)
	}

	switch cfg.Store.Type {
	case storeSQLite:
		repo, err := sqlite.Open(ctx, cfg.Store.SQLite, cfg.QueueName)
		if errors.Is(err, core.ErrQueueNotFound) {
			return nil, nil, fmt.Errorf("%w; to create it, run: %s", err, initHint(cfg))
		}

		if err != nil {
			return nil, nil, fmt.Errorf("failed to open queue: %w", err)
		}

		return core.New(repo), repo.Close, nil
	case storeMemory:
		return core.New(memory.New()), func() error { return nil }, nil
	default:
		return nil, nil, fmt.Errorf("unknown store type %q (want %s or %s)", cfg.Store.Type, storeSQLite, storeMemory)
	}
}

// initQueue creates the queue cfg.QueueName on the configured backend if it does not exist.
// It reports whether the queue was created and where it is stored.
func initQueue(ctx context.Context, cfg *appConfig) (created bool, location string, err error) {
	if err := core.ValidateQueueName(cfg.QueueName); err != nil {
		return false, "", NewUsageError(err)
	}

	switch cfg.Store.Type {
	case storeSQLite:
		created, err := sqlite.Init(ctx, cfg.Store.SQLite, cfg.QueueName)
		if err != nil {
			return false, "", fmt.Errorf("failed to init queue: %w", err)
		}

		return created, sqlite.Path(cfg.Store.SQLite, cfg.QueueName), nil
	case storeMemory:
		// A memory queue lives only as long as the process, so it is always new.
		return true, memoryLocation, nil
	default:
		return false, "", fmt.Errorf("unknown store type %q (want %s or %s)", cfg.Store.Type, storeSQLite, storeMemory)
	}
}

// initHint returns the command that creates the queue selected by cfg. It repeats --config when
// the flag was given and --queue when the queue is not the default one.
func initHint(cfg *appConfig) string {
	hint := "atta"

	if cfg.explicitFile != "" {
		hint += " --config " + shellQuote(cfg.explicitFile)
	}

	if cfg.QueueName != core.DefaultQueue {
		hint += " --queue " + cfg.QueueName
	}

	return hint + " init"
}

// shellQuote returns s unchanged when it is safe to paste into a POSIX shell, otherwise in single
// quotes; an embedded single quote ends the quoting, is escaped with a backslash and reopens it.
func shellQuote(s string) string {
	if s != "" && strings.Trim(s, safeShellChars) == "" {
		return s
	}

	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
