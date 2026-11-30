package cmd

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ksysoev/atta/pkg/core"
	"github.com/ksysoev/atta/pkg/repo/sqlite"
)

// step is one atta invocation in a scenario and what it must produce.
type step struct {
	env        map[string]string
	wantStdout string
	wantStderr string
	args       []string
	wantCode   int
}

// runSteps runs each step in order in one new temp dir and checks its result.
func runSteps(t *testing.T, steps []step) {
	t.Helper()
	t.Chdir(t.TempDir())

	for i, s := range steps {
		for key, value := range s.env {
			t.Setenv(key, value)
		}

		code, stdout, stderr := runInCwd(t, s.args...)

		assert.Equal(t, s.wantCode, code, "step %d %v: stderr: %s", i, s.args, stderr)
		assert.Contains(t, stdout, s.wantStdout, "step %d %v", i, s.args)
		assert.Contains(t, stderr, s.wantStderr, "step %d %v", i, s.args)

		for key := range s.env {
			require.NoError(t, os.Unsetenv(key))
		}
	}
}

// mustRun runs atta in the current directory, requires it to succeed and returns its stdout.
func mustRun(t *testing.T, args ...string) string {
	t.Helper()

	code, stdout, stderr := runInCwd(t, args...)
	require.Equal(t, ExitOK, code, "%v: stderr: %s", args, stderr)

	return stdout
}

// openQueue opens the default queue in the current directory; it is closed when the test ends.
func openQueue(t *testing.T) *sqlite.Repo {
	t.Helper()

	repo, err := sqlite.Open(context.Background(), sqlite.Config{Dir: sqlite.DefaultDir}, core.DefaultQueue)
	require.NoError(t, err)

	t.Cleanup(func() { assert.NoError(t, repo.Close()) })

	return repo
}

// setStatus sets the status of a task in the default queue in the current directory; no
// command changes status yet.
func setStatus(t *testing.T, id core.ID, status core.Status) {
	t.Helper()

	db, err := sql.Open("sqlite", sqlite.Path(sqlite.Config{Dir: sqlite.DefaultDir}, core.DefaultQueue))
	require.NoError(t, err)

	defer func() { assert.NoError(t, db.Close()) }()

	res, err := db.ExecContext(context.Background(), `UPDATE tasks SET status = ? WHERE id = ?`, string(status), string(id))
	require.NoError(t, err)

	n, err := res.RowsAffected()
	require.NoError(t, err)
	require.Equal(t, int64(1), n, "task %s exists", id)
}

