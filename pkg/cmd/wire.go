package cmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/ksysoev/atta/pkg/core"
	"github.com/ksysoev/atta/pkg/repo/memory"
	"github.com/ksysoev/atta/pkg/repo/sqlite"
)

// memoryLocation is reported as the location of a queue kept in memory.
const memoryLocation = "memory"

// openService builds the core service on the backend selected by cfg.Store.Type, for the queue
// cfg.QueueName. The returned func releases the backend and must be called when done.
// It returns a usage error for an invalid queue name or store type, and an error with a hint to
// run init when the queue does not exist.
func openService(ctx context.Context, cfg *appConfig) (svc *core.Service, closeFn func() error, err error) {
	if err := core.ValidateQueueName(cfg.QueueName); err != nil {
		return nil, nil, NewUsageError(err)
	}

	switch cfg.Store.Type {
	case storeSQLite:
		repo, err := sqlite.Open(ctx, cfg.Store.SQLite, cfg.QueueName)
		if errors.Is(err, core.ErrQueueNotFound) {
			return nil, nil, fmt.Errorf("%w; run '%s' to create it", err, initHint(cfg.QueueName))
		}

		if err != nil {
			return nil, nil, fmt.Errorf("failed to open queue: %w", err)
		}

		return core.New(repo), repo.Close, nil
	case storeMemory:
		return core.New(memory.New()), func() error { return nil }, nil
	default:
		return nil, nil, NewUsageError(fmt.Errorf("unknown store type %q (want %s or %s)", cfg.Store.Type, storeSQLite, storeMemory))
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
		return false, "", NewUsageError(fmt.Errorf("unknown store type %q (want %s or %s)", cfg.Store.Type, storeSQLite, storeMemory))
	}
}

// initHint returns the command that creates the named queue.
func initHint(queue string) string {
	if queue == core.DefaultQueue {
		return "atta init"
	}

	return "atta --queue " + queue + " init"
}
