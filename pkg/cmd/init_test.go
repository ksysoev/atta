package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInitCommand(t *testing.T) {
	cmd := InitCommand(BuildInfo{AppName: "atta", Version: "1.2.3"})

	assert.Equal(t, "atta", cmd.Use)
	assert.Equal(t, "1.2.3", cmd.Version)
	assert.NotEmpty(t, cmd.Short)

	names := make([]string, 0, len(cmd.Commands()))
	for _, sub := range cmd.Commands() {
		names = append(names, sub.Name())
	}

	assert.ElementsMatch(t, []string{"init", "add", "show", "block", "ready", "tree"}, names)
}

func TestInitCommandFlagDefaults(t *testing.T) {
	flags := InitCommand(BuildInfo{AppName: "atta"}).PersistentFlags()

	tests := []struct {
		name string
		want string
	}{
		{name: "log-level", want: "info"},
		{name: "log-text", want: "true"},
		{name: "config", want: ".atta/config.yml"},
		{name: "json", want: "false"},
		{name: "queue", want: "atta"},
		{name: "agent", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flag := flags.Lookup(tt.name)
			require.NotNil(t, flag)
			assert.Equal(t, tt.want, flag.DefValue)
		})
	}
}

// runRoot executes the root command with args in an empty temp dir and returns the exit code
// and what was written to stdout and stderr.
func runRoot(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	t.Chdir(t.TempDir())

	return runInCwd(t, args...)
}

// runInCwd executes the root command with args in the current directory and returns the exit
// code and what was written to stdout and stderr.
func runInCwd(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	keepDefaultLogger(t)

	var out, errOut bytes.Buffer

	cmd := InitCommand(BuildInfo{AppName: "atta", Version: "1.2.3"})
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)

	code = Execute(context.Background(), cmd)

	return code, out.String(), errOut.String()
}

func TestRootCommand(t *testing.T) {
	invalidConfig := filepath.Join(t.TempDir(), "config.yml")
	require.NoError(t, os.WriteFile(invalidConfig, []byte("log_level: [oops"), 0o600))

	tests := []struct {
		env            map[string]string
		name           string
		wantStdout     string
		wantStderr     string
		notInStdout    string
		notInStderr    string
		args           []string
		wantCode       int
		wantEmptyError bool
	}{
		{
			name:           "no args prints help with defaults",
			wantCode:       ExitOK,
			wantStdout:     "Usage:",
			wantEmptyError: true,
		},
		{
			name:       "help flag",
			args:       []string{"--help"},
			wantCode:   ExitOK,
			wantStdout: "--json",
		},
		{
			name:       "version flag",
			args:       []string{"--version"},
			wantCode:   ExitOK,
			wantStdout: "atta version 1.2.3",
		},
		{
			name:        "unknown flag is a usage error",
			args:        []string{"--nope"},
			wantCode:    ExitUsage,
			wantStderr:  "Run 'atta --help' for usage.",
			notInStdout: "Usage:",
		},
		{
			name:       "unexpected argument is a usage error",
			args:       []string{"nope"},
			wantCode:   ExitUsage,
			wantStderr: `unknown command "nope"`,
		},
		{
			name:       "invalid config file is an error",
			args:       []string{"--config", invalidConfig},
			wantCode:   ExitError,
			wantStderr: "failed to read config file " + invalidConfig,
		},
		{
			name:       "missing explicit config file is an error",
			args:       []string{"--config", "missing.yml"},
			wantCode:   ExitError,
			wantStderr: "failed to read config file missing.yml",
		},
		{
			name:       "invalid log level flag is a usage error",
			args:       []string{"--log-level", "loud"},
			wantCode:   ExitUsage,
			wantStderr: `invalid log level "loud"`,
		},
		{
			name:       "invalid log level from env is an error",
			env:        map[string]string{"ATTA_LOG_LEVEL": "loud"},
			wantCode:   ExitError,
			wantStderr: `invalid log level "loud"`,
		},
		{
			name:        "debug logs from env go to stderr only",
			env:         map[string]string{"ATTA_LOG_LEVEL": "debug"},
			args:        []string{"--json"},
			wantCode:    ExitOK,
			wantStderr:  "config loaded",
			notInStdout: "config loaded",
		},
		{
			name:        "JSON logs go to stderr only",
			args:        []string{"--log-level", "debug", "--log-text=false"},
			wantCode:    ExitOK,
			wantStderr:  `"msg":"config loaded"`,
			notInStdout: "config loaded",
		},
		{
			name:        "info level hides debug logs",
			wantCode:    ExitOK,
			notInStderr: "config loaded",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			code, stdout, stderr := runRoot(t, tt.args...)

			assert.Equal(t, tt.wantCode, code, "stderr: %s", stderr)
			assert.Contains(t, stdout, tt.wantStdout)
			assert.Contains(t, stderr, tt.wantStderr)

			if tt.notInStdout != "" {
				assert.NotContains(t, stdout, tt.notInStdout)
			}

			if tt.notInStderr != "" {
				assert.NotContains(t, stderr, tt.notInStderr)
			}

			if tt.wantEmptyError {
				assert.Empty(t, stderr)
			}
		})
	}
}
