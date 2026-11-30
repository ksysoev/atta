package memory

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ksysoev/atta/pkg/core"
	"github.com/ksysoev/atta/pkg/repo/repotest"
)

func TestConformance(t *testing.T) {
	tests := []struct {
		newStore func() *Repo
		name     string
	}{
		{name: "New", newStore: New},
		{name: "zero value", newStore: func() *Repo { return &Repo{} }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repotest.Run(t, func(t *testing.T) repotest.Store {
				t.Helper()

				return tt.newStore()
			}, setStatus)
		})
	}
}

// setStatus sets the status of a task in a memory Repo; no Repo method changes status yet.
func setStatus(t *testing.T, s repotest.Store, id core.ID, status core.Status) {
	t.Helper()

	r, ok := s.(*Repo)
	require.True(t, ok, "store is a *Repo")

	r.mu.Lock()
	defer r.mu.Unlock()

	task, ok := r.tasks[id]
	require.True(t, ok, "task %s exists", id)

	task.Status = status
	r.tasks[id] = task
}

func TestZeroValueRepo(t *testing.T) {
	ctx := context.Background()

	var r Repo

	_, err := r.GetTask(ctx, "T-0001")
	require.ErrorIs(t, err, core.ErrNotFound, "reads work before the first write")

	tasks, err := r.ListTasks(ctx, core.Filter{})
	require.NoError(t, err)
	assert.Empty(t, tasks)

	created, err := r.CreateTask(ctx, &core.NewTask{Title: "Epic"})
	require.NoError(t, err)
	assert.Equal(t, core.ID("T-0001"), created.ID)

	got, err := r.GetTask(ctx, created.ID)
	require.NoError(t, err)
	assert.Equal(t, created, got)
}
