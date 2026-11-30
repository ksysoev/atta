package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ksysoev/atta/pkg/core"
)

// readyQuery selects the open tasks with no blocker and no child that is not done, most urgent
// first, then oldest first; %s is replaced by extra conditions.
const readyQuery = `SELECT ` + taskColumns + ` FROM tasks t
	WHERE t.status = 'open'
	AND NOT EXISTS (SELECT 1 FROM deps d JOIN tasks b ON b.id = d.blocker_id
		WHERE d.blocked_id = t.id AND b.status != 'done')
	AND NOT EXISTS (SELECT 1 FROM tasks c WHERE c.parent_id = t.id AND c.status != 'done')
	%s
	ORDER BY t.priority, t.created_at, t.rowid`

// cycleQuery reports whether the first task waits on the second, transitively: a task waits on
// itself, on its blockers (via the deps_blocked index) and on its children (via tasks_parent).
// UNION drops tasks already visited, and the walk stops at the first match.
const cycleQuery = `WITH RECURSIVE waits (id) AS (
		SELECT ?
		UNION
		SELECT d.blocker_id FROM waits JOIN deps d ON d.blocked_id = waits.id
		UNION
		SELECT t.id FROM waits JOIN tasks t ON t.parent_id = waits.id
	)
	SELECT EXISTS (SELECT 1 FROM waits WHERE id = ? LIMIT 1)`

// dependencyPayload is the JSON payload of a dependency_added event.
type dependencyPayload struct {
	Blocker core.ID `json:"blocker"`
}

// execer is satisfied by *sql.DB and *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// AddDependency records that blocker blocks blocked, with a dependency_added event on blocked,
// in one transaction. It returns a core.ErrNotFound error if either task does not exist and a
// core.ErrConflict error if blocker already waits on blocked, or is blocked (see
// core.NewDependencyCycleError); in both cases nothing is stored. An existing dependency is left as it is.
func (r *Repo) AddDependency(ctx context.Context, blocker, blocked core.ID) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	for _, id := range []core.ID{blocker, blocked} {
		if err := mustExist(ctx, tx, id); err != nil {
			return err
		}
	}

	// Walk what blocker waits on (its blockers and children, transitively); reaching blocked means
	// the new dependency would make the two wait on each other.
	var cycle bool

	err = tx.QueryRowContext(ctx, cycleQuery, string(blocker), string(blocked)).Scan(&cycle)
	if err != nil {
		return fmt.Errorf("failed to check for a dependency cycle: %w", err)
	}

	if cycle {
		return core.NewDependencyCycleError(blocker, blocked)
	}

	if err := insertDependency(ctx, tx, blocker, blocked, core.AgentID(ctx), time.Now().UnixMilli()); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit dependency: %w", err)
	}

	return nil
}

// ListDependencies returns every dependency, ordered by the creation order of the blocked task,
// then of the blocker.
func (r *Repo) ListDependencies(ctx context.Context) ([]core.Dependency, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT d.blocker_id, d.blocked_id FROM deps d
		JOIN tasks bd ON bd.id = d.blocked_id
		JOIN tasks br ON br.id = d.blocker_id
		ORDER BY bd.rowid, br.rowid`)
	if err != nil {
		return nil, fmt.Errorf("failed to query dependencies: %w", err)
	}

	defer func() { _ = rows.Close() }()

	deps := []core.Dependency{}

	for rows.Next() {
		var dep core.Dependency
		if err := rows.Scan(&dep.Blocker, &dep.Blocked); err != nil {
			return nil, fmt.Errorf("failed to read dependency: %w", err)
		}

		deps = append(deps, dep)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read dependencies: %w", err)
	}

	return deps, nil
}

// ReadyTasks returns the open tasks whose blockers and children are all done and that match f,
// ordered by priority (most urgent first), then creation time, then creation order.
func (r *Repo) ReadyTasks(ctx context.Context, f core.ReadyFilter) ([]core.Task, error) {
	if f.Label == "" {
		return r.queryTasks(ctx, fmt.Sprintf(readyQuery, ""))
	}

	return r.queryTasks(ctx, fmt.Sprintf(readyQuery, `AND EXISTS (SELECT 1 FROM json_each(t.labels) WHERE value = ?)`), f.Label)
}

// insertDependency stores the dependency, if it is new, with a dependency_added event on blocked
// at now (unix ms). Both tasks must exist.
func insertDependency(ctx context.Context, tx execer, blocker, blocked core.ID, actor string, now int64) error {
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO deps (blocker_id, blocked_id) VALUES (?, ?)`,
		string(blocker), string(blocked))
	if err != nil {
		return fmt.Errorf("failed to insert dependency: %w", err)
	}

	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to insert dependency: %w", err)
	}

	if n == 0 {
		return nil
	}

	payload, err := json.Marshal(dependencyPayload{Blocker: blocker})
	if err != nil {
		return fmt.Errorf("failed to encode event payload: %w", err)
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO events (task_id, kind, actor, payload, at) VALUES (?, ?, ?, ?, ?)`,
		string(blocked), string(core.EventDependencyAdded), actor, string(payload), now)
	if err != nil {
		return fmt.Errorf("failed to insert dependency_added event: %w", err)
	}

	return nil
}
