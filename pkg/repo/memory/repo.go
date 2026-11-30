// Package memory is an in-memory atta storage backend. It keeps state only for the life of the
// process, so it suits tests and experiments; it passes the same conformance suite
// (pkg/repo/repotest) as the persistent backends.
package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/ksysoev/atta/pkg/core"
)

// Repo stores tasks and events in memory. It is safe for concurrent use, and its zero value is
// an empty, ready-to-use store.
type Repo struct {
	tasks  map[core.ID]core.Task
	order  []core.ID
	events []core.Event
	nextID int
	mu     sync.RWMutex
}

// New returns an empty Repo.
func New() *Repo {
	return &Repo{}
}

// createdPayload is the JSON payload of a created event.
type createdPayload struct {
	Title    string  `json:"title"`
	ParentID core.ID `json:"parent_id,omitempty"`
}

// CreateTask stores a new open task and its created event, assigning the next ID.
// It returns a core.ErrNotFound error, and stores nothing, if the parent does not exist.
func (r *Repo) CreateTask(_ context.Context, nt *core.NewTask) (core.Task, error) {
	payload, err := json.Marshal(createdPayload{Title: nt.Title, ParentID: nt.ParentID})
	if err != nil {
		return core.Task{}, fmt.Errorf("failed to encode event payload: %w", err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if nt.ParentID != "" {
		if _, ok := r.tasks[nt.ParentID]; !ok {
			return core.Task{}, core.NewTaskNotFoundError(nt.ParentID)
		}
	}

	r.nextID++
	now := time.Now().UTC().Truncate(time.Millisecond)

	task := core.Task{
		ID:          core.ID(fmt.Sprintf("T-%04d", r.nextID)),
		ParentID:    nt.ParentID,
		Title:       nt.Title,
		Body:        nt.Body,
		Goal:        nt.Goal,
		Constraints: nt.Constraints,
		Decisions:   nt.Decisions,
		Status:      core.StatusOpen,
		Priority:    nt.PriorityOrDefault(),
		Labels:      cloneLabels(nt.Labels),
		CreatedBy:   nt.Actor,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if r.tasks == nil {
		r.tasks = make(map[core.ID]core.Task)
	}

	r.tasks[task.ID] = task
	r.order = append(r.order, task.ID)
	r.events = append(r.events, core.Event{
		Seq:     uint64(len(r.events)) + 1,
		TaskID:  task.ID,
		Kind:    core.EventCreated,
		Actor:   nt.Actor,
		Payload: string(payload),
		At:      now,
	})

	return copyTask(&task), nil
}

// GetTask returns the task with the given ID, or a core.ErrNotFound error.
func (r *Repo) GetTask(_ context.Context, id core.ID) (core.Task, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	task, ok := r.tasks[id]
	if !ok {
		return core.Task{}, core.NewTaskNotFoundError(id)
	}

	return copyTask(&task), nil
}

// ListTasks returns the tasks matching f in creation order.
func (r *Repo) ListTasks(_ context.Context, f core.Filter) ([]core.Task, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	tasks := make([]core.Task, 0, len(r.order))

	for _, id := range r.order {
		task := r.tasks[id]
		if len(f.Statuses) > 0 && !slices.Contains(f.Statuses, task.Status) {
			continue
		}

		tasks = append(tasks, copyTask(&task))
	}

	return tasks, nil
}

// Ancestors returns the ancestors of the task, root first, excluding the task itself.
// It returns a core.ErrNotFound error if the task does not exist.
func (r *Repo) Ancestors(_ context.Context, id core.ID) ([]core.Task, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	task, ok := r.tasks[id]
	if !ok {
		return nil, core.NewTaskNotFoundError(id)
	}

	ancestors := []core.Task{}

	for task.ParentID != "" {
		task = r.tasks[task.ParentID]
		ancestors = append(ancestors, copyTask(&task))
	}

	slices.Reverse(ancestors)

	return ancestors, nil
}

// Children returns the direct children of the task in creation order.
// It returns a core.ErrNotFound error if the task does not exist.
func (r *Repo) Children(_ context.Context, id core.ID) ([]core.Task, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if _, ok := r.tasks[id]; !ok {
		return nil, core.NewTaskNotFoundError(id)
	}

	children := []core.Task{}

	for _, childID := range r.order {
		if child := r.tasks[childID]; child.ParentID == id {
			children = append(children, copyTask(&child))
		}
	}

	return children, nil
}

// TaskEvents returns the events of the task ordered by sequence number.
// It returns a core.ErrNotFound error if the task does not exist.
func (r *Repo) TaskEvents(_ context.Context, id core.ID) ([]core.Event, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if _, ok := r.tasks[id]; !ok {
		return nil, core.NewTaskNotFoundError(id)
	}

	events := []core.Event{}

	for i := range r.events {
		if r.events[i].TaskID == id {
			events = append(events, r.events[i])
		}
	}

	return events, nil
}

// copyTask returns a copy of task that shares no memory with it.
func copyTask(task *core.Task) core.Task {
	out := *task
	out.Labels = cloneLabels(task.Labels)

	return out
}

// cloneLabels returns a copy of labels; it never returns nil.
func cloneLabels(labels []string) []string {
	out := make([]string, len(labels))
	copy(out, labels)

	return out
}
