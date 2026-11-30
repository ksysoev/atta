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
	tests := []struct {
		ctx  context.Context
		want map[string]any
		name string
		skip []string
	}{
		{
			name: "no identity in context",
			ctx:  context.Background(),
			want: map[string]any{"app": "atta", "ver": "dev"},
			skip: []string{"agent_id", "claim_id"},
		},
		{
			name: "agent and claim from context",
			ctx:  core.WithClaimID(core.WithAgentID(context.Background(), "host:42"), "c-1"),
			want: map[string]any{"app": "atta", "ver": "dev", "agent_id": "host:42", "claim_id": "c-1"},
		},
		{
			name: "agent only",
			ctx:  core.WithAgentID(context.Background(), "host:42"),
			want: map[string]any{"agent_id": "host:42"},
			skip: []string{"claim_id"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			logger := slog.New(ContextHandler{
				Handler: slog.NewJSONHandler(&buf, nil),
				app:     "atta",
				ver:     "dev",
			}).With("extra", "kept")

			logger.InfoContext(tt.ctx, "hello")

			var record map[string]any
			require.NoError(t, json.Unmarshal(buf.Bytes(), &record))

			assert.Equal(t, "kept", record["extra"])

			for key, value := range tt.want {
				assert.Equal(t, value, record[key], key)
			}

			for _, key := range tt.skip {
				assert.NotContains(t, record, key)
			}
		})
	}
}
