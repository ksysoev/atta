package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ksysoev/atta/pkg/core"
)

// taskColumns lists the tasks columns in the order scanTask reads them.
const taskColumns = `t.id, t.parent_id, t.title, t.body, t.goal, t.constraints, t.decisions, t.summary,
	t.status, t.priority, t.labels, t.created_by, t.created_at, t.updated_at`

// taskCounter is the counters row that allocates task IDs.
const taskCounter = "task"

// createdPayload is the JSON payload of a created event.
type createdPayload struct {
	Title    string  `json:"title"`
	ParentID core.ID `json:"parent_id,omitempty"`
}

// rowScanner is satisfied by *sql.Row and *sql.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

// CreateTask stores a new open task and its created event in one transaction, assigning the
// next ID from the queue's counter. In the same transaction it records that the task blocks each
// task in nt.Blocks, with a dependency_added event on each. It returns a core.ErrNotFound error,
// and stores nothing, if the parent or a blocked task does not exist.
func (r *Repo) CreateTask(ctx context.Context, nt *core.NewTask) (core.Task, error) {
	labels, err := json.Marshal(nonNil(nt.Labels))
	if err != nil {
		return core.Task{}, fmt.Errorf("failed to encode labels: %w", err)
	}

	payload, err := json.Marshal(createdPayload{Title: nt.Title, ParentID: nt.ParentID})
	if err != nil {
		return core.Task{}, fmt.Errorf("failed to encode event payload: %w", err)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return core.Task{}, fmt.Errorf("failed to begin transaction: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	var parent sql.NullString

	if nt.ParentID != "" {
		parent = sql.NullString{String: string(nt.ParentID), Valid: true}

		var exists int

		err := tx.QueryRowContext(ctx, `SELECT 1 FROM tasks WHERE id = ?`, parent.String).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return core.Task{}, core.NewTaskNotFoundError(nt.ParentID)
		}

		if err != nil {
			return core.Task{}, fmt.Errorf("failed to check parent task: %w", err)
		}
	}

	// Checked before the ID is allocated, so the new task can never be one of its blocked tasks.
	for _, blocked := range nt.Blocks {
		if err := mustExist(ctx, tx, blocked); err != nil {
			return core.Task{}, err
		}
	}

	var n int64

	err = tx.QueryRowContext(ctx, `INSERT INTO counters (name, value) VALUES (?, 1)
		ON CONFLICT (name) DO UPDATE SET value = value + 1
		RETURNING value`, taskCounter).Scan(&n)
	if err != nil {
		return core.Task{}, fmt.Errorf("failed to allocate task id: %w", err)
	}

	id := core.ID(fmt.Sprintf("T-%04d", n))
	now := time.Now().UnixMilli()

	_, err = tx.ExecContext(ctx, `INSERT INTO tasks
		(id, parent_id, title, body, goal, constraints, decisions, status, priority, labels, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(id), parent, nt.Title, nt.Body, nt.Goal, nt.Constraints, nt.Decisions,
		string(core.StatusOpen), nt.PriorityOrDefault(), string(labels), nt.Actor, now, now)
	if err != nil {
		return core.Task{}, fmt.Errorf("failed to insert task: %w", err)
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO events (task_id, kind, actor, payload, at) VALUES (?, ?, ?, ?, ?)`,
		string(id), string(core.EventCreated), nt.Actor, string(payload), now)
	if err != nil {
		return core.Task{}, fmt.Errorf("failed to insert created event: %w", err)
	}

	for _, blocked := range nt.Blocks {
		if err := insertDependency(ctx, tx, id, blocked, nt.Actor, now); err != nil {
			return core.Task{}, err
		}
	}

	task, err := scanTask(tx.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM tasks t WHERE t.id = ?`, string(id)))
	if err != nil {
		return core.Task{}, fmt.Errorf("failed to read created task: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return core.Task{}, fmt.Errorf("failed to commit task: %w", err)
	}

	return task, nil
}

// GetTask returns the task with the given ID, or a core.ErrNotFound error.
func (r *Repo) GetTask(ctx context.Context, id core.ID) (core.Task, error) {
	task, err := scanTask(r.db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM tasks t WHERE t.id = ?`, string(id)))
	if errors.Is(err, sql.ErrNoRows) {
		return core.Task{}, core.NewTaskNotFoundError(id)
	}

	if err != nil {
		return core.Task{}, fmt.Errorf("failed to get task %s: %w", id, err)
	}

	return task, nil
}

// ListTasks returns the tasks matching f in creation order.
func (r *Repo) ListTasks(ctx context.Context, f core.Filter) ([]core.Task, error) {
	query := `SELECT ` + taskColumns + ` FROM tasks t`
	args := make([]any, 0, len(f.Statuses))

	if len(f.Statuses) > 0 {
		marks := make([]string, 0, len(f.Statuses))
		for _, status := range f.Statuses {
			marks = append(marks, "?")
			args = append(args, string(status))
		}

		query += ` WHERE t.status IN (` + strings.Join(marks, ", ") + `)`
	}

	return r.queryTasks(ctx, query+` ORDER BY t.rowid`, args...)
}

