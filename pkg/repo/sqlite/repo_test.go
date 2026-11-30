package sqlite

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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
	}, setStatus)
}

// setStatus sets the status of a task in a SQLite Repo; no Repo method changes status yet.
func setStatus(t *testing.T, s repotest.Store, id core.ID, status core.Status) {
	t.Helper()

	r, ok := s.(*Repo)
	require.True(t, ok, "store is a *Repo")

	res, err := r.db.ExecContext(context.Background(), `UPDATE tasks SET status = ? WHERE id = ?`, string(status), string(id))
	require.NoError(t, err)

	n, err := res.RowsAffected()
	require.NoError(t, err)
	require.Equal(t, int64(1), n, "task %s exists", id)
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

func TestOpenMissingQueue(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		setup func(t *testing.T, cfg Config)
		name  string
	}{
		{name: "dir does not exist"},
		{
			name: "dir exists without the file",
			setup: func(t *testing.T, cfg Config) {
				t.Helper()
				require.NoError(t, os.MkdirAll(cfg.Dir, 0o750))
			},
		},
		{
			name: "another queue exists",
			setup: func(t *testing.T, cfg Config) {
				t.Helper()

				_, err := Init(ctx, cfg, "other")
				require.NoError(t, err)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{Dir: filepath.Join(t.TempDir(), DefaultDir)}
			if tt.setup != nil {
				tt.setup(t, cfg)
			}

			_, err := Open(ctx, cfg, "review")
			require.ErrorIs(t, err, core.ErrQueueNotFound)

			abs, absErr := filepath.Abs(Path(cfg, "review"))
			require.NoError(t, absErr)
			assert.Contains(t, err.Error(), abs)

			assert.NoFileExists(t, Path(cfg, "review"), "Open never creates the database")
		})
	}
}

func TestOpenDoesNotCreateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")

	// openDB without create is what Open uses; calling it directly skips no check.
	db, _, err := openDB(context.Background(), path, false)
	if db != nil {
		_ = db.Close()
	}

	require.Error(t, err)
	assert.True(t, missingDB(err, path), "error is SQLITE_CANTOPEN: %v", err)
	assert.NoFileExists(t, path)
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
		{pragma: "user_version", want: "2"},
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

	for range 2 {
		created, err := migrate(ctx, repo.db)
		require.NoError(t, err)
		assert.False(t, created, "a migrated database is not created again")
	}

	var version int
	require.NoError(t, repo.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version))

	list, err := listMigrations()
	require.NoError(t, err)
	require.NotEmpty(t, list)
	assert.Equal(t, list[len(list)-1].version, version)
}

func TestMigrateUpgradesV1(t *testing.T) {
	repo, cfg := openTemp(t)
	ctx := context.Background()

	task, err := repo.CreateTask(ctx, &core.NewTask{Title: "Keep me"})
	require.NoError(t, err)

	// Turn the database back into a v1 one, as written by an atta without dependencies.
	_, err = repo.db.ExecContext(ctx, `DROP TABLE deps; PRAGMA user_version = 1`)
	require.NoError(t, err)
	require.NoError(t, repo.Close())

	upgraded, err := Open(ctx, cfg, core.DefaultQueue)
	require.NoError(t, err)

	t.Cleanup(func() { assert.NoError(t, upgraded.Close()) })

	var version int
	require.NoError(t, upgraded.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version))
	assert.Equal(t, 2, version)

	got, err := upgraded.GetTask(ctx, task.ID)
	require.NoError(t, err)
	assert.Equal(t, task, got, "an upgrade keeps data")

	other, err := upgraded.CreateTask(ctx, &core.NewTask{Title: "Blocker", Blocks: []core.ID{task.ID}})
	require.NoError(t, err)

	deps, err := upgraded.ListDependencies(ctx)
	require.NoError(t, err)
	assert.Equal(t, []core.Dependency{{Blocker: other.ID, Blocked: task.ID}}, deps)
}

func TestCycleQueryUsesIndexes(t *testing.T) {
	repo, _ := openTemp(t)
	ctx := context.Background()

	rows, err := repo.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+cycleQuery, "T-0001", "T-0002")
	require.NoError(t, err)

	defer func() { assert.NoError(t, rows.Close()) }()

	var plan []string

	for rows.Next() {
		var (
			id, parent, unused int
			detail             string
		)

		require.NoError(t, rows.Scan(&id, &parent, &unused, &detail))
		plan = append(plan, detail)
	}

	require.NoError(t, rows.Err())
	t.Logf("plan:\n%s", strings.Join(plan, "\n"))

	joined := strings.Join(plan, "\n")
	assert.Contains(t, joined, "INDEX deps_blocked (blocked_id=?)", "blockers are found through deps_blocked")
	assert.Contains(t, joined, "INDEX tasks_parent (parent_id=?)", "children are found through tasks_parent")
	assert.NotContains(t, joined, "SCAN d", "deps is never scanned")
	assert.NotContains(t, joined, "SCAN t", "tasks is never scanned")
}

