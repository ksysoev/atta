package cmd

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ksysoev/atta/pkg/core"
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
		{name: "validation error", err: fmt.Errorf("ctx: %w", core.NewValidationError("title", "empty")), want: ExitUsage},
		{name: "not found error", err: fmt.Errorf("ctx: %w", core.NewTaskNotFoundError("T-9999")), want: ExitError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ExitCode(tt.err))
		})
	}
}

func TestUsageError(t *testing.T) {
	tests := []struct {
		inner error
		name  string
	}{
		{name: "flag error", inner: errors.New("unknown flag: --nope")},
		{name: "wrapped error", inner: fmt.Errorf("parse: %w", errors.New("bad value"))},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := NewUsageError(tt.inner)

			assert.Equal(t, tt.inner.Error(), err.Error())
			assert.ErrorIs(t, err, tt.inner)
		})
	}
}