// Ancestors returns the ancestors of the task, root first, excluding the task itself.
// It returns a core.ErrNotFound error if the task does not exist.
func (r *Repo) Ancestors(ctx context.Context, id core.ID) ([]core.Task, error) {
	if err := r.mustExist(ctx, id); err != nil {
		return nil, err
	}

	return r.queryTasks(ctx, `WITH RECURSIVE anc (id, depth) AS (
			SELECT parent_id, 1 FROM tasks WHERE id = ? AND parent_id IS NOT NULL
			UNION ALL
			SELECT p.parent_id, anc.depth + 1 FROM tasks p JOIN anc ON p.id = anc.id WHERE p.parent_id IS NOT NULL
		)
		SELECT `+taskColumns+` FROM tasks t JOIN anc ON t.id = anc.id ORDER BY anc.depth DESC`, string(id))
}

// Children returns the direct children of the task in creation order.
// It returns a core.ErrNotFound error if the task does not exist.
func (r *Repo) Children(ctx context.Context, id core.ID) ([]core.Task, error) {
	if err := r.mustExist(ctx, id); err != nil {
		return nil, err
	}

	return r.queryTasks(ctx, `SELECT `+taskColumns+` FROM tasks t WHERE t.parent_id = ? ORDER BY t.rowid`, string(id))
}

// TaskEvents returns the events of the task ordered by sequence number.
// It returns a core.ErrNotFound error if the task does not exist.
func (r *Repo) TaskEvents(ctx context.Context, id core.ID) ([]core.Event, error) {
	if err := r.mustExist(ctx, id); err != nil {
		return nil, err
	}

	rows, err := r.db.QueryContext(ctx, `SELECT seq, task_id, kind, COALESCE(actor, ''), COALESCE(payload, ''), at
		FROM events WHERE task_id = ? ORDER BY seq`, string(id))
	if err != nil {
		return nil, fmt.Errorf("failed to query events of task %s: %w", id, err)
	}

	defer func() { _ = rows.Close() }()

	events := []core.Event{}

	for rows.Next() {
		var (
			event core.Event
			at    int64
		)

		if err := rows.Scan(&event.Seq, &event.TaskID, &event.Kind, &event.Actor, &event.Payload, &at); err != nil {
			return nil, fmt.Errorf("failed to read event: %w", err)
		}

		event.At = fromMillis(at)
		events = append(events, event)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read events of task %s: %w", id, err)
	}

	return events, nil
}

// mustExist returns a core.ErrNotFound error unless the task exists.
func (r *Repo) mustExist(ctx context.Context, id core.ID) error {
	return mustExist(ctx, r.db, id)
}

// mustExist returns a core.ErrNotFound error unless the task exists, reading through q.
func mustExist(ctx context.Context, q querier, id core.ID) error {
	var exists int

	err := q.QueryRowContext(ctx, `SELECT 1 FROM tasks WHERE id = ?`, string(id)).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return core.NewTaskNotFoundError(id)
	}

	if err != nil {
		return fmt.Errorf("failed to check task %s: %w", id, err)
	}

	return nil
}

// queryTasks runs a query that selects taskColumns and returns the tasks; never nil.
func (r *Repo) queryTasks(ctx context.Context, query string, args ...any) ([]core.Task, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query tasks: %w", err)
	}

	defer func() { _ = rows.Close() }()

	tasks := []core.Task{}

	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}

		tasks = append(tasks, task)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read tasks: %w", err)
	}

	return tasks, nil
}

// scanTask reads one row of taskColumns. When there is no row, the error wraps sql.ErrNoRows.
func scanTask(row rowScanner) (core.Task, error) {
	var (
		task       core.Task
		parent     sql.NullString
		labels     string
		created    int64
		updated    int64
		status     string
		identifier string
	)

	err := row.Scan(&identifier, &parent, &task.Title, &task.Body, &task.Goal, &task.Constraints, &task.Decisions,
		&task.Summary, &status, &task.Priority, &labels, &task.CreatedBy, &created, &updated)
	if err != nil {
		return core.Task{}, fmt.Errorf("failed to read task: %w", err)
	}

	if err := json.Unmarshal([]byte(labels), &task.Labels); err != nil {
		return core.Task{}, fmt.Errorf("failed to decode labels of task %s: %w", identifier, err)
	}

	task.ID = core.ID(identifier)
	task.ParentID = core.ID(parent.String)
	task.Status = core.Status(status)
	task.Labels = nonNil(task.Labels)
	task.CreatedAt = fromMillis(created)
	task.UpdatedAt = fromMillis(updated)

	return task, nil
}

// fromMillis converts unix milliseconds to a UTC time.
func fromMillis(ms int64) time.Time {
	return time.UnixMilli(ms).UTC()
}

// nonNil returns labels, or an empty slice when labels is nil.
func nonNil(labels []string) []string {
	if labels == nil {
		return []string{}
	}

	return labels
}
