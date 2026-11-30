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
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	sqlitedrv "modernc.org/sqlite" // also registers the "sqlite" database/sql driver
	sqlite3 "modernc.org/sqlite/lib"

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
// brings its schema up to date. It reports whether this call created the schema, decided inside
// the migration transaction, so of several concurrent calls exactly one reports created; an
// existing database keeps its data. It returns an ErrInvalid error for an invalid queue name.
func Init(ctx context.Context, cfg Config, queue string) (created bool, err error) {
	if err := core.ValidateQueueName(queue); err != nil {
		return false, err
	}

	path := Path(cfg, queue)

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return false, fmt.Errorf("failed to create directory for %s: %w", path, err)
	}

	db, created, err := openDB(ctx, path, true)
	if err != nil {
		return false, err
	}

	if err := db.Close(); err != nil {
		return false, fmt.Errorf("failed to close database %s: %w", path, err)
	}

	return created, nil
}

// Open opens the existing database of the named queue and brings its schema up to date.
// It returns an ErrQueueNotFound error if the database does not exist and an ErrInvalid error
// for an invalid queue name. The caller must Close the Repo.
func Open(ctx context.Context, cfg Config, queue string) (*Repo, error) {
	if err := core.ValidateQueueName(queue); err != nil {
		return nil, err
	}

	path := Path(cfg, queue)

	// mode=rw never creates the file, so a missing queue fails to open instead of being created.
	db, _, err := openDB(ctx, path, false)
	if err != nil {
		if missingDB(err, path) {
			return nil, core.NewQueueNotFoundError(queue, absPath(path))
		}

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

// openDB opens the database file at path and migrates it. When create is true a missing file is
// created; otherwise opening a missing file fails with SQLITE_CANTOPEN. It reports whether the
// schema was created by this call.
func openDB(ctx context.Context, path string, create bool) (db *sql.DB, created bool, err error) {
	dsn, err := fileURI(path)
	if err != nil {
		return nil, false, err
	}

	dsn += dsnOptions
	if !create {
		dsn += "&mode=rw"
	}

	db, err = sql.Open("sqlite", dsn)
	if err != nil {
		return nil, false, fmt.Errorf("failed to open database %s: %w", path, err)
	}

	created, err = migrate(ctx, db)
	if err != nil {
		_ = db.Close()

		return nil, false, fmt.Errorf("failed to migrate database %s: %w", path, err)
	}

	return db, created, nil
}

// missingDB reports whether err is SQLite failing to open the database because the file at path
// does not exist, as opposed to, e.g., a permission problem.
func missingDB(err error, path string) bool {
	sqliteErr, ok := errors.AsType[*sqlitedrv.Error](err)
	if !ok || sqliteErr.Code()&0xff != sqlite3.SQLITE_CANTOPEN {
		return false
	}

	_, statErr := os.Stat(path)

	return errors.Is(statErr, fs.ErrNotExist)
}

// absPath returns path made absolute, or path itself if that fails.
func absPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}

	return abs
}

// fileURI returns path as an absolute SQLite "file:" URI. Characters that are special in a URI,
// such as '#', '?' and '%', are percent-encoded, and SQLite decodes them back, so the database
// is always opened at path.
func fileURI(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("failed to resolve database path %s: %w", path, err)
	}

	abs = filepath.ToSlash(abs)
	if !strings.HasPrefix(abs, "/") {
		abs = "/" + abs // a Windows drive path, e.g. C:/x, becomes file:///C:/x
	}

	return (&url.URL{Scheme: "file", Path: abs}).String(), nil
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
// so concurrent processes opening a new database apply each migration exactly once. An
// up-to-date database is only read, so opening it never waits for the write lock. It reports
// whether it created the schema (user_version was 0 inside the transaction), and returns an
// error without changing anything if the database was written by a newer atta with migrations
// this one lacks.
func migrate(ctx context.Context, db *sql.DB) (created bool, err error) {
	list, err := listMigrations()
	if err != nil {
		return false, err
	}

	newest := 0
	if len(list) > 0 {
		newest = list[len(list)-1].version
	}

	current, err := schemaVersion(ctx, db, newest)
	if err != nil || current == newest {
		return false, err
	}

	// BeginTx is BEGIN IMMEDIATE (see dsnOptions), so the version is read again under the write
	// lock: another process may have migrated the database in the meantime.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("failed to begin transaction: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	current, err = schemaVersion(ctx, tx, newest)
	if err != nil {
		return false, err
	}

	for _, m := range list {
		if m.version <= current {
			continue
		}

		script, err := migrations.ReadFile("migrations/" + m.name)
		if err != nil {
			return false, fmt.Errorf("failed to read migration %s: %w", m.name, err)
		}

		if _, err := tx.ExecContext(ctx, string(script)); err != nil {
			return false, fmt.Errorf("failed to apply migration %s: %w", m.name, err)
		}

		// PRAGMA does not accept bound parameters; version is an integer parsed above.
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
			return false, fmt.Errorf("failed to set schema version %d: %w", m.version, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("failed to commit migrations: %w", err)
	}

	return current == 0, nil
}

// querier is satisfied by *sql.DB and *sql.Tx.
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// schemaVersion returns the database's user_version, or an error if it is newer than newest,
// the newest migration this binary knows.
func schemaVersion(ctx context.Context, q querier, newest int) (int, error) {
	var current int
	if err := q.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return 0, fmt.Errorf("failed to read schema version: %w", err)
	}

	if current > newest {
		return 0, fmt.Errorf("database schema v%d is newer than this atta supports (v%d)", current, newest)
	}

	return current, nil
}
