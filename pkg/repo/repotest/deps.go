package repotest

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ksysoev/atta/pkg/core"
)

// missingID names a task no test creates.
const missingID core.ID = "T-9999"

// labelGo is a label several tasks share.
const labelGo = "go"

// mustBlock records that blocker blocks blocked and fails the test on error.
func mustBlock(t *testing.T, s Store, blocker, blocked core.ID) {
	t.Helper()

	require.NoError(t, s.AddDependency(context.Background(), blocker, blocked))
}

// mustDeps returns every dependency in s and fails the test on error.
func mustDeps(t *testing.T, s Store) []core.Dependency {
	t.Helper()

	deps, err := s.ListDependencies(context.Background())
	require.NoError(t, err)
	require.NotNil(t, deps)

	return deps
}

// readyIDs returns the IDs of the ready tasks matching f and fails the test on error.
func readyIDs(t *testing.T, s Store, f core.ReadyFilter) []core.ID {
	t.Helper()

	tasks, err := s.ReadyTasks(context.Background(), f)
	require.NoError(t, err)
	require.NotNil(t, tasks)

	return ids(tasks)
}

// eventCount returns the number of events of the task and fails the test on error.
func eventCount(t *testing.T, s Store, id core.ID) int {
	t.Helper()

	events, err := s.TaskEvents(context.Background(), id)
	require.NoError(t, err)

	return len(events)
}

func testAddDependencyMissing(t *testing.T, s Store) {
	t.Helper()

	task := mustCreate(t, s, &core.NewTask{Title: titleRoot})

	tests := []struct {
		name    string
		blocker core.ID
		blocked core.ID
	}{
		{name: "missing blocker", blocker: missingID, blocked: task.ID},
		{name: "missing blocked", blocker: task.ID, blocked: missingID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := s.AddDependency(context.Background(), tt.blocker, tt.blocked)
			require.ErrorIs(t, err, core.ErrNotFound)
			assert.Contains(t, err.Error(), string(missingID))

			assert.Empty(t, mustDeps(t, s))
			assert.Equal(t, 1, eventCount(t, s, task.ID), "no event is recorded")
		})
	}
}

func testAddDependencyCycle(t *testing.T, s Store) {
	t.Helper()

	a := mustCreate(t, s, &core.NewTask{Title: "A"})
	b := mustCreate(t, s, &core.NewTask{Title: "B"})
	c := mustCreate(t, s, &core.NewTask{Title: "C"})

	mustBlock(t, s, a.ID, b.ID)
	mustBlock(t, s, b.ID, c.ID)

	before := mustDeps(t, s)

	tests := []struct {
		name    string
		blocker core.ID
		blocked core.ID
	}{
		{name: "self", blocker: a.ID, blocked: a.ID},
		{name: "direct", blocker: b.ID, blocked: a.ID},
		{name: "transitive", blocker: c.ID, blocked: a.ID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events := eventCount(t, s, tt.blocked)

			err := s.AddDependency(context.Background(), tt.blocker, tt.blocked)
			require.ErrorIs(t, err, core.ErrConflict)
			assert.Contains(t, err.Error(), "cycle")

			assert.Equal(t, before, mustDeps(t, s), "no dependency is stored")
			assert.Equal(t, events, eventCount(t, s, tt.blocked), "no event is recorded")
		})
	}
}

func testAddDependencyHierarchyCycle(t *testing.T, s Store) {
	t.Helper()

	parent := mustCreate(t, s, &core.NewTask{Title: "Parent"})
	child := mustCreate(t, s, &core.NewTask{Title: "Child", ParentID: parent.ID})
	grandchild := mustCreate(t, s, &core.NewTask{Title: "Grandchild", ParentID: child.ID})
	other := mustCreate(t, s, &core.NewTask{Title: "Other"})

	// The parent waits on its child, which waits on other.
	mustBlock(t, s, other.ID, child.ID)

	before := mustDeps(t, s)

	tests := []struct {
		name    string
		blocker core.ID
		blocked core.ID
	}{
		{name: "ancestor blocks child", blocker: parent.ID, blocked: child.ID},
		{name: "ancestor blocks grandchild", blocker: parent.ID, blocked: grandchild.ID},
		{name: "parent blocks its child's blocker", blocker: parent.ID, blocked: other.ID},
		{name: "child blocks its own blocker", blocker: child.ID, blocked: other.ID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events := eventCount(t, s, tt.blocked)

			err := s.AddDependency(context.Background(), tt.blocker, tt.blocked)
			require.ErrorIs(t, err, core.ErrConflict)
			assert.Contains(t, err.Error(), "cycle")

			assert.Equal(t, before, mustDeps(t, s), "no dependency is stored")
			assert.Equal(t, events, eventCount(t, s, tt.blocked), "no event is recorded")
		})
	}

	// The parent already waits on its descendants, so a descendant blocking it adds no cycle.
	mustBlock(t, s, grandchild.ID, parent.ID)
	assert.Contains(t, mustDeps(t, s), core.Dependency{Blocker: grandchild.ID, Blocked: parent.ID})
}

