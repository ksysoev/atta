package core

import (
	"errors"
	"fmt"
)

// Sentinel errors. Each typed error below matches its sentinel with errors.Is, so callers can
// branch on the category without knowing the concrete type.
var (
	// ErrNotFound means a referenced object does not exist.
	ErrNotFound = errors.New("not found")
	// ErrConflict means the change conflicts with the current state, e.g. a duplicate ID.
	ErrConflict = errors.New("conflict")
	// ErrInvalid means the input failed validation.
	ErrInvalid = errors.New("invalid input")
	// ErrQueueNotFound means the selected queue has not been created.
	ErrQueueNotFound = errors.New("queue not found")
)

// NotFoundError reports that an object of the given kind and ID does not exist.
type NotFoundError struct {
	Kind string
	ID   string
}

// NewNotFoundError returns a NotFoundError for the object of the given kind and ID.
func NewNotFoundError(kind, id string) *NotFoundError {
	return &NotFoundError{Kind: kind, ID: id}
}

// NewTaskNotFoundError returns a NotFoundError for the task with the given ID.
func NewTaskNotFoundError(id ID) *NotFoundError {
	return NewNotFoundError("task", string(id))
}

// Error returns a message such as "task T-9999 not found".
func (e *NotFoundError) Error() string {
	return fmt.Sprintf("%s %s not found", e.Kind, e.ID)
}

// Is reports whether target is ErrNotFound.
func (e *NotFoundError) Is(target error) bool {
	return target == ErrNotFound
}

// ConflictError reports that a change conflicts with the current state.
type ConflictError struct {
	Reason string
}

// NewConflictError returns a ConflictError with the given reason.
func NewConflictError(reason string) *ConflictError {
	return &ConflictError{Reason: reason}
}

// NewDependencyCycleError returns a ConflictError reporting that blocker cannot block blocked
// because blocker already waits on blocked, so neither could ever become ready. A task waits on
// each of its blockers and each of its children, transitively, and on itself; so a task cannot
// block itself, its own descendants, or a task that its blockers or descendants wait on.
func NewDependencyCycleError(blocker, blocked ID) *ConflictError {
	return NewConflictError(fmt.Sprintf("%s cannot block %s: dependency cycle", blocker, blocked))
}

// Error returns a message such as "conflict: task T-0001 already exists".
func (e *ConflictError) Error() string {
	return "conflict: " + e.Reason
}

// Is reports whether target is ErrConflict.
func (e *ConflictError) Is(target error) bool {
	return target == ErrConflict
}

// ValidationError reports that an input field has an invalid value.
type ValidationError struct {
	Field  string
	Reason string
}

// NewValidationError returns a ValidationError for field with the given reason.
func NewValidationError(field, reason string) *ValidationError {
	return &ValidationError{Field: field, Reason: reason}
}

// Error returns a message such as "invalid title: must not be empty".
func (e *ValidationError) Error() string {
	return fmt.Sprintf("invalid %s: %s", e.Field, e.Reason)
}

// Is reports whether target is ErrInvalid.
func (e *ValidationError) Is(target error) bool {
	return target == ErrInvalid
}

// QueueNotFoundError reports that the named queue has not been created.
type QueueNotFoundError struct {
	Queue string
	// Location is where the backend looked for the queue, e.g. a file path; it may be empty.
	Location string
}

// NewQueueNotFoundError returns a QueueNotFoundError for the named queue, which was looked for
// at location; location may be empty when the backend has nothing useful to report.
func NewQueueNotFoundError(queue, location string) *QueueNotFoundError {
	return &QueueNotFoundError{Queue: queue, Location: location}
}

// Error returns a message such as `queue "review" not found at /repo/.atta/review.db`.
func (e *QueueNotFoundError) Error() string {
	if e.Location == "" {
		return fmt.Sprintf("queue %q not found", e.Queue)
	}

	return fmt.Sprintf("queue %q not found at %s", e.Queue, e.Location)
}

// Is reports whether target is ErrQueueNotFound.
func (e *QueueNotFoundError) Is(target error) bool {
	return target == ErrQueueNotFound
}
