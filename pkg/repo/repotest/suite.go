// Package repotest is the conformance suite every atta storage backend runs from its own tests,
// so all backends behave the same. It holds its own copy of the contract that pkg/core expects
// from storage.
//
// A backend's test calls Run with a constructor that returns an empty store and a function that
// sets a task's status directly in that store, since no Store method changes status yet:
//
//	func TestConformance(t *testing.T) {
//		repotest.Run(t,
//			func(t *testing.T) repotest.Store { return memory.New() },
//			func(t *testing.T, s repotest.Store, id core.ID, status core.Status) {
//				// update the task's status in the backend's storage
//			},
//		)
//	}
package repotest

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ksysoev/atta/pkg/core"
)

// Titles and IDs the suite uses more than once. IDs are assigned in creation order.
const (
	titleEpic = "Epic"
	titleRoot = "Root"

	firstID  core.ID = "T-0001"
	secondID core.ID = "T-0002"
	thirdID  core.ID = "T-0003"
)

// Store is the task storage contract pkg/core depends on.
type Store interface {
	// CreateTask stores a new open task and its created event atomically, assigning the next ID,
	// and records that it blocks each task in t.Blocks. It returns a core.ErrNotFound error, and
	// stores nothing, if the parent or a blocked task does not exist.
	CreateTask(ctx context.Context, t *core.NewTask) (core.Task, error)
	// GetTask returns the task with the given ID, or a core.ErrNotFound error.
	GetTask(ctx context.Context, id core.ID) (core.Task, error)
	// ListTasks returns the tasks matching f in creation order.
	ListTasks(ctx context.Context, f core.Filter) ([]core.Task, error)
	// Ancestors returns the ancestors of a task, root first, or a core.ErrNotFound error.
	Ancestors(ctx context.Context, id core.ID) ([]core.Task, error)
	// Children returns the direct children of a task in creation order, or a core.ErrNotFound error.
	Children(ctx context.Context, id core.ID) ([]core.Task, error)
	// TaskEvents returns a task's events by sequence number, or a core.ErrNotFound error.
	TaskEvents(ctx context.Context, id core.ID) ([]core.Event, error)
	// AddDependency records that blocker blocks blocked, with a dependency_added event on blocked,
	// atomically. It returns a core.ErrNotFound error for a missing task and a core.ErrConflict
	// error if blocker already waits on blocked through blockers and children, or is blocked,
	// storing nothing; an existing dependency is left as it is.
	AddDependency(ctx context.Context, blocker, blocked core.ID) error
	// ListDependencies returns every dependency ordered by blocked, then blocker, creation order.
	ListDependencies(ctx context.Context) ([]core.Dependency, error)
	// ReadyTasks returns the open tasks whose blockers and children are all done and that match f,
	// by priority, then creation time, then creation order.
	ReadyTasks(ctx context.Context, f core.ReadyFilter) ([]core.Task, error)
}

// SetStatus sets the stored status of the task with the given ID in s, failing the test on error.
// Backends implement it directly on their storage, since no Store method changes status yet.
type SetStatus func(t *testing.T, s Store, id core.ID, status core.Status)

// Run runs the conformance suite against stores built by newStore, using setStatus to change
// task statuses. Each subtest gets a new, empty store.
func Run(t *testing.T, newStore func(t *testing.T) Store, setStatus SetStatus) {
	t.Helper()

	withStatus := func(fn func(t *testing.T, s Store, setStatus SetStatus)) func(t *testing.T, s Store) {
		return func(t *testing.T, s Store) {
			t.Helper()
			fn(t, s, setStatus)
		}
	}

	tests := []struct {
		run  func(t *testing.T, s Store)
		name string
	}{
		{name: "create assigns sequential IDs and defaults", run: testCreate},
		{name: "create with missing parent stores nothing", run: testCreateMissingParent},
		{name: "get missing task", run: testGetMissing},
		{name: "returned tasks are copies", run: testCopies},
		{name: "list in creation order with status filter", run: testList},
		{name: "ancestors root first", run: testAncestors},
		{name: "children in creation order", run: testChildren},
		{name: "created event", run: testCreatedEvent},
		{name: "add dependency with missing task stores nothing", run: testAddDependencyMissing},
		{name: "add dependency that makes a cycle stores nothing", run: testAddDependencyCycle},
		{name: "add dependency that makes a cycle through children stores nothing", run: testAddDependencyHierarchyCycle},
		{name: "add dependency records an event once", run: testAddDependencyEvent},
		{name: "create with blocks stores dependencies", run: testCreateWithBlocks},
		{name: "create with missing blocked task stores nothing", run: testCreateWithMissingBlocked},
		{name: "list dependencies in creation order", run: testListDependencies},
		{name: "ready respects dependencies", run: withStatus(testReadyDependencies)},
		{name: "ready respects children", run: withStatus(testReadyChildren)},
		{name: "ready only lists open tasks", run: withStatus(testReadyStatuses)},
		{name: "ready filters by label", run: testReadyLabel},
		{name: "ready orders by priority then age", run: testReadyOrder},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.run(t, newStore(t))
		})
	}
}