func TestQueueCommands(t *testing.T) {
	configFile := writeConfig(t, "config.yml", "log_level: info\n")

	tests := []struct {
		name      string
		steps     []step
		wantFiles []string
		noFiles   []string
	}{
		{
			name: "init creates the default queue file",
			steps: []step{
				{args: []string{"init"}, wantStdout: `Created queue "atta" at ` + filepath.Join(".atta", "atta.db")},
			},
			wantFiles: []string{".atta/atta.db"},
		},
		{
			name: "init with --queue creates a named queue file",
			steps: []step{
				{args: []string{"--queue", "review", "init"}, wantStdout: `Created queue "review"`},
			},
			wantFiles: []string{".atta/review.db"},
			noFiles:   []string{".atta/atta.db"},
		},
		{
			name: "second init reports the queue exists and keeps data",
			steps: []step{
				{args: []string{"init"}},
				{args: []string{"add", "Keep me"}, wantStdout: "T-0001"},
				{args: []string{"init"}, wantStdout: `Queue "atta" already exists at ` + filepath.Join(".atta", "atta.db")},
				{args: []string{"show", "T-0001"}, wantStdout: "Keep me"},
				{args: []string{"add", "Next"}, wantStdout: "T-0002"},
			},
		},
		{
			name: "init prints JSON",
			steps: []step{
				{args: []string{"init", "--json"}, wantStdout: `{"queue":"atta","path":".atta/atta.db","created":true}`},
				{args: []string{"--json", "init"}, wantStdout: `"created":false`},
			},
		},
		{
			name: "invalid queue name flag is a usage error",
			steps: []step{
				{args: []string{"--queue", "Bad Name", "add", "x"}, wantCode: ExitUsage, wantStderr: "invalid queue"},
				{args: []string{"--queue", "Bad Name", "init"}, wantCode: ExitUsage, wantStderr: "invalid queue"},
				{args: []string{"--queue", "../up", "show", "T-0001"}, wantCode: ExitUsage, wantStderr: "invalid queue"},
			},
			noFiles: []string{".atta"},
		},
		{
			name: "ATTA_QUEUE selects the queue",
			steps: []step{
				{args: []string{"init"}, env: map[string]string{"ATTA_QUEUE": "review"}, wantStdout: `"review"`},
				{args: []string{"add", "x"}, env: map[string]string{"ATTA_QUEUE": "Bad Name"}, wantCode: ExitUsage},
			},
			wantFiles: []string{".atta/review.db"},
			noFiles:   []string{".atta/atta.db"},
		},
		{
			name: "ATTA_STORE_SQLITE_DIR moves queue files",
			steps: []step{
				{args: []string{"init"}, env: map[string]string{"ATTA_STORE_SQLITE_DIR": "queues"}},
			},
			wantFiles: []string{"queues/atta.db"},
			noFiles:   []string{".atta"},
		},
		{
			name: "commands on a missing queue point to init",
			steps: []step{
				{args: []string{"add", "x"}, wantCode: ExitError, wantStderr: `atta.db; to create it, run: atta init`},
				{
					args:       []string{"--queue", "review", "show", "T-0001"},
					wantCode:   ExitError,
					wantStderr: `review.db; to create it, run: atta --queue review init`,
				},
				{
					args:       []string{"--config", configFile, "--queue", "review", "add", "x"},
					wantCode:   ExitError,
					wantStderr: "to create it, run: atta --config " + configFile + " --queue review init",
				},
			},
			noFiles: []string{".atta"},
		},
		{
			name: "unknown store type is an error",
			steps: []step{
				{args: []string{"init"}, env: map[string]string{"ATTA_STORE_TYPE": "redis"}, wantCode: ExitError, wantStderr: `unknown store type "redis"`},
				{args: []string{"add", "x"}, env: map[string]string{"ATTA_STORE_TYPE": "redis"}, wantCode: ExitError},
			},
		},
		{
			name: "memory store needs no init and keeps nothing",
			steps: []step{
				{args: []string{"init"}, env: map[string]string{"ATTA_STORE_TYPE": "memory"}, wantStdout: `Created queue "atta" at memory`},
				{args: []string{"add", "x"}, env: map[string]string{"ATTA_STORE_TYPE": "memory"}, wantStdout: "T-0001"},
				{args: []string{"show", "T-0001"}, env: map[string]string{"ATTA_STORE_TYPE": "memory"}, wantCode: ExitError, wantStderr: "not found"},
			},
			noFiles: []string{".atta"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runSteps(t, tt.steps)

			for _, path := range tt.wantFiles {
				assert.FileExists(t, path)
			}

			for _, path := range tt.noFiles {
				assert.NoFileExists(t, path)
				assert.NoDirExists(t, path)
			}
		})
	}
}

func TestMissingQueueErrorNamesAbsolutePath(t *testing.T) {
	tests := []struct {
		name  string
		queue string
		hint  string
	}{
		{name: "default queue", queue: "atta", hint: "atta init"},
		{name: "named queue", queue: "review", hint: "atta --queue review init"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())

			cwd, err := os.Getwd()
			require.NoError(t, err)

			code, _, stderr := runInCwd(t, "--queue", tt.queue, "show", "T-0001")

			want := `queue "` + tt.queue + `" not found at ` + filepath.Join(cwd, ".atta", tt.queue+".db") +
				"; to create it, run: " + tt.hint

			assert.Equal(t, ExitError, code)
			assert.Contains(t, stderr, want)
			assert.NoDirExists(t, ".atta", "a failed open creates nothing")
		})
	}
}

