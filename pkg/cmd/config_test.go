package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// parseRootFlags returns the root command's persistent flags parsed from args.
func parseRootFlags(t *testing.T, args ...string) *pflag.FlagSet {
	t.Helper()

	flags := InitCommand(BuildInfo{AppName: "atta"}).PersistentFlags()
	require.NoError(t, flags.Parse(args))

	return flags
}

// writeConfig writes data to a config file in a temp dir and returns its path.
func writeConfig(t *testing.T, name, data string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(data), 0o600))

	return path
}

func TestLoadConfigPrecedence(t *testing.T) {
	const fileConfig = "log_level: warn\nlog_text: false\n"

	tests := []struct {
		env      map[string]string
		want     appConfig
		name     string
		file     string
		flagArgs []string
	}{
		{
			name: "defaults when nothing is set",
			want: appConfig{LogLevel: "info", LogText: true},
		},
		{
			name: "file overrides defaults",
			file: fileConfig,
			want: appConfig{LogLevel: "warn", LogText: false},
		},
		{
			name: "env overrides file",
			file: fileConfig,
			env:  map[string]string{"ATTA_LOG_LEVEL": "debug", "ATTA_LOG_TEXT": "true"},
			want: appConfig{LogLevel: "debug", LogText: true},
		},
		{
			name: "env overrides defaults without file",
			env:  map[string]string{"ATTA_LOG_LEVEL": "debug"},
			want: appConfig{LogLevel: "debug", LogText: true},
		},
		{
			name:     "flag overrides env and file",
			file:     fileConfig,
			env:      map[string]string{"ATTA_LOG_LEVEL": "debug", "ATTA_LOG_TEXT": "true"},
			flagArgs: []string{"--log-level=error", "--log-text=false"},
			want:     appConfig{LogLevel: "error", LogText: false},
		},
		{
			name: "env without prefix is ignored",
			env:  map[string]string{"LOG_LEVEL": "debug"},
			want: appConfig{LogLevel: "info", LogText: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			args := tt.flagArgs

			if tt.file != "" {
				args = append(args, "--config", writeConfig(t, "config.yml", tt.file))
			} else {
				t.Chdir(t.TempDir()) // no file at the default path
			}

			cfg, err := loadConfig(parseRootFlags(t, args...))
			require.NoError(t, err)

			assert.Equal(t, tt.want.LogLevel, cfg.LogLevel)
			assert.Equal(t, tt.want.LogText, cfg.LogText)
		})
	}
}

func TestLoadConfigQueueAndStore(t *testing.T) {
	const fileConfig = "queue_name: from-file\nagent: file-agent\nstore:\n  type: memory\n  sqlite:\n    dir: file-dir\n"

	tests := []struct {
		env       map[string]string
		name      string
		file      string
		wantQueue string
		wantAgent string
		wantType  string
		wantDir   string
		flagArgs  []string
	}{
		{
			name:      "defaults",
			wantQueue: "atta",
			wantType:  "sqlite",
			wantDir:   ".atta",
		},
		{
			name:      "file sets every key",
			file:      fileConfig,
			wantQueue: "from-file",
			wantAgent: "file-agent",
			wantType:  "memory",
			wantDir:   "file-dir",
		},
		{
			name: "env overrides file",
			file: fileConfig,
			env: map[string]string{
				"ATTA_QUEUE":            "from-env",
				"ATTA_AGENT":            "env-agent",
				"ATTA_STORE_TYPE":       "sqlite",
				"ATTA_STORE_SQLITE_DIR": "env-dir",
			},
			wantQueue: "from-env",
			wantAgent: "env-agent",
			wantType:  "sqlite",
			wantDir:   "env-dir",
		},
		{
			name:      "store type is lower-cased",
			env:       map[string]string{"ATTA_STORE_TYPE": "SQLite"},
			wantQueue: "atta",
			wantType:  "sqlite",
			wantDir:   ".atta",
		},
		{
			name:      "store type is trimmed",
			file:      "store:\n  type: \" Memory \"\n",
			wantQueue: "atta",
			wantType:  "memory",
			wantDir:   ".atta",
		},
		{
			name:      "ATTA_QUEUE_NAME also sets the queue",
			env:       map[string]string{"ATTA_QUEUE_NAME": "long-form"},
			wantQueue: "long-form",
			wantType:  "sqlite",
			wantDir:   ".atta",
		},
		{
			name:      "flags override env",
			env:       map[string]string{"ATTA_QUEUE": "from-env", "ATTA_AGENT": "env-agent"},
			flagArgs:  []string{"--queue", "from-flag", "--agent", "flag-agent"},
			wantQueue: "from-flag",
			wantAgent: "flag-agent",
			wantType:  "sqlite",
			wantDir:   ".atta",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			args := tt.flagArgs

			if tt.file != "" {
				args = append(args, "--config", writeConfig(t, "config.yml", tt.file))
			} else {
				t.Chdir(t.TempDir())
			}

			cfg, err := loadConfig(parseRootFlags(t, args...))
			require.NoError(t, err)

			assert.Equal(t, tt.wantQueue, cfg.QueueName)
			assert.Equal(t, tt.wantAgent, cfg.Agent)
			assert.Equal(t, tt.wantType, cfg.Store.Type)
			assert.Equal(t, tt.wantDir, cfg.Store.SQLite.Dir)
		})
	}
}

func TestLoadConfigFile(t *testing.T) {
	tests := []struct {
		setup     func(t *testing.T) []string
		name      string
		wantLevel string
		wantFile  bool
		wantErr   bool
	}{
		{
			name: "missing default file uses defaults",
			setup: func(t *testing.T) []string {
				t.Helper()
				t.Chdir(t.TempDir())

				return nil
			},
			wantLevel: "info",
		},
		{
			name: "default file is read when present",
			setup: func(t *testing.T) []string {
				t.Helper()

				dir := t.TempDir()
				require.NoError(t, os.MkdirAll(filepath.Join(dir, ".atta"), 0o750))
				require.NoError(t, os.WriteFile(filepath.Join(dir, defaultConfigPath), []byte("log_level: warn\n"), 0o600))
				t.Chdir(dir)

				return nil
			},
			wantLevel: "warn",
			wantFile:  true,
		},
		{
			name: "JSON file is supported",
			setup: func(t *testing.T) []string {
				t.Helper()

				return []string{"--config", writeConfig(t, "config.json", `{"log_level": "error"}`)}
			},
			wantLevel: "error",
			wantFile:  true,
		},
		{
			name: "missing explicit file is an error",
			setup: func(t *testing.T) []string {
				t.Helper()

				return []string{"--config", filepath.Join(t.TempDir(), "missing.yml")}
			},
			wantErr: true,
		},
		{
			name: "unparseable file is an error",
			setup: func(t *testing.T) []string {
				t.Helper()

				return []string{"--config", writeConfig(t, "config.yml", "invalid yaml")}
			},
			wantErr: true,
		},
		{
			name: "wrong value type is an error",
			setup: func(t *testing.T) []string {
				t.Helper()

				return []string{"--config", writeConfig(t, "config.yml", "log_text: [1, 2]\n")}
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := loadConfig(parseRootFlags(t, tt.setup(t)...))

			if tt.wantErr {
				assert.Error(t, err)
				assert.Nil(t, cfg)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.wantLevel, cfg.LogLevel)
			assert.Equal(t, tt.wantFile, cfg.file != "")
		})
	}
}