// mustCreate creates a task and fails the test on error.
func mustCreate(t *testing.T, s Store, nt *core.NewTask) core.Task {
	t.Helper()

	task, err := s.CreateTask(context.Background(), nt)
	require.NoError(t, err)

	return task
}

// ids returns the IDs of tasks in order.
func ids(tasks []core.Task) []core.ID {
	out := make([]core.ID, 0, len(tasks))
	for i := range tasks {
		out = append(out, tasks[i].ID)
	}

	return out
}

func testCreate(t *testing.T, s Store) {
	t.Helper()

	ctx := context.Background()

	first := mustCreate(t, s, &core.NewTask{
		Title:       titleEpic,
		Body:        "body",
		Goal:        "goal",
		Constraints: "constraints",
		Decisions:   "decisions",
		Priority:    new(1),
		Labels:      []string{"a", "b"},
		Actor:       "host:1",
	})
	second := mustCreate(t, s, &core.NewTask{Title: "Next", ParentID: first.ID, Actor: "host:2"})

	assert.Equal(t, firstID, first.ID)
	assert.Equal(t, secondID, second.ID)

	assert.Empty(t, first.ParentID)
	assert.Equal(t, titleEpic, first.Title)
	assert.Equal(t, "body", first.Body)
	assert.Equal(t, "goal", first.Goal)
	assert.Equal(t, "constraints", first.Constraints)
	assert.Equal(t, "decisions", first.Decisions)
	assert.Empty(t, first.Summary)
	assert.Equal(t, core.StatusOpen, first.Status)
	assert.Equal(t, 1, first.Priority)
	assert.Equal(t, []string{"a", "b"}, first.Labels)
	assert.Equal(t, "host:1", first.CreatedBy)
	assert.False(t, first.CreatedAt.IsZero())
	assert.Equal(t, first.CreatedAt, first.UpdatedAt)

	assert.Equal(t, first.ID, second.ParentID)
	assert.NotNil(t, second.Labels, "nil labels are stored as an empty list")
	assert.Empty(t, second.Labels)

	got, err := s.GetTask(ctx, first.ID)
	require.NoError(t, err)
	assert.Equal(t, first, got)

	got, err = s.GetTask(ctx, second.ID)
	require.NoError(t, err)
	assert.Equal(t, second, got)
}

func testCreateMissingParent(t *testing.T, s Store) {
	t.Helper()

	ctx := context.Background()

	_, err := s.CreateTask(ctx, &core.NewTask{Title: "Orphan", ParentID: "T-9999"})
	require.ErrorIs(t, err, core.ErrNotFound)

	tasks, err := s.ListTasks(ctx, core.Filter{})
	require.NoError(t, err)
	assert.Empty(t, tasks)

	created := mustCreate(t, s, &core.NewTask{Title: titleRoot})
	assert.Equal(t, firstID, created.ID, "a rejected create does not use up an ID")

	events, err := s.TaskEvents(ctx, created.ID)
	require.NoError(t, err)
	assert.Len(t, events, 1)
}

func testGetMissing(t *testing.T, s Store) {
	t.Helper()

	ctx := context.Background()

	_, err := s.GetTask(ctx, "T-9999")
	require.ErrorIs(t, err, core.ErrNotFound)
	assert.Contains(t, err.Error(), "T-9999")

	_, err = s.Ancestors(ctx, "T-9999")
	require.ErrorIs(t, err, core.ErrNotFound)

	_, err = s.Children(ctx, "T-9999")
	require.ErrorIs(t, err, core.ErrNotFound)

	_, err = s.TaskEvents(ctx, "T-9999")
	require.ErrorIs(t, err, core.ErrNotFound)
}

func testCopies(t *testing.T, s Store) {
	t.Helper()

	ctx := context.Background()

	created := mustCreate(t, s, &core.NewTask{Title: titleEpic, Labels: []string{"a"}})
	created.Labels[0] = "changed"

	got, err := s.GetTask(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"a"}, got.Labels)

	got.Labels[0] = "changed"

	again, err := s.GetTask(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"a"}, again.Labels)
}

