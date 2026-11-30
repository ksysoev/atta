package cmd

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExitCode(t *testing.T) {
	tests := []struct {
		err  error
		name string
		want int
	}{
		{name: "nil error", err: nil, want: ExitOK},
		{name: "plain error", err: errors.New("boom"), want: ExitError},
		{name: "usage error", err: NewUsageError(errors.New("bad flag")), want: ExitUsage},
		{name: "wrapped usage error", err: fmt.Errorf("ctx: %w", NewUsageError(errors.New("bad"))), want: ExitUsage},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ExitCode(tt.err))
		})
	}
}

func TestUsageError(t *testing.T) {
	inner := errors.New("unknown flag: --nope")
	err := NewUsageError(inner)

	assert.Equal(t, "unknown flag: --nope", err.Error())
	assert.ErrorIs(t, err, inner)
}