func TestTaskCommands(t *testing.T) {
	initStep := step{args: []string{"init"}}

	tests := []struct {
		name  string
		steps []step
	}{
		{
			name: "add prints the new ID",
			steps: []step{
				initStep,
				{args: []string{"add", "Epic"}, wantStdout: "T-0001\n"},
				{args: []string{"add", "Sub", "--parent", "T-0001"}, wantStdout: "T-0002\n"},
			},
		},
		{
			name: "show prints the task as text",
			steps: []step{
				initStep,
				{args: []string{"add", "Epic", "--label", "a", "--label", "b", "--priority", "1", "--goal", "Ship it", "--body", "Details"}},
				{args: []string{"add", "Sub", "--parent", "T-0001"}},
				{args: []string{"show", "T-0001"}, wantStdout: "Title:       Epic\nStatus:      open\nPriority:    1\nParent:      -\nLabels:      a, b\n"},
				{args: []string{"show", "T-0001"}, wantStdout: "Children:    T-0002\n"},
				{args: []string{"show", "T-0001"}, wantStdout: "\nGoal:\nShip it\n\nBody:\nDetails\n"},
				{args: []string{"show", "T-0002"}, wantStdout: "Parent:      T-0001\n"},
			},
		},
		{
			name: "priority defaults to 2 and accepts 0",
			steps: []step{
				initStep,
				{args: []string{"add", "Default"}},
				{args: []string{"add", "Urgent", "--priority", "0"}},
				{args: []string{"show", "T-0001"}, wantStdout: "Priority:    2\n"},
				{args: []string{"show", "T-0002"}, wantStdout: "Priority:    0\n"},
			},
		},
		{
			name: "show of a missing task is not found",
			steps: []step{
				initStep,
				{args: []string{"show", "T-9999"}, wantCode: ExitError, wantStderr: "task T-9999 not found"},
			},
		},
		{
			name: "missing parent is rejected and nothing is created",
			steps: []step{
				initStep,
				{args: []string{"add", "Orphan", "--parent", "T-9999"}, wantCode: ExitError, wantStderr: "task T-9999 not found"},
				{args: []string{"show", "T-0001"}, wantCode: ExitError, wantStderr: "not found"},
				{args: []string{"add", "Root"}, wantStdout: "T-0001"},
			},
		},
		{
			name: "invalid input is a usage error",
			steps: []step{
				initStep,
				{args: []string{"add", "  "}, wantCode: ExitUsage, wantStderr: "invalid title: must not be empty"},
				{args: []string{"add", "x", "--priority", "-1"}, wantCode: ExitUsage, wantStderr: "invalid priority"},
				{args: []string{"add", "x", "--priority", "high"}, wantCode: ExitUsage},
				{args: []string{"add"}, wantCode: ExitUsage},
				{args: []string{"add", "a", "b"}, wantCode: ExitUsage},
				{args: []string{"show"}, wantCode: ExitUsage},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runSteps(t, tt.steps)
		})
	}
}

// showJSON is the JSON output of show.
type showJSON struct {
	ID        string   `json:"id"`
	ParentID  string   `json:"parent_id"`
	Status    string   `json:"status"`
	CreatedBy string   `json:"created_by"`
	Children  []string `json:"children"`
	Labels    []string `json:"labels"`
}

