package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestInitHint(t *testing.T) {
	tests := []struct {
		name string
		want string
		cfg  appConfig
	}{
		{name: "default queue", cfg: appConfig{QueueName: "atta"}, want: "atta init"},
		{name: "named queue", cfg: appConfig{QueueName: "review"}, want: "atta --queue review init"},
		{
			name: "explicit config",
			cfg:  appConfig{QueueName: "atta", explicitFile: "conf/atta.yml"},
			want: "atta --config conf/atta.yml init",
		},
		{
			name: "explicit config and named queue",
			cfg:  appConfig{QueueName: "review", explicitFile: "/etc/atta.yml"},
			want: "atta --config /etc/atta.yml --queue review init",
		},
		{
			name: "config path with a space is single-quoted",
			cfg:  appConfig{QueueName: "atta", explicitFile: "my dir/atta.yml"},
			want: `atta --config 'my dir/atta.yml' init`,
		},
		{
			name: "dollar sign is not expanded",
			cfg:  appConfig{QueueName: "atta", explicitFile: "$HOME/atta.yml"},
			want: `atta --config '$HOME/atta.yml' init`,
		},
		{
			name: "single quote is escaped",
			cfg:  appConfig{QueueName: "atta", explicitFile: "it's.yml"},
			want: `atta --config 'it'\''s.yml' init`,
		},
		{
			name: "double quote and backslash are literal",
			cfg:  appConfig{QueueName: "atta", explicitFile: `a"b\\c.yml`},
			want: `atta --config 'a"b\\c.yml' init`,
		},
		{
			name: "default config file read implicitly is not repeated",
			cfg:  appConfig{QueueName: "atta", file: ".atta/config.yml"},
			want: "atta init",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, initHint(&tt.cfg))
		})
	}
}
