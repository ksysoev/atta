package core

import "context"

// taskStore reads and writes tasks and their relations. Implementations make each method atomic.
type taskStore interface {
	// CreateTask stores a new open task and its created event in one atomic step and returns it
	// with its assigned ID. It returns an ErrNotFound error if t.ParentID names a missing task.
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
}

// Service holds atta's business rules. It is safe for concurrent use when its store is.
type Service struct {
	tasks taskStore
}

// New creates a Service that keeps tasks in the given store.
func New(tasks taskStore) *Service {
	return &Service{tasks: tasks}
}