func TestShowJSON(t *testing.T) {
	runSteps(t, []step{
		{args: []string{"init"}},
		{args: []string{"add", "Epic"}, wantStdout: "T-0001"},
		{args: []string{"add", "Sub", "--parent", "T-0001"}, wantStdout: "T-0002"},
	})

	tests := []struct {
		name string
		id   string
		want showJSON
	}{
		{
			name: "parent lists its child and is open",
			id:   "T-0001",
			want: showJSON{ID: "T-0001", Status: "open", Children: []string{"T-0002"}, Labels: []string{}},
		},
		{
			name: "child has the parent and no children",
			id:   "T-0002",
			want: showJSON{ID: "T-0002", ParentID: "T-0001", Status: "open", Children: []string{}, Labels: []string{}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runInCwd(t, "show", tt.id, "--json")
			require.Equal(t, ExitOK, code, stderr)

			var got showJSON
			require.NoError(t, json.Unmarshal([]byte(stdout), &got), stdout)

			assert.NotEmpty(t, got.CreatedBy)
			got.CreatedBy = ""
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestAddJSON(t *testing.T) {
	runSteps(t, []step{{args: []string{"init"}}})

	code, stdout, stderr := runInCwd(t, "--json", "add", "Epic", "--label", "x")
	require.Equal(t, ExitOK, code, stderr)

	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(stdout), &got), stdout)

	assert.Equal(t, "T-0001", got["id"])
	assert.Equal(t, "Epic", got["title"])
	assert.Equal(t, "open", got["status"])
	assert.Equal(t, []any{"x"}, got["labels"])
	assert.InDelta(t, float64(core.DefaultPriority), got["priority"], 0)
}

func TestCreatedEventActor(t *testing.T) {
	host, err := os.Hostname()
	require.NoError(t, err)

	tests := []struct {
		env        map[string]string
		name       string
		wantPrefix string
		args       []string
	}{
		{name: "agent flag", args: []string{"--agent", "tester:1"}, wantPrefix: "tester:1"},
		{name: "ATTA_AGENT env", env: map[string]string{"ATTA_AGENT": "env-agent"}, wantPrefix: "env-agent"},
		{
			name:       "flag wins over env",
			args:       []string{"--agent", "flag-agent"},
			env:        map[string]string{"ATTA_AGENT": "env-agent"},
			wantPrefix: "flag-agent",
		},
		{name: "default is hostname:pid", wantPrefix: host + ":"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runSteps(t, []step{
				{args: []string{"init"}},
				{args: append(append([]string{}, tt.args...), "add", "Epic"), env: tt.env, wantStdout: "T-0001"},
				{args: append(append([]string{}, tt.args...), "add", "Sub", "--parent", "T-0001"), env: tt.env, wantStdout: "T-0002"},
			})

			ctx := context.Background()

			repo, err := sqlite.Open(ctx, sqlite.Config{Dir: sqlite.DefaultDir}, core.DefaultQueue)
			require.NoError(t, err)

			t.Cleanup(func() { assert.NoError(t, repo.Close()) })

			for _, id := range []core.ID{"T-0001", "T-0002"} {
				events, err := repo.TaskEvents(ctx, id)
				require.NoError(t, err)
				require.Len(t, events, 1)
				assert.Equal(t, core.EventCreated, events[0].Kind)
				assert.True(t, strings.HasPrefix(events[0].Actor, tt.wantPrefix),
					"actor %q should start with %q", events[0].Actor, tt.wantPrefix)

				task, err := repo.GetTask(ctx, id)
				require.NoError(t, err)
				assert.Equal(t, events[0].Actor, task.CreatedBy)
			}
		})
	}
}

func TestBlockCommand(t *testing.T) {
	initSteps := []step{
		{args: []string{"init"}},
		{args: []string{"add", "A"}},
		{args: []string{"add", "B"}},
		{args: []string{"add", "C"}},
	}

	tests := []struct {
		name     string
		steps    []step
		wantDeps []core.Dependency
	}{
		{
			name: "block prints the dependency",
			steps: []step{
				{args: []string{"block", "T-0001", "T-0002"}, wantStdout: "T-0001 blocks T-0002\n"},
				{args: []string{"--json", "block", "T-0002", "T-0003"}, wantStdout: `{"blocker":"T-0002","blocked":"T-0003"}` + "\n"},
				{args: []string{"block", "T-0001", "T-0002"}, wantStdout: "T-0001 blocks T-0002\n"},
			},
			wantDeps: []core.Dependency{{Blocker: "T-0001", Blocked: "T-0002"}, {Blocker: "T-0002", Blocked: "T-0003"}},
		},
		{
			name: "block prints and stores trimmed IDs",
			steps: []step{
				{args: []string{"block", " T-0001 ", "T-0002\t"}, wantStdout: "T-0001 blocks T-0002\n"},
				{args: []string{"--json", "block", " T-0002", "T-0003 "}, wantStdout: `{"blocker":"T-0002","blocked":"T-0003"}` + "\n"},
			},
			wantDeps: []core.Dependency{{Blocker: "T-0001", Blocked: "T-0002"}, {Blocker: "T-0002", Blocked: "T-0003"}},
		},
		{
			name: "a parent cannot block its child, but a child can block its parent",
			steps: []step{
				{args: []string{"add", "Sub", "--parent", "T-0001"}, wantStdout: "T-0004\n"},
				{args: []string{"block", "T-0001", "T-0004"}, wantCode: ExitError, wantStderr: "T-0001 cannot block T-0004: dependency cycle"},
				{args: []string{"block", "T-0002", "T-0004"}},
				{args: []string{"block", "T-0001", "T-0002"}, wantCode: ExitError, wantStderr: "T-0001 cannot block T-0002: dependency cycle"},
				{args: []string{"block", "T-0004", "T-0001"}, wantStdout: "T-0004 blocks T-0001\n"},
			},
			wantDeps: []core.Dependency{{Blocker: "T-0004", Blocked: "T-0001"}, {Blocker: "T-0002", Blocked: "T-0004"}},
		},
		{
			name: "a cycle is rejected and nothing is written",
			steps: []step{
				{args: []string{"block", "T-0001", "T-0002"}},
				{args: []string{"block", "T-0002", "T-0003"}},
				{args: []string{"block", "T-0002", "T-0001"}, wantCode: ExitError, wantStderr: "T-0002 cannot block T-0001: dependency cycle"},
				{args: []string{"block", "T-0003", "T-0001"}, wantCode: ExitError, wantStderr: "T-0003 cannot block T-0001: dependency cycle"},
				{args: []string{"block", "T-0001", "T-0001"}, wantCode: ExitError, wantStderr: "T-0001 cannot block T-0001: dependency cycle"},
			},
			wantDeps: []core.Dependency{{Blocker: "T-0001", Blocked: "T-0002"}, {Blocker: "T-0002", Blocked: "T-0003"}},
		},
		{
			name: "missing task is not found",
			steps: []step{
				{args: []string{"block", "T-9999", "T-0001"}, wantCode: ExitError, wantStderr: "task T-9999 not found"},
				{args: []string{"block", "T-0001", "T-9999"}, wantCode: ExitError, wantStderr: "task T-9999 not found"},
			},
			wantDeps: []core.Dependency{},
		},
		{
			name: "wrong arguments are usage errors",
			steps: []step{
				{args: []string{"block", "T-0001"}, wantCode: ExitUsage},
				{args: []string{"block", "T-0001", "T-0002", "T-0003"}, wantCode: ExitUsage},
				{args: []string{"block", " ", "T-0002"}, wantCode: ExitUsage, wantStderr: "invalid blocker"},
			},
			wantDeps: []core.Dependency{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runSteps(t, append(append([]step{}, initSteps...), tt.steps...))

			deps, err := openQueue(t).ListDependencies(context.Background())
			require.NoError(t, err)
			assert.Equal(t, tt.wantDeps, deps)
		})
	}
}

func TestCycleRecordsNoEvent(t *testing.T) {
	runSteps(t, []step{
		{args: []string{"init"}},
		{args: []string{"add", "A"}},
		{args: []string{"add", "B"}},
		{args: []string{"block", "T-0001", "T-0002"}},
		{args: []string{"block", "T-0002", "T-0001"}, wantCode: ExitError, wantStderr: "cycle"},
	})

	repo := openQueue(t)

	tests := []struct {
		name string
		id   core.ID
		want []core.EventKind
	}{
		{name: "the rejected blocked task", id: "T-0001", want: []core.EventKind{core.EventCreated}},
		{name: "the accepted blocked task", id: "T-0002", want: []core.EventKind{core.EventCreated, core.EventDependencyAdded}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events, err := repo.TaskEvents(context.Background(), tt.id)
			require.NoError(t, err)

			kinds := make([]core.EventKind, 0, len(events))
			for i := range events {
				kinds = append(kinds, events[i].Kind)
			}

			assert.Equal(t, tt.want, kinds)
		})
	}
}

