package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ksysoev/atta/pkg/core"
	"github.com/ksysoev/atta/pkg/repo/repotest"
)

// openTemp initialises and opens a queue in a new temp dir; the Repo is closed when the test ends.
func openTemp(t *testing.T) (*Repo, Config) {
	t.Helper()

	cfg := Config{Dir: filepath.Join(t.TempDir(), DefaultDir)}

	_, err := Init(context.Background(), cfg, core.DefaultQueue)
	require.NoError(t, err)

	repo, err := Open(context.Background(), cfg, core.DefaultQueue)
	require.NoError(t, err)

	t.Cleanup(func() { assert.NoError(t, repo.Close()) })

	return repo, cfg
}

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) repotest.Store {
		t.Helper()

		repo, _ := openTemp(t)

		return repo
	})
}

func TestPath(t *testing.T) {
	tests := []struct {
		name  string
		dir   string
		queue string
		want  string
	}{
		{name: "default queue", dir: ".atta", queue: "atta", want: filepath.Join(".atta", "atta.db")},
		{name: "named queue", dir: ".atta", queue: "review", want: filepath.Join(".atta", "review.db")},
		{name: "custom dir", dir: "queues", queue: "x", want: filepath.Join("queues", "x.db")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, Path(Config{Dir: tt.dir}, tt.queue))
		})
	}
}

func TestInit(t *testing.T) {
	ctx := context.Background()
	cfg := Config{Dir: filepath.Join(t.TempDir(), "nested", DefaultDir)}

	created, err := Init(ctx, cfg, "review")
	require.NoError(t, err)
	assert.True(t, created)
	assert.FileExists(t, filepath.Join(cfg.Dir, "review.db"))

	repo, err := Open(ctx, cfg, "review")
	require.NoError(t, err)

	task, err := repo.CreateTask(ctx, &core.NewTask{Title: "Keep me"})
	require.NoError(t, err)
	require.NoError(t, repo.Close())

	created, err = Init(ctx, cfg, "review")
	require.NoError(t, err)
	assert.False(t, created, "second init reports the existing database")

	repo, err = Open(ctx, cfg, "review")
	require.NoError(t, err)

	t.Cleanup(func() { assert.NoError(t, repo.Close()) })

	got, err := repo.GetTask(ctx, task.ID)
	require.NoError(t, err)
	assert.Equal(t, task, got, "second init keeps data")
}

func TestInitOpenErrors(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		call    func(cfg Config) error
		wantErr error
		name    string
	}{
		{
			name: "open missing queue",
			call: func(cfg Config) error {
				_, err := Open(ctx, cfg, "missing")
				return err
			},
			wantErr: core.ErrQueueNotFound,
		},
		{
			name: "open invalid queue name",
			call: func(cfg Config) error {
				_, err := Open(ctx, cfg, "Bad Name")
				return err
			},
			wantErr: core.ErrInvalid,
		},
		{
			name: "init invalid queue name",
			call: func(cfg Config) error {
				_, err := Init(ctx, cfg, "../escape")
				return err
			},
			wantErr: core.ErrInvalid,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{Dir: t.TempDir()}

			require.ErrorIs(t, tt.call(cfg), tt.wantErr)

			entries, err := os.ReadDir(cfg.Dir)
			require.NoError(t, err)
			assert.Empty(t, entries, "no database file is created")
		})
	}
}

func TestConnectionSettings(t *testing.T) {
	repo, _ := openTemp(t)
	ctx := context.Background()

	tests := []struct {
		pragma string
		want   string
	}{
		{pragma: "journal_mode", want: "wal"},
		{pragma: "foreign_keys", want: "1"},
		{pragma: "busy_timeout", want: "5000"},
		{pragma: "synchronous", want: "1"}, // NORMAL
		{pragma: "user_version", want: "1"},
	}

	for _, tt := range tests {
		t.Run(tt.pragma, func(t *testing.T) {
			var got string
			require.NoError(t, repo.db.QueryRowContext(ctx, "PRAGMA "+tt.pragma).Scan(&got))
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	repo, _ := openTemp(t)
	ctx := context.Background()

	require.NoError(t, migrate(ctx, repo.db))
	require.NoError(t, migrate(ctx, repo.db))

	var version int
	require.NoError(t, repo.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version))

	list, err := listMigrations()
	require.NoError(t, err)
	require.NotEmpty(t, list)
	assert.Equal(t, list[len(list)-1].version, version)
}

func TestConcurrentCreate(t *testing.T) {
	_, cfg := openTemp(t)
	ctx := context.Background()

	const workers, perWorker = 4, 10

	var wg sync.WaitGroup

	errs := make(chan error, workers*perWorker)

	for range workers {
		wg.Go(func() {
			// Each worker has its own connection pool, like a separate atta process.
			repo, err := Open(ctx, cfg, core.DefaultQueue)
			if err != nil {
				errs <- err
				return
			}

			defer func() { _ = repo.Close() }()

			for range perWorker {
				_, err := repo.CreateTask(ctx, &core.NewTask{Title: "t"})
				errs <- err
			}
		})
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		require.NoError(t, err)
	}

	repo, err := Open(ctx, cfg, core.DefaultQueue)
	require.NoError(t, err)

	t.Cleanup(func() { assert.NoError(t, repo.Close()) })

	tasks, err := repo.ListTasks(ctx, core.Filter{})
	require.NoError(t, err)
	require.Len(t, tasks, workers*perWorker)

	seen := make(map[core.ID]bool, len(tasks))
	for i := range tasks {
		assert.False(t, seen[tasks[i].ID], "duplicate id %s", tasks[i].ID)
		seen[tasks[i].ID] = true
	}
}
