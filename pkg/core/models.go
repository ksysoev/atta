package core

import (
	"fmt"
	"regexp"
	"time"
)

const (
	// DefaultPriority is the priority AddTask gives a task whose NewTask.Priority is nil.
	// Lower values are more urgent.
	DefaultPriority = 2
	// DefaultQueue is the queue used when none is configured.
	DefaultQueue = "atta"
)

// queueNamePattern is the set of valid queue names; a queue name is used as a file name and,
// later, as a key namespace, so it is kept to a safe alphabet.
var queueNamePattern = regexp.MustCompile(`^[a-z0-9_-]+$`)

// ID identifies a task within a queue, e.g. "T-0042".
type ID string

// Status is the lifecycle state of a task.
type Status string

// Task statuses.
const (
	// StatusOpen means the task is waiting to be claimed or for its children to finish.
	StatusOpen Status = "open"
	// StatusClaimed means an agent holds a lease on the task.
	StatusClaimed Status = "claimed"
	// StatusDone means the task is finished.
	StatusDone Status = "done"
	// StatusFailed means the task failed and will not be retried.
	StatusFailed Status = "failed"
	// StatusCancelled means the task was cancelled.
	StatusCancelled Status = "cancelled"
)

// EventKind is the kind of change recorded by an Event.
type EventKind string

// Event kinds.
const (
	// EventCreated is recorded when a task is created.
	EventCreated EventKind = "created"
)

// Task is a unit of work an agent can claim. Tasks form a tree through ParentID.
type Task struct {
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	ID          ID        `json:"id"`
	ParentID    ID        `json:"parent_id,omitempty"`
	Title       string    `json:"title"`
	Body        string    `json:"body"`
	Goal        string    `json:"goal"`
	Constraints string    `json:"constraints"`
	Decisions   string    `json:"decisions"`
	Summary     string    `json:"summary"`
	Status      Status    `json:"status"`
	CreatedBy   string    `json:"created_by"`
	Labels      []string  `json:"labels"`
	Priority    int       `json:"priority"`
}

// NewTask is the input for creating a task. An empty ParentID creates a root task.
type NewTask struct {
	Priority    *int
	ParentID    ID
	Title       string
	Body        string
	Goal        string
	Constraints string
	Decisions   string
	Actor       string
	Labels      []string
}

// PriorityOrDefault returns the priority t asks for, or DefaultPriority when it is nil.
func (t *NewTask) PriorityOrDefault() int {
	if t.Priority == nil {
		return DefaultPriority
	}

	return *t.Priority
}

// Event records a change to a task. Seq increases monotonically within a queue.
type Event struct {
	At      time.Time `json:"at"`
	TaskID  ID        `json:"task_id"`
	Kind    EventKind `json:"kind"`
	Actor   string    `json:"actor"`
	Payload string    `json:"payload"`
	Seq     uint64    `json:"seq"`
}

// Filter selects tasks. The zero value matches every task; results are ordered by creation.
type Filter struct {
	// Statuses, when not empty, keeps only tasks in one of these statuses.
	Statuses []Status
}

// TaskDetails is a task together with the IDs of its direct children, in creation order.
type TaskDetails struct {
	Children []ID `json:"children"`
	Task
}

// ValidateQueueName returns a ValidationError unless name matches [a-z0-9_-]+.
func ValidateQueueName(name string) error {
	if !queueNamePattern.MatchString(name) {
		return NewValidationError("queue", fmt.Sprintf("must match [a-z0-9_-]+, got %q", name))
	}

	return nil
}