func TestMigrateRejectsNewerSchema(t *testing.T) {
	repo, cfg := openTemp(t)
	ctx := context.Background()

	list, err := listMigrations()
	require.NoError(t, err)

	newer := list[len(list)-1].version + 1
	_, err = repo.db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", newer))
	require.NoError(t, err)

	want := fmt.Sprintf("database schema v%d is newer than this atta supports (v%d)", newer, newer-1)

	tests := []struct {
		call func() error
		name string
	}{
		{
			name: "migrate",
			call: func() error {
				_, err := migrate(ctx, repo.db)
				return err
			},
		},
		{
			name: "open",
			call: func() error {
				_, err := Open(ctx, cfg, core.DefaultQueue)
				return err
			},
		},
		{
			name: "init",
			call: func() error {
				_, err := Init(ctx, cfg, core.DefaultQueue)
				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			require.Error(t, err)
			assert.Contains(t, err.Error(), want)
		})
	}

	var version int
	require.NoError(t, repo.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version))
	assert.Equal(t, newer, version, "the newer schema version is left alone")
}

func TestSpecialCharactersInDir(t *testing.T) {
	tests := []struct {
		name string
		dir  string
	}{
		{name: "hash", dir: "a#b"},
		{name: "question mark", dir: "a?b"},
		{name: "percent", dir: "a%41b"},
		{name: "space", dir: "a b"},
		{name: "all", dir: "x#y?z%25w"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			cfg := Config{Dir: filepath.Join(root, tt.dir)}
			ctx := context.Background()

			created, err := Init(ctx, cfg, "review")
			require.NoError(t, err)
			assert.True(t, created)
			assert.FileExists(t, Path(cfg, "review"))

			repo, err := Open(ctx, cfg, "review")
			require.NoError(t, err)

			_, err = repo.CreateTask(ctx, &core.NewTask{Title: "x"})
			require.NoError(t, err)
			require.NoError(t, repo.Close())

			entries, err := os.ReadDir(root)
			require.NoError(t, err)
			require.Len(t, entries, 1, "nothing is written outside the configured dir")
			assert.Equal(t, tt.dir, entries[0].Name())

			files, err := os.ReadDir(cfg.Dir)
			require.NoError(t, err)

			for _, f := range files {
				assert.Contains(t, f.Name(), "review.db", "unexpected file %s", f.Name())
			}
		})
	}
}

func TestOpenDoesNotWaitForWriteLock(t *testing.T) {
	writer, cfg := openTemp(t)

	task, err := writer.CreateTask(context.Background(), &core.NewTask{Title: "x"})
	require.NoError(t, err)

	// Another process holds the write lock (BeginTx is BEGIN IMMEDIATE) for the whole test.
	tx, err := writer.db.BeginTx(context.Background(), nil)
	require.NoError(t, err)

	t.Cleanup(func() { _ = tx.Rollback() })

	// busy_timeout is 5s, so an Open that needed the write lock would fail or take far longer.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	start := time.Now()

	repo, err := Open(ctx, cfg, core.DefaultQueue)
	require.NoError(t, err)

	t.Cleanup(func() { assert.NoError(t, repo.Close()) })

	got, err := repo.GetTask(ctx, task.ID)
	require.NoError(t, err)
	assert.Equal(t, task, got)
	assert.Less(t, time.Since(start), time.Second)
}

func TestConcurrentInit(t *testing.T) {
	cfg := Config{Dir: filepath.Join(t.TempDir(), DefaultDir)}
	ctx := context.Background()

	const workers = 8

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		created int
		errs    []error
	)

	for range workers {
		wg.Go(func() {
			ok, err := Init(ctx, cfg, core.DefaultQueue)

			mu.Lock()
			defer mu.Unlock()

			errs = append(errs, err)

			if ok {
				created++
			}
		})
	}

	wg.Wait()

	for _, err := range errs {
		require.NoError(t, err)
	}

	assert.Equal(t, 1, created, "exactly one concurrent init reports created")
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
