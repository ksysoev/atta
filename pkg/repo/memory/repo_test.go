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
			})
		})
	}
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
