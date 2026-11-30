package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ksysoev/atta/pkg/core"
)

// keepDefaultLogger restores the default slog logger when the test ends.
func keepDefaultLogger(t *testing.T) {
	t.Helper()

	prev := slog.Default()

	t.Cleanup(func() { slog.SetDefault(prev) })
}

func TestInitLogger(t *testing.T) {
	build := BuildInfo{AppName: "test-app", Version: "1.0.0"}

	tests := []struct {
		name     string
		wantText string
		cfg      appConfig
		wantErr  bool
	}{
		{
			name:     "text format",
			cfg:      appConfig{LogLevel: "info", LogText: true},
			wantText: "msg=hello",
		},
		{
			name:     "JSON format",
			cfg:      appConfig{LogLevel: "debug", LogText: false},
			wantText: `"msg":"hello"`,
		},
		{
			name:    "invalid log level",
			cfg:     appConfig{LogLevel: "invalid", LogText: true},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			keepDefaultLogger(t)

			var buf bytes.Buffer

			err := initLogger(&buf, &tt.cfg, build)
			if tt.wantErr {
				assert.Error(t, err)

				return
			}

			require.NoError(t, err)

			slog.Info("hello")

			assert.Contains(t, buf.String(), tt.wantText)
			assert.Contains(t, buf.String(), "test-app")
			assert.Contains(t, buf.String(), "1.0.0")
		})
	}
}

func TestContextHandler(t *testing.T) {
	identity := core.WithClaimID(core.WithAgentID(context.Background(), "host:42"), "c-1")

	tests := []struct {
		ctx    context.Context
		derive func(*slog.Logger) *slog.Logger
		want   map[string]any
		name   string
		absent []string
	}{
		{
			name:   "no identity in context",
			ctx:    context.Background(),
			want:   map[string]any{"app": "atta", "ver": "dev", "msg": "hello"},
			absent: []string{"agent_id", "claim_id"},
		},
		{
			name: "agent and claim from context",
			ctx:  identity,
			want: map[string]any{"app": "atta", "ver": "dev", "agent_id": "host:42", "claim_id": "c-1"},
		},
		{
			name:   "agent only",
			ctx:    core.WithAgentID(context.Background(), "host:42"),
			want:   map[string]any{"agent_id": "host:42"},
			absent: []string{"claim_id"},
		},
		{
			name:   "attrs added with With are kept",
			ctx:    identity,
			derive: func(l *slog.Logger) *slog.Logger { return l.With("extra", "kept") },
			want:   map[string]any{"extra": "kept", "agent_id": "host:42", "app": "atta"},
		},
		{
			name:   "group without identity keeps app at top level",
			ctx:    context.Background(),
			derive: func(l *slog.Logger) *slog.Logger { return l.WithGroup("task").With("id", "t-1") },
			want: map[string]any{
				"app":  "atta",
				"task": map[string]any{"id": "t-1", "n": float64(2)},
			},
			absent: []string{"agent_id"},
		},
		{
			name:   "group does not capture context attrs",
			ctx:    identity,
			derive: func(l *slog.Logger) *slog.Logger { return l.With("before", 1).WithGroup("task").With("id", "t-1") },
			want: map[string]any{
				"app":      "atta",
				"ver":      "dev",
				"agent_id": "host:42",
				"claim_id": "c-1",
				"before":   float64(1),
				"task":     map[string]any{"id": "t-1", "n": float64(2)},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			logger := slog.New(NewContextHandler(slog.NewJSONHandler(&buf, nil), "atta", "dev"))
			if tt.derive != nil {
				logger = tt.derive(logger)
			}

			logger.InfoContext(tt.ctx, "hello", "n", 2)

			var record map[string]any
			require.NoError(t, json.Unmarshal(buf.Bytes(), &record), buf.String())

			for key, value := range tt.want {
				assert.Equal(t, value, record[key], key)
			}

			for _, key := range tt.absent {
				assert.NotContains(t, record, key)
			}
		})
	}
}

func TestContextHandlerEnabled(t *testing.T) {
	handler := NewContextHandler(slog.NewJSONHandler(&bytes.Buffer{}, &slog.HandlerOptions{Level: slog.LevelWarn}), "atta", "dev")

	tests := []struct {
		name  string
		level slog.Level
		want  bool
	}{
		{name: "below level", level: slog.LevelInfo, want: false},
		{name: "at level", level: slog.LevelWarn, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, handler.Enabled(context.Background(), tt.level))
		})
	}
}
