package cmd

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ksysoev/atta/pkg/core"
)

func TestReadyCommand(t *testing.T) {
	tests := []struct {
		setup func(t *testing.T)
		name  string
		want  string
		args  []string
	}{
		{
			name: "empty queue prints nothing",
			want: "",
		},
		{
			name: "a blocker is listed and the task it blocks is not",
			setup: func(t *testing.T) {
				t.Helper()
				mustRun(t, "add", "A")
				mustRun(t, "add", "B")
				mustRun(t, "block", "T-0001", "T-0002")
			},
			want: "T-0001  P2  A\n",
		},
		{
			name: "the blocked task is listed once its blocker is done",
			setup: func(t *testing.T) {
				t.Helper()
				mustRun(t, "add", "A")
				mustRun(t, "add", "B")
				mustRun(t, "block", "T-0001", "T-0002")
				setStatus(t, "T-0001", core.StatusDone)
			},
			want: "T-0002  P2  B\n",
		},
		{
			name: "a parent with an open child is not listed and the child is",
			setup: func(t *testing.T) {
				t.Helper()
				mustRun(t, "add", "Epic")
				mustRun(t, "add", "Sub", "--parent", "T-0001")
			},
			want: "T-0002  P2  Sub\n",
		},
		{
			name: "a parent is listed once all children are done",
			setup: func(t *testing.T) {
				t.Helper()
				mustRun(t, "add", "Epic")
				mustRun(t, "add", "Sub", "--parent", "T-0001")
				setStatus(t, "T-0002", core.StatusDone)
			},
			want: "T-0001  P2  Epic\n",
		},
		{
			name: "lower priority number first, then oldest first",
			setup: func(t *testing.T) {
				t.Helper()
				mustRun(t, "add", "Normal")
				mustRun(t, "add", "Low", "--priority", "3")
				mustRun(t, "add", "High", "--priority", "1")
				mustRun(t, "add", "Urgent", "--priority", "0")
				mustRun(t, "add", "Later high", "--priority", "1")
			},
			want: "T-0004  P0  Urgent\nT-0003  P1  High\nT-0005  P1  Later high\nT-0001  P2  Normal\nT-0002  P3  Low\n",
		},
		{
			name: "label filter",
			setup: func(t *testing.T) {
				t.Helper()
				mustRun(t, "add", "Backend", "--label", "go")
				mustRun(t, "add", "Frontend", "--label", "web")
				mustRun(t, "add", "Tooling", "--label", "ci", "--label", "go")
			},
			args: []string{"--label", "go"},
			want: "T-0001  P2  Backend\nT-0003  P2  Tooling\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			mustRun(t, "init")

			if tt.setup != nil {
				tt.setup(t)
			}

			assert.Equal(t, tt.want, mustRun(t, append([]string{"ready"}, tt.args...)...))
		})
	}
}

func TestReadyJSON(t *testing.T) {
	t.Chdir(t.TempDir())
	mustRun(t, "init")

	assert.Equal(t, "[]\n", mustRun(t, "ready", "--json"), "no ready task is an empty array")

	mustRun(t, "add", "A", "--label", "x", "--priority", "1")
	mustRun(t, "add", "B")
	mustRun(t, "block", "T-0001", "T-0002")

	var got []map[string]any
	require.NoError(t, json.Unmarshal([]byte(mustRun(t, "ready", "--json")), &got))
	require.Len(t, got, 1)

	assert.Equal(t, "T-0001", got[0]["id"])
	assert.Equal(t, "A", got[0]["title"])
	assert.Equal(t, "open", got[0]["status"])
	assert.Equal(t, []any{"x"}, got[0]["labels"])
	assert.InDelta(t, 1, got[0]["priority"], 0)
}

func TestReadyUsage(t *testing.T) {
	runSteps(t, []step{
		{args: []string{"init"}},
		{args: []string{"ready", "extra"}, wantCode: ExitUsage},
		{args: []string{"ready", "--label"}, wantCode: ExitUsage},
	})
}