func testList(t *testing.T, s Store) {
	t.Helper()

	ctx := context.Background()

	tasks, err := s.ListTasks(ctx, core.Filter{})
	require.NoError(t, err)
	assert.Empty(t, tasks)

	root := mustCreate(t, s, &core.NewTask{Title: titleRoot})
	mustCreate(t, s, &core.NewTask{Title: "Child", ParentID: root.ID})
	mustCreate(t, s, &core.NewTask{Title: "Other root"})

	tests := []struct {
		name   string
		want   []core.ID
		filter core.Filter
	}{
		{name: "all", want: []core.ID{firstID, secondID, thirdID}},
		{name: "open", filter: core.Filter{Statuses: []core.Status{core.StatusOpen}}, want: []core.ID{firstID, secondID, thirdID}},
		{name: "done", filter: core.Filter{Statuses: []core.Status{core.StatusDone}}, want: []core.ID{}},
		{
			name:   "any of several",
			filter: core.Filter{Statuses: []core.Status{core.StatusDone, core.StatusOpen}},
			want:   []core.ID{firstID, secondID, thirdID},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tasks, err := s.ListTasks(ctx, tt.filter)
			require.NoError(t, err)
			assert.Equal(t, tt.want, ids(tasks))
		})
	}
}

func testAncestors(t *testing.T, s Store) {
	t.Helper()

	ctx := context.Background()

	root := mustCreate(t, s, &core.NewTask{Title: titleRoot})
	mid := mustCreate(t, s, &core.NewTask{Title: "Mid", ParentID: root.ID})
	leaf := mustCreate(t, s, &core.NewTask{Title: "Leaf", ParentID: mid.ID})

	tests := []struct {
		name string
		id   core.ID
		want []core.ID
	}{
		{name: "leaf", id: leaf.ID, want: []core.ID{root.ID, mid.ID}},
		{name: "middle", id: mid.ID, want: []core.ID{root.ID}},
		{name: "root", id: root.ID, want: []core.ID{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.Ancestors(ctx, tt.id)
			require.NoError(t, err)
			assert.Equal(t, tt.want, ids(got))
		})
	}

	got, err := s.Ancestors(ctx, leaf.ID)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, root, got[0], "ancestors are full tasks")
}

func testChildren(t *testing.T, s Store) {
	t.Helper()

	ctx := context.Background()

	root := mustCreate(t, s, &core.NewTask{Title: titleRoot})
	first := mustCreate(t, s, &core.NewTask{Title: "First", ParentID: root.ID})
	mustCreate(t, s, &core.NewTask{Title: "Other root"})
	second := mustCreate(t, s, &core.NewTask{Title: "Second", ParentID: root.ID})
	grandchild := mustCreate(t, s, &core.NewTask{Title: "Grandchild", ParentID: first.ID})

	tests := []struct {
		name string
		id   core.ID
		want []core.ID
	}{
		{name: "direct children only", id: root.ID, want: []core.ID{first.ID, second.ID}},
		{name: "one child", id: first.ID, want: []core.ID{grandchild.ID}},
		{name: "leaf", id: second.ID, want: []core.ID{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.Children(ctx, tt.id)
			require.NoError(t, err)
			assert.Equal(t, tt.want, ids(got))
		})
	}

	got, err := s.Children(ctx, root.ID)
	require.NoError(t, err)
	require.NotEmpty(t, got)
	assert.Equal(t, first, got[0], "children are full tasks")
}

func testCreatedEvent(t *testing.T, s Store) {
	t.Helper()

	ctx := context.Background()

	first := mustCreate(t, s, &core.NewTask{Title: titleEpic, Actor: "host:1"})
	second := mustCreate(t, s, &core.NewTask{Title: "Sub", ParentID: first.ID, Actor: "host:2"})

	firstEvents, err := s.TaskEvents(ctx, first.ID)
	require.NoError(t, err)
	require.Len(t, firstEvents, 1)

	secondEvents, err := s.TaskEvents(ctx, second.ID)
	require.NoError(t, err)
	require.Len(t, secondEvents, 1)

	event := firstEvents[0]
	assert.Equal(t, first.ID, event.TaskID)
	assert.Equal(t, core.EventCreated, event.Kind)
	assert.Equal(t, "host:1", event.Actor)
	assert.Equal(t, first.CreatedAt, event.At)
	assert.Positive(t, event.Seq)
	assert.Contains(t, event.Payload, `"title":"Epic"`)

	assert.Equal(t, "host:2", secondEvents[0].Actor)
	assert.Greater(t, secondEvents[0].Seq, event.Seq, "sequence numbers increase")
}
