// Package sqlite is atta's default storage backend. Each queue is one SQLite database file,
// <dir>/<queue>.db, opened in WAL mode so many atta processes can share it; every state change
// runs in one short BEGIN IMMEDIATE transaction. The schema is created and upgraded by embedded
// migrations versioned with PRAGMA user_version.
package sqlite

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver

	"github.com/ksysoev/atta/pkg/core"
)

// DefaultDir is the directory that holds queue databases when none is configured.
const DefaultDir = ".atta"

// dsnOptions are applied to every connection: pragmas are per connection in SQLite, and
// _txlock=immediate makes every BeginTx a BEGIN IMMEDIATE, so writers queue up on the
// database lock up front instead of failing on lock upgrade.
const dsnOptions = "?_pragma=busy_timeout(5000)" +
	"&_pragma=journal_mode(WAL)" +
	"&_pragma=foreign_keys(1)" +
	"&_pragma=synchronous(NORMAL)" +
	"&_txlock=immediate"

//go:embed migrations/*.sql
var migrations embed.FS

// Config configures the SQLite backend.
type Config struct {
	// Dir is the directory that holds one <queue>.db file per queue.
	Dir string `mapstructure:"dir"`
}

// Repo stores tasks and events in one SQLite database. It is safe for concurrent use.
type Repo struct {
	db *sql.DB
}

// New returns a Repo that uses db, which must already be migrated.
func New(db *sql.DB) *Repo {
	return &Repo{db: db}
}

// Path returns the database file of the named queue.
func Path(cfg Config, queue string) string {
	return filepath.Join(cfg.Dir, queue+".db")
}

// Init creates the database of the named queue, with its directory, if it does not exist, and
// brings its schema up to date. It reports whether the file was created; an existing database
// keeps its data. It returns an ErrInvalid error for an invalid queue name.
func Init(ctx context.Context, cfg Config, queue string) (created bool, err error) {
	if err := core.ValidateQueueName(queue); err != nil {
		return false, err
	}

	path := Path(cfg, queue)

	_, statErr := os.Stat(path)
	if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
		return false, fmt.Errorf("failed to check database %s: %w", path, statErr)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return false, fmt.Errorf("failed to create directory for %s: %w", path, err)
	}

	db, err := openDB(ctx, path)
	if err != nil {
		return false, err
	}

	if err := db.Close(); err != nil {
		return false, fmt.Errorf("failed to close database %s: %w", path, err)
	}

	return statErr != nil, nil
}

// Open opens the existing database of the named queue and brings its schema up to date.
// It returns an ErrQueueNotFound error if the database does not exist and an ErrInvalid error
// for an invalid queue name. The caller must Close the Repo.
func Open(ctx context.Context, cfg Config, queue string) (*Repo, error) {
	if err := core.ValidateQueueName(queue); err != nil {
		return nil, err
	}

	path := Path(cfg, queue)

	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, core.NewQueueNotFoundError(queue)
		}

		return nil, fmt.Errorf("failed to check database %s: %w", path, err)
	}

	db, err := openDB(ctx, path)
	if err != nil {
		return nil, err
	}

	return New(db), nil
}

// Close closes the database.
func (r *Repo) Close() error {
	if err := r.db.Close(); err != nil {
		return fmt.Errorf("failed to close database: %w", err)
	}

	return nil
}

// openDB opens the database file at path, creating it if needed, and migrates it.
func openDB(ctx context.Context, path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+path+dsnOptions)
	if err != nil {
		return nil, fmt.Errorf("failed to open database %s: %w", path, err)
	}

	if err := migrate(ctx, db); err != nil {
		_ = db.Close()

		return nil, fmt.Errorf("failed to migrate database %s: %w", path, err)
	}

	return db, nil
}

// migration is one embedded schema change; version is the number its file name starts with.
type migration struct {
	name    string
	version int
}

// listMigrations returns the embedded migrations ordered by version.
func listMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		return nil, fmt.Errorf("failed to list migrations: %w", err)
	}

	list := make([]migration, 0, len(entries))

	for _, entry := range entries {
		prefix, _, _ := strings.Cut(entry.Name(), "_")

		version, err := strconv.Atoi(prefix)
		if err != nil {
			return nil, fmt.Errorf("migration %s has no version prefix: %w", entry.Name(), err)
		}

		list = append(list, migration{name: entry.Name(), version: version})
	}

	sort.Slice(list, func(i, j int) bool { return list[i].version < list[j].version })

	return list, nil
}

// migrate applies the migrations newer than the database's user_version in one transaction,
// so concurrent processes opening a new database apply each migration exactly once.
func migrate(ctx context.Context, db *sql.DB) error {
	list, err := listMigrations()
	if err != nil {
		return err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	var current int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("failed to read schema version: %w", err)
	}

	for _, m := range list {
		if m.version <= current {
			continue
		}

		script, err := migrations.ReadFile("migrations/" + m.name)
		if err != nil {
			return fmt.Errorf("failed to read migration %s: %w", m.name, err)
		}

		if _, err := tx.ExecContext(ctx, string(script)); err != nil {
			return fmt.Errorf("failed to apply migration %s: %w", m.name, err)
		}

		// PRAGMA does not accept bound parameters; version is an integer parsed above.
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
			return fmt.Errorf("failed to set schema version %d: %w", m.version, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit migrations: %w", err)
	}

	return nil
}
