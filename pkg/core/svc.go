package core

import "context"

// taskStore reads and writes tasks and their relations. Implementations make each method atomic.
type taskStore interface {
	// CreateTask stores a new open task and its created event in one atomic step and returns it
	// with its assigned ID. In the same step it records that the task blocks each task in t.Blocks,
	// with a dependency_added event on each blocked task. It returns an ErrNotFound error, and
	// stores nothing, if t.ParentID or any of t.Blocks names a missing task.
	CreateTask(ctx context.Context, t *NewTask) (Task, error)
	// GetTask returns the task with the given ID, or an ErrNotFound error.
	GetTask(ctx context.Context, id ID) (Task, error)
	// ListTasks returns the tasks matching f in creation order.
	ListTasks(ctx context.Context, f Filter) ([]Task, error)
	// Ancestors returns the ancestors of the task, root first, excluding the task itself.
	// It returns an ErrNotFound error if the task does not exist.
	Ancestors(ctx context.Context, id ID) ([]Task, error)
	// Children returns the direct children of the task in creation order.
	// It returns an ErrNotFound error if the task does not exist.
	Children(ctx context.Context, id ID) ([]Task, error)
	// TaskEvents returns the events of the task ordered by sequence number.
	// It returns an ErrNotFound error if the task does not exist.
	TaskEvents(ctx context.Context, id ID) ([]Event, error)
	// AddDependency records, in one atomic step, that blocker must be done before blocked is
	// ready, together with a dependency_added event on blocked whose actor is the agent identity
	// in ctx. It returns an ErrNotFound error if either task does not exist and an ErrConflict
	// error if blocker already waits on blocked through blockers and children, or is blocked (see
	// NewDependencyCycleError); in both cases nothing is stored. Adding an existing dependency
	// again stores nothing and is not an error.
	AddDependency(ctx context.Context, blocker, blocked ID) error
	// ListDependencies returns every dependency, ordered by the creation order of the blocked
	// task, then of the blocker.
	ListDependencies(ctx context.Context) ([]Dependency, error)
	// ReadyTasks returns the open tasks whose blockers and children are all done and that match
	// f, ordered by priority (most urgent first), then creation time, then creation order.
	ReadyTasks(ctx context.Context, f ReadyFilter) ([]Task, error)
}

// Service holds atta's business rules. It is safe for concurrent use when its store is.
type Service struct {
	tasks taskStore
}

// New creates a Service that keeps tasks in the given store.
func New(tasks taskStore) *Service {
	return &Service{tasks: tasks}
}
