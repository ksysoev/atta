package core

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestServiceAddTask(t *testing.T) {
	errStore := errors.New("disk full")
	ctx := WithAgentID(context.Background(), "host:42")

	tests := []struct {
		setup   func(store *MocktaskStore)
		wantErr error
		name    string
		in      NewTask
		want    Task
	}{
		{
			name: "root task is created with normalised input and agent as actor",
			in:   NewTask{Title: "  Epic  ", Priority: new(1), Labels: []string{" a ", "", "b", "a"}, Actor: "ignored"},
			setup: func(store *MocktaskStore) {
				store.EXPECT().
					CreateTask(mock.Anything, &NewTask{Title: "Epic", Priority: new(1), Labels: []string{"a", "b"}, Actor: "host:42"}).
					Return(Task{ID: "T-0001", Title: "Epic", Status: StatusOpen, CreatedBy: "host:42"}, nil)
			},
			want: Task{ID: "T-0001", Title: "Epic", Status: StatusOpen, CreatedBy: "host:42"},
		},
		{
			name: "nil labels and priority get defaults",
			in:   NewTask{Title: "Epic"},
			setup: func(store *MocktaskStore) {
				store.EXPECT().
					CreateTask(mock.Anything, &NewTask{Title: "Epic", Priority: new(DefaultPriority), Labels: []string{}, Actor: "host:42"}).
					Return(Task{ID: "T-0001"}, nil)
			},
			want: Task{ID: "T-0001"},
		},
		{
			name: "child task checks the parent first",
			in:   NewTask{Title: "Sub", ParentID: "T-0001"},
			setup: func(store *MocktaskStore) {
				store.EXPECT().GetTask(mock.Anything, ID("T-0001")).Return(Task{ID: "T-0001"}, nil)
				store.EXPECT().
					CreateTask(mock.Anything, &NewTask{Title: "Sub", ParentID: "T-0001", Priority: new(DefaultPriority), Labels: []string{}, Actor: "host:42"}).
					Return(Task{ID: "T-0002", ParentID: "T-0001"}, nil)
			},
			want: Task{ID: "T-0002", ParentID: "T-0001"},
		},
		{
			name: "missing parent is not found",
			in:   NewTask{Title: "Sub", ParentID: "T-9999"},
			setup: func(store *MocktaskStore) {
				store.EXPECT().GetTask(mock.Anything, ID("T-9999")).Return(Task{}, NewTaskNotFoundError("T-9999"))
			},
			wantErr: ErrNotFound,
		},
		{
			name:    "blank title is invalid",
			in:      NewTask{Title: " \t "},
			wantErr: ErrInvalid,
		},
		{
			name: "explicit zero priority is kept",
			in:   NewTask{Title: "Urgent", Priority: new(0)},
			setup: func(store *MocktaskStore) {
				store.EXPECT().
					CreateTask(mock.Anything, &NewTask{Title: "Urgent", Priority: new(0), Labels: []string{}, Actor: "host:42"}).
					Return(Task{ID: "T-0001", Priority: 0}, nil)
			},
			want: Task{ID: "T-0001"},
		},
		{
			name: "blocked IDs are trimmed with empty and duplicate IDs dropped",
			in:   NewTask{Title: "Blocker", Blocks: []ID{" T-0002 ", "", "T-0001", "T-0002"}},
			setup: func(store *MocktaskStore) {
				store.EXPECT().
					CreateTask(mock.Anything, &NewTask{
						Title: "Blocker", Priority: new(DefaultPriority), Labels: []string{}, Actor: "host:42",
						Blocks: []ID{"T-0002", "T-0001"},
					}).
					Return(Task{ID: "T-0003"}, nil)
			},
			want: Task{ID: "T-0003"},
		},
		{
			name: "missing blocked task is not found",
			in:   NewTask{Title: "Blocker", Blocks: []ID{"T-9999"}},
			setup: func(store *MocktaskStore) {
				store.EXPECT().CreateTask(mock.Anything, mock.Anything).Return(Task{}, NewTaskNotFoundError("T-9999"))
			},
			wantErr: ErrNotFound,
		},
		{
			name:    "negative priority is invalid",
			in:      NewTask{Title: "Epic", Priority: new(-1)},
			wantErr: ErrInvalid,
		},
		{
			name: "store error is wrapped",
			in:   NewTask{Title: "Epic"},
			setup: func(store *MocktaskStore) {
				store.EXPECT().CreateTask(mock.Anything, mock.Anything).Return(Task{}, errStore)
			},
			wantErr: errStore,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := NewMocktaskStore(t)
			if tt.setup != nil {
				tt.setup(store)
			}

			got, err := New(store).AddTask(ctx, &tt.in)

			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)
				assert.Equal(t, Task{}, got)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestServiceShowTask(t *testing.T) {
	errStore := errors.New("disk full")

	tests := []struct {
		setup   func(store *MocktaskStore)
		wantErr error
		name    string
		want    TaskDetails
	}{
		{
			name: "task with children",
			setup: func(store *MocktaskStore) {
				store.EXPECT().GetTask(mock.Anything, ID("T-0001")).Return(Task{ID: "T-0001", Status: StatusOpen}, nil)
				store.EXPECT().Children(mock.Anything, ID("T-0001")).Return([]Task{{ID: "T-0002"}, {ID: "T-0003"}}, nil)
			},
			want: TaskDetails{Task: Task{ID: "T-0001", Status: StatusOpen}, Children: []ID{"T-0002", "T-0003"}},
		},
		{
			name: "leaf task has empty children",
			setup: func(store *MocktaskStore) {
				store.EXPECT().GetTask(mock.Anything, ID("T-0001")).Return(Task{ID: "T-0001"}, nil)
				store.EXPECT().Children(mock.Anything, ID("T-0001")).Return(nil, nil)
			},
			want: TaskDetails{Task: Task{ID: "T-0001"}, Children: []ID{}},
		},
		{
			name: "missing task is not found",
			setup: func(store *MocktaskStore) {
				store.EXPECT().GetTask(mock.Anything, ID("T-0001")).Return(Task{}, NewTaskNotFoundError("T-0001"))
			},
			wantErr: ErrNotFound,
		},
		{
			name: "children error is wrapped",
			setup: func(store *MocktaskStore) {
				store.EXPECT().GetTask(mock.Anything, ID("T-0001")).Return(Task{ID: "T-0001"}, nil)
				store.EXPECT().Children(mock.Anything, ID("T-0001")).Return(nil, errStore)
			},
			wantErr: errStore,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := NewMocktaskStore(t)
			tt.setup(store)

			got, err := New(store).ShowTask(context.Background(), "T-0001")

			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestServiceAddDependency(t *testing.T) {
	errStore := errors.New("disk full")

	tests := []struct {
		setup   func(store *MocktaskStore)
		wantErr error
		name    string
		blocker ID
		blocked ID
		want    Dependency
	}{
		{
			name:    "trimmed IDs are passed to the store and returned",
			blocker: " T-0001 ",
			blocked: "T-0002\n",
			setup: func(store *MocktaskStore) {
				store.EXPECT().AddDependency(mock.Anything, ID("T-0001"), ID("T-0002")).Return(nil)
			},
			want: Dependency{Blocker: "T-0001", Blocked: "T-0002"},
		},
		{
			name:    "empty blocker is invalid",
			blocker: " ",
			blocked: "T-0002",
			wantErr: ErrInvalid,
		},
		{
			name:    "empty blocked is invalid",
			blocker: "T-0001",
			blocked: "",
			wantErr: ErrInvalid,
		},
		{
			name:    "cycle is a conflict",
			blocker: "T-0002",
			blocked: "T-0001",
			setup: func(store *MocktaskStore) {
				store.EXPECT().AddDependency(mock.Anything, ID("T-0002"), ID("T-0001")).
					Return(NewDependencyCycleError("T-0002", "T-0001"))
			},
			wantErr: ErrConflict,
		},
		{
			name:    "missing task is not found",
			blocker: "T-9999",
			blocked: "T-0001",
			setup: func(store *MocktaskStore) {
				store.EXPECT().AddDependency(mock.Anything, ID("T-9999"), ID("T-0001")).Return(NewTaskNotFoundError("T-9999"))
			},
			wantErr: ErrNotFound,
		},
		{
			name:    "store error is wrapped",
			blocker: "T-0001",
			blocked: "T-0002",
			setup: func(store *MocktaskStore) {
				store.EXPECT().AddDependency(mock.Anything, ID("T-0001"), ID("T-0002")).Return(errStore)
			},
			wantErr: errStore,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := NewMocktaskStore(t)
			if tt.setup != nil {
				tt.setup(store)
			}

			got, err := New(store).AddDependency(context.Background(), tt.blocker, tt.blocked)

			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)
				assert.Equal(t, Dependency{}, got)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestServiceReadyTasks(t *testing.T) {
	errStore := errors.New("disk full")

	tests := []struct {
		setup   func(store *MocktaskStore)
		wantErr error
		name    string
		filter  ReadyFilter
		want    []Task
	}{
		{
			name:   "label is trimmed",
			filter: ReadyFilter{Label: " go "},
			setup: func(store *MocktaskStore) {
				store.EXPECT().ReadyTasks(mock.Anything, ReadyFilter{Label: "go"}).Return([]Task{{ID: "T-0001"}}, nil)
			},
			want: []Task{{ID: "T-0001"}},
		},
		{
			name: "no ready tasks is an empty list",
			setup: func(store *MocktaskStore) {
				store.EXPECT().ReadyTasks(mock.Anything, ReadyFilter{}).Return(nil, nil)
			},
			want: []Task{},
		},
		{
			name: "store error is wrapped",
			setup: func(store *MocktaskStore) {
				store.EXPECT().ReadyTasks(mock.Anything, ReadyFilter{}).Return(nil, errStore)
			},
			wantErr: errStore,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := NewMocktaskStore(t)
			tt.setup(store)

			got, err := New(store).ReadyTasks(context.Background(), tt.filter)

			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestServiceTree(t *testing.T) {
	errStore := errors.New("disk full")

	// T-0001 Epic has children T-0002 and T-0003; T-0002 blocks T-0003; T-0004 Done blocks
	// T-0005, a second open root.
	tasks := []Task{
		{ID: "T-0001", Title: "Epic", Status: StatusOpen, Priority: 1, Labels: []string{"a"}},
		{ID: "T-0002", ParentID: "T-0001", Title: "First", Status: StatusOpen, Priority: 2, Labels: []string{}},
		{ID: "T-0003", ParentID: "T-0001", Title: "Second", Status: StatusOpen, Priority: 2, Labels: []string{}},
		{ID: "T-0004", Title: "Done", Status: StatusDone, Priority: 2, Labels: []string{}},
		{ID: "T-0005", Title: "Unblocked", Status: StatusOpen, Priority: 2, Labels: []string{}},
	}
	deps := []Dependency{{Blocker: "T-0002", Blocked: "T-0003"}, {Blocker: "T-0004", Blocked: "T-0005"}}

	leaf := func(id ID, title string, status Status, blockedBy ...ID) TreeNode {
		return TreeNode{
			ID: id, Title: title, Status: status, Priority: 2, Labels: []string{},
			BlockedBy: append([]ID{}, blockedBy...), Children: []TreeNode{},
		}
	}
	epic := TreeNode{
		ID: "T-0001", Title: "Epic", Status: StatusOpen, Priority: 1, Labels: []string{"a"}, BlockedBy: []ID{},
		Children: []TreeNode{
			leaf("T-0002", "First", StatusOpen),
			leaf("T-0003", "Second", StatusBlocked, "T-0002"),
		},
	}

	listAll := func(store *MocktaskStore) {
		store.EXPECT().ListTasks(mock.Anything, Filter{}).Return(tasks, nil)
		store.EXPECT().ListDependencies(mock.Anything).Return(deps, nil)
	}

	tests := []struct {
		setup   func(store *MocktaskStore)
		wantErr error
		name    string
		root    ID
		want    []TreeNode
	}{
		{
			name:  "forest of all roots with blocked status from undone blockers",
			setup: listAll,
			want:  []TreeNode{epic, leaf("T-0004", "Done", StatusDone), leaf("T-0005", "Unblocked", StatusOpen)},
		},
		{
			name: "subtree of one task",
			root: "T-0001",
			setup: func(store *MocktaskStore) {
				store.EXPECT().GetTask(mock.Anything, ID("T-0001")).Return(tasks[0], nil)
				listAll(store)
			},
			want: []TreeNode{epic},
		},
		{
			name: "root is trimmed",
			root: " T-0001\t",
			setup: func(store *MocktaskStore) {
				store.EXPECT().GetTask(mock.Anything, ID("T-0001")).Return(tasks[0], nil)
				listAll(store)
			},
			want: []TreeNode{epic},
		},
		{
			name:  "blank root is the whole forest",
			root:  "  ",
			setup: listAll,
			want:  []TreeNode{epic, leaf("T-0004", "Done", StatusDone), leaf("T-0005", "Unblocked", StatusOpen)},
		},
		{
			name: "subtree of a leaf",
			root: "T-0003",
			setup: func(store *MocktaskStore) {
				store.EXPECT().GetTask(mock.Anything, ID("T-0003")).Return(tasks[2], nil)
				listAll(store)
			},
			want: []TreeNode{leaf("T-0003", "Second", StatusBlocked, "T-0002")},
		},
		{
			name: "dependencies on tasks created after the task list are ignored",
			setup: func(store *MocktaskStore) {
				store.EXPECT().ListTasks(mock.Anything, Filter{}).Return(tasks, nil)
				store.EXPECT().ListDependencies(mock.Anything).Return(append([]Dependency{
					{Blocker: "T-0006", Blocked: "T-0005"},
					{Blocker: "T-0001", Blocked: "T-0007"},
				}, deps...), nil)
			},
			want: []TreeNode{epic, leaf("T-0004", "Done", StatusDone), leaf("T-0005", "Unblocked", StatusOpen)},
		},
		{
			name: "empty queue is an empty forest",
			setup: func(store *MocktaskStore) {
				store.EXPECT().ListTasks(mock.Anything, Filter{}).Return([]Task{}, nil)
				store.EXPECT().ListDependencies(mock.Anything).Return([]Dependency{}, nil)
			},
			want: []TreeNode{},
		},
		{
			name: "missing root is not found",
			root: "T-9999",
			setup: func(store *MocktaskStore) {
				store.EXPECT().GetTask(mock.Anything, ID("T-9999")).Return(Task{}, NewTaskNotFoundError("T-9999"))
			},
			wantErr: ErrNotFound,
		},
		{
			name: "list error is wrapped",
			setup: func(store *MocktaskStore) {
				store.EXPECT().ListTasks(mock.Anything, Filter{}).Return(nil, errStore)
			},
			wantErr: errStore,
		},
		{
			name: "dependencies error is wrapped",
			setup: func(store *MocktaskStore) {
				store.EXPECT().ListTasks(mock.Anything, Filter{}).Return(tasks, nil)
				store.EXPECT().ListDependencies(mock.Anything).Return(nil, errStore)
			},
			wantErr: errStore,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := NewMocktaskStore(t)
			tt.setup(store)

			got, err := New(store).Tree(context.Background(), tt.root)

			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
