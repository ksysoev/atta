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