func TestAddBlocks(t *testing.T) {
	tests := []struct {
		name     string
		steps    []step
		wantDeps []core.Dependency
	}{
		{
			name: "blocks is repeatable",
			steps: []step{
				{args: []string{"add", "C", "--blocks", "T-0002", "--blocks", "T-0001"}, wantStdout: "T-0003\n"},
				{args: []string{"ready"}, wantStdout: "T-0003  P2  C\n"},
			},
			wantDeps: []core.Dependency{{Blocker: "T-0003", Blocked: "T-0001"}, {Blocker: "T-0003", Blocked: "T-0002"}},
		},
		{
			name: "a missing blocked task is rejected and nothing is created",
			steps: []step{
				{args: []string{"add", "C", "--blocks", "T-0001", "--blocks", "T-9999"}, wantCode: ExitError, wantStderr: "task T-9999 not found"},
				{args: []string{"show", "T-0003"}, wantCode: ExitError, wantStderr: "not found"},
				{args: []string{"add", "D"}, wantStdout: "T-0003\n"},
			},
			wantDeps: []core.Dependency{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runSteps(t, append([]step{
				{args: []string{"init"}},
				{args: []string{"add", "A"}},
				{args: []string{"add", "B"}},
			}, tt.steps...))

			deps, err := openQueue(t).ListDependencies(context.Background())
			require.NoError(t, err)
			assert.Equal(t, tt.wantDeps, deps)
		})
	}
}

func TestTreeCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	mustRun(t, "init")

	assert.Empty(t, mustRun(t, "tree"), "an empty queue prints nothing")
	assert.Equal(t, "[]\n", mustRun(t, "tree", "--json"), "an empty queue is an empty array")

	mustRun(t, "add", "Epic")
	mustRun(t, "add", "A", "--parent", "T-0001")
	mustRun(t, "add", "B", "--parent", "T-0001")
	mustRun(t, "add", "Leaf", "--parent", "T-0003")
	mustRun(t, "add", "Other")
	mustRun(t, "block", "T-0002", "T-0003")
	mustRun(t, "block", "T-0005", "T-0002")
	setStatus(t, "T-0005", core.StatusDone)

	tests := []struct {
		name string
		want string
		args []string
	}{
		{
			name: "whole forest",
			want: "T-0001 [open] Epic\n  T-0002 [open] A\n  T-0003 [blocked] B\n    T-0004 [open] Leaf\nT-0005 [done] Other\n",
		},
		{
			name: "subtree",
			args: []string{"T-0003"},
			want: "T-0003 [blocked] B\n  T-0004 [open] Leaf\n",
		},
		{
			name: "subtree with a padded ID",
			args: []string{" T-0003 "},
			want: "T-0003 [blocked] B\n  T-0004 [open] Leaf\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, mustRun(t, append([]string{"tree"}, tt.args...)...))
		})
	}

	code, _, stderr := runInCwd(t, "tree", "a", "b")
	assert.Equal(t, ExitUsage, code, stderr)
}

// treeJSON is the JSON output of one tree node.
type treeJSON struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Status    string     `json:"status"`
	Labels    []string   `json:"labels"`
	BlockedBy []string   `json:"blocked_by"`
	Children  []treeJSON `json:"children"`
	Priority  int        `json:"priority"`
}

func TestTreeJSON(t *testing.T) {
	runSteps(t, []step{
		{args: []string{"init"}},
		{args: []string{"add", "Epic", "--label", "x", "--priority", "1"}},
		{args: []string{"add", "A", "--parent", "T-0001"}},
		{args: []string{"add", "B", "--parent", "T-0001", "--blocks", "T-0002"}},
	})

	a := treeJSON{ID: "T-0002", Title: "A", Status: "blocked", Priority: 2, Labels: []string{}, BlockedBy: []string{"T-0003"}, Children: []treeJSON{}}
	b := treeJSON{ID: "T-0003", Title: "B", Status: "open", Priority: 2, Labels: []string{}, BlockedBy: []string{}, Children: []treeJSON{}}
	epic := treeJSON{ID: "T-0001", Title: "Epic", Status: "open", Priority: 1, Labels: []string{"x"}, BlockedBy: []string{}, Children: []treeJSON{a, b}}

	tests := []struct {
		name string
		args []string
		want []treeJSON
	}{
		{name: "forest", want: []treeJSON{epic}},
		{name: "subtree is a one-element array", args: []string{"T-0002"}, want: []treeJSON{a}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout := mustRun(t, append([]string{"tree", "--json"}, tt.args...)...)

			var got []treeJSON
			require.NoError(t, json.Unmarshal([]byte(stdout), &got), stdout)
			assert.Equal(t, tt.want, got)

			assert.Equal(t, stdout, mustRun(t, append([]string{"tree", "--json"}, tt.args...)...), "output is stable")
		})
	}

	code, _, stderr := runInCwd(t, "tree", "T-9999")
	assert.Equal(t, ExitError, code)
	assert.Contains(t, stderr, "task T-9999 not found")
}
