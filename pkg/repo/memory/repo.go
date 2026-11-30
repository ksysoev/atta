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
	deps   []core.Dependency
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

// dependencyPayload is the JSON payload of a dependency_added event.
type dependencyPayload struct {
	Blocker core.ID `json:"blocker"`
}

// CreateTask stores a new open task and its created event, assigning the next ID, and records
// that it blocks each task in nt.Blocks, with a dependency_added event on each. It returns a
// core.ErrNotFound error, and stores nothing, if the parent or a blocked task does not exist.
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

	for _, blocked := range nt.Blocks {
		if _, ok := r.tasks[blocked]; !ok {
			return core.Task{}, core.NewTaskNotFoundError(blocked)
		}
	}

	// Everything that can fail happens before the first change, so an error stores nothing.
	id := core.ID(fmt.Sprintf("T-%04d", r.nextID+1))

	depPayload, err := dependencyEventPayload(id)
	if err != nil {
		return core.Task{}, err
	}

	r.nextID++
	now := time.Now().UTC().Truncate(time.Millisecond)

	task := core.Task{
		ID:          id,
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

	for _, blocked := range nt.Blocks {
		r.addDependency(task.ID, blocked, nt.Actor, depPayload, now)
	}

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

// AddDependency records that blocker blocks blocked, with a dependency_added event on blocked.
// It returns a core.ErrNotFound error if either task does not exist and a core.ErrConflict error
// if blocker already waits on blocked, or is blocked (see core.NewDependencyCycleError); in both
// cases nothing is stored. An existing dependency is left as it is.
func (r *Repo) AddDependency(ctx context.Context, blocker, blocked core.ID) error {
	payload, err := dependencyEventPayload(blocker)
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	for _, id := range []core.ID{blocker, blocked} {
		if _, ok := r.tasks[id]; !ok {
			return core.NewTaskNotFoundError(id)
		}
	}

	if r.waitsOn(blocker, blocked) {
		return core.NewDependencyCycleError(blocker, blocked)
	}

	r.addDependency(blocker, blocked, core.AgentID(ctx), payload, time.Now().UTC().Truncate(time.Millisecond))

	return nil
}

// ListDependencies returns every dependency, ordered by the creation order of the blocked task,
// then of the blocker.
func (r *Repo) ListDependencies(_ context.Context) ([]core.Dependency, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	position := make(map[core.ID]int, len(r.order))
	for i, id := range r.order {
		position[id] = i
	}

	deps := slices.Clone(r.deps)
	if deps == nil {
		deps = []core.Dependency{}
	}

	slices.SortFunc(deps, func(a, b core.Dependency) int {
		if c := position[a.Blocked] - position[b.Blocked]; c != 0 {
			return c
		}

		return position[a.Blocker] - position[b.Blocker]
	})

	return deps, nil
}

// ReadyTasks returns the open tasks whose blockers and children are all done and that match f,
// ordered by priority (most urgent first), then creation time, then creation order.
func (r *Repo) ReadyTasks(_ context.Context, f core.ReadyFilter) ([]core.Task, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	notDone := make(map[core.ID]bool, len(r.order))

	for _, id := range r.order {
		task := r.tasks[id]
		if task.Status == core.StatusDone {
			continue
		}

		notDone[task.ParentID] = true // a parent with a child that is not done is not ready
	}

	for _, dep := range r.deps {
		if r.tasks[dep.Blocker].Status != core.StatusDone {
			notDone[dep.Blocked] = true
		}
	}

	ready := []core.Task{}

	for _, id := range r.order {
		task := r.tasks[id]
		if task.Status != core.StatusOpen || notDone[id] {
			continue
		}

		if f.Label != "" && !slices.Contains(task.Labels, f.Label) {
			continue
		}

		ready = append(ready, copyTask(&task))
	}

	// r.order is creation order and the sort is stable, so ties keep it.
	slices.SortStableFunc(ready, func(a, b core.Task) int {
		if c := a.Priority - b.Priority; c != 0 {
			return c
		}

		return a.CreatedAt.Compare(b.CreatedAt)
	})

	return ready, nil
}

// waitsOn reports whether task from waits on task to, directly or transitively, before it can
// be ready: a task waits on each of its blockers and each of its children, and on itself. The
// caller must hold r.mu.
func (r *Repo) waitsOn(from, to core.ID) bool {
	// Index the wait edges once, so the walk is linear in tasks and dependencies.
	waits := make(map[core.ID][]core.ID, len(r.order))

	for _, dep := range r.deps {
		waits[dep.Blocked] = append(waits[dep.Blocked], dep.Blocker)
	}

	for _, id := range r.order {
		if parent := r.tasks[id].ParentID; parent != "" {
			waits[parent] = append(waits[parent], id)
		}
	}

	seen := map[core.ID]bool{from: true}
	stack := []core.ID{from}

	visit := func(id core.ID) {
		if !seen[id] {
			seen[id] = true
			stack = append(stack, id)
		}
	}

	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if id == to {
			return true
		}

		for _, next := range waits[id] {
			visit(next)
		}
	}

	return false
}

// dependencyEventPayload returns the JSON payload of a dependency_added event for blocker.
func dependencyEventPayload(blocker core.ID) (string, error) {
	payload, err := json.Marshal(dependencyPayload{Blocker: blocker})
	if err != nil {
		return "", fmt.Errorf("failed to encode event payload: %w", err)
	}

	return string(payload), nil
}

// addDependency stores the dependency, if it is new, with a dependency_added event on blocked
// carrying payload. Both tasks must exist and the caller must hold r.mu for writing.
func (r *Repo) addDependency(blocker, blocked core.ID, actor, payload string, now time.Time) {
	dep := core.Dependency{Blocker: blocker, Blocked: blocked}
	if slices.Contains(r.deps, dep) {
		return
	}

	r.deps = append(r.deps, dep)
	r.events = append(r.events, core.Event{
		Seq:     uint64(len(r.events)) + 1,
		TaskID:  blocked,
		Kind:    core.EventDependencyAdded,
		Actor:   actor,
		Payload: payload,
		At:      now,
	})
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