func testAddDependencyEvent(t *testing.T, s Store) {
	t.Helper()

	ctx := core.WithAgentID(context.Background(), "host:7")

	a := mustCreate(t, s, &core.NewTask{Title: "A"})
	b := mustCreate(t, s, &core.NewTask{Title: "B"})

	require.NoError(t, s.AddDependency(ctx, a.ID, b.ID))
	require.NoError(t, s.AddDependency(ctx, a.ID, b.ID), "adding a dependency again is not an error")

	assert.Equal(t, []core.Dependency{{Blocker: a.ID, Blocked: b.ID}}, mustDeps(t, s))

	events, err := s.TaskEvents(ctx, b.ID)
	require.NoError(t, err)
	require.Len(t, events, 2, "one created and one dependency_added event")

	event := events[1]
	assert.Equal(t, b.ID, event.TaskID)
	assert.Equal(t, core.EventDependencyAdded, event.Kind)
	assert.Equal(t, "host:7", event.Actor)
	assert.JSONEq(t, `{"blocker":"T-0001"}`, event.Payload)
	assert.Greater(t, event.Seq, events[0].Seq)
	assert.False(t, event.At.IsZero())

	assert.Equal(t, 1, eventCount(t, s, a.ID), "the blocker gets no event")
}

func testCreateWithBlocks(t *testing.T, s Store) {
	t.Helper()

	a := mustCreate(t, s, &core.NewTask{Title: "A"})
	b := mustCreate(t, s, &core.NewTask{Title: "B"})
	c := mustCreate(t, s, &core.NewTask{Title: "C", Blocks: []core.ID{b.ID, a.ID}, Actor: "host:3"})

	assert.Equal(t, []core.Dependency{{Blocker: c.ID, Blocked: a.ID}, {Blocker: c.ID, Blocked: b.ID}}, mustDeps(t, s))

	for _, id := range []core.ID{a.ID, b.ID} {
		events, err := s.TaskEvents(context.Background(), id)
		require.NoError(t, err)
		require.Len(t, events, 2)
		assert.Equal(t, core.EventDependencyAdded, events[1].Kind)
		assert.Equal(t, "host:3", events[1].Actor)
		assert.JSONEq(t, `{"blocker":"T-0003"}`, events[1].Payload)
	}
}

func testCreateWithMissingBlocked(t *testing.T, s Store) {
	t.Helper()

	ctx := context.Background()

	a := mustCreate(t, s, &core.NewTask{Title: "A"})

	tests := []struct {
		name   string
		blocks []core.ID
	}{
		{name: "only missing", blocks: []core.ID{missingID}},
		{name: "existing then missing", blocks: []core.ID{a.ID, missingID}},
		{name: "the ID the new task would get", blocks: []core.ID{secondID}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := s.CreateTask(ctx, &core.NewTask{Title: "X", Blocks: tt.blocks})
			require.ErrorIs(t, err, core.ErrNotFound)

			tasks, err := s.ListTasks(ctx, core.Filter{})
			require.NoError(t, err)
			assert.Equal(t, []core.ID{a.ID}, ids(tasks))
			assert.Empty(t, mustDeps(t, s))
			assert.Equal(t, 1, eventCount(t, s, a.ID), "no event is recorded")
		})
	}

	created := mustCreate(t, s, &core.NewTask{Title: "Next"})
	assert.Equal(t, secondID, created.ID, "a rejected create does not use up an ID")
}

func testListDependencies(t *testing.T, s Store) {
	t.Helper()

	first := mustCreate(t, s, &core.NewTask{Title: "X"})
	second := mustCreate(t, s, &core.NewTask{Title: "Y"})
	third := mustCreate(t, s, &core.NewTask{Title: "Z"})

	assert.Empty(t, mustDeps(t, s))

	mustBlock(t, s, third.ID, second.ID)
	mustBlock(t, s, third.ID, first.ID)
	mustBlock(t, s, second.ID, first.ID)

	want := []core.Dependency{
		{Blocker: second.ID, Blocked: first.ID},
		{Blocker: third.ID, Blocked: first.ID},
		{Blocker: third.ID, Blocked: second.ID},
	}
	assert.Equal(t, want, mustDeps(t, s), "ordered by blocked, then blocker, creation order")
}

func testReadyDependencies(t *testing.T, s Store, setStatus SetStatus) {
	t.Helper()

	a := mustCreate(t, s, &core.NewTask{Title: "A"})
	b := mustCreate(t, s, &core.NewTask{Title: "B"})
	c := mustCreate(t, s, &core.NewTask{Title: "C"})

	assert.Equal(t, []core.ID{a.ID, b.ID, c.ID}, readyIDs(t, s, core.ReadyFilter{}))

	mustBlock(t, s, a.ID, b.ID)
	mustBlock(t, s, a.ID, c.ID)
	mustBlock(t, s, b.ID, c.ID)
	assert.Equal(t, []core.ID{a.ID}, readyIDs(t, s, core.ReadyFilter{}), "blocked tasks are not ready")

	setStatus(t, s, a.ID, core.StatusDone)
	assert.Equal(t, []core.ID{b.ID}, readyIDs(t, s, core.ReadyFilter{}), "C still waits for B")

	setStatus(t, s, b.ID, core.StatusCancelled)
	assert.Equal(t, []core.ID{}, readyIDs(t, s, core.ReadyFilter{}), "only a done blocker unblocks")

	setStatus(t, s, b.ID, core.StatusDone)
	assert.Equal(t, []core.ID{c.ID}, readyIDs(t, s, core.ReadyFilter{}))
}

func testReadyChildren(t *testing.T, s Store, setStatus SetStatus) {
	t.Helper()

	parent := mustCreate(t, s, &core.NewTask{Title: "Parent"})
	first := mustCreate(t, s, &core.NewTask{Title: "Sub 1", ParentID: parent.ID})
	second := mustCreate(t, s, &core.NewTask{Title: "Sub 2", ParentID: parent.ID})

	assert.Equal(t, []core.ID{first.ID, second.ID}, readyIDs(t, s, core.ReadyFilter{}), "a parent with open children is not ready")

	setStatus(t, s, first.ID, core.StatusDone)
	assert.Equal(t, []core.ID{second.ID}, readyIDs(t, s, core.ReadyFilter{}))

	setStatus(t, s, second.ID, core.StatusClaimed)
	assert.Equal(t, []core.ID{}, readyIDs(t, s, core.ReadyFilter{}), "a claimed child still holds the parent")

	setStatus(t, s, second.ID, core.StatusDone)
	assert.Equal(t, []core.ID{parent.ID}, readyIDs(t, s, core.ReadyFilter{}), "a parent is ready once all children are done")
}

func testReadyStatuses(t *testing.T, s Store, setStatus SetStatus) {
	t.Helper()

	statuses := []core.Status{core.StatusClaimed, core.StatusDone, core.StatusFailed, core.StatusCancelled}

	for _, status := range statuses {
		task := mustCreate(t, s, &core.NewTask{Title: string(status)})
		setStatus(t, s, task.ID, status)
	}

	open := mustCreate(t, s, &core.NewTask{Title: "Open"})

	assert.Equal(t, []core.ID{open.ID}, readyIDs(t, s, core.ReadyFilter{}))
}

func testReadyLabel(t *testing.T, s Store) {
	t.Helper()

	backend := mustCreate(t, s, &core.NewTask{Title: "Backend", Labels: []string{labelGo, "api"}})
	frontend := mustCreate(t, s, &core.NewTask{Title: "Frontend", Labels: []string{"web"}})
	blocked := mustCreate(t, s, &core.NewTask{Title: "Blocked", Labels: []string{labelGo}})
	mustCreate(t, s, &core.NewTask{Title: "Unlabelled"})

	mustBlock(t, s, frontend.ID, blocked.ID)

	tests := []struct {
		name  string
		label string
		want  []core.ID
	}{
		{name: "label on several tasks", label: labelGo, want: []core.ID{backend.ID}},
		{name: "second label", label: "api", want: []core.ID{backend.ID}},
		{name: "other label", label: "web", want: []core.ID{frontend.ID}},
		{name: "unknown label", label: "nope", want: []core.ID{}},
		{name: "label prefix does not match", label: "g", want: []core.ID{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, readyIDs(t, s, core.ReadyFilter{Label: tt.label}))
		})
	}
}

func testReadyOrder(t *testing.T, s Store) {
	t.Helper()

	normal := mustCreate(t, s, &core.NewTask{Title: "Normal"})
	high := mustCreate(t, s, &core.NewTask{Title: "High", Priority: new(1)})
	laterNormal := mustCreate(t, s, &core.NewTask{Title: "Later normal"})
	urgent := mustCreate(t, s, &core.NewTask{Title: "Urgent", Priority: new(0)})
	low := mustCreate(t, s, &core.NewTask{Title: "Low", Priority: new(5)})
	laterHigh := mustCreate(t, s, &core.NewTask{Title: "Later high", Priority: new(1)})

	want := []core.ID{urgent.ID, high.ID, laterHigh.ID, normal.ID, laterNormal.ID, low.ID}
	assert.Equal(t, want, readyIDs(t, s, core.ReadyFilter{}), "lower priority number first, then oldest first")
}
