package core

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTypedErrors(t *testing.T) {
	sentinels := []error{ErrNotFound, ErrConflict, ErrInvalid, ErrQueueNotFound}

	tests := []struct {
		err      error
		sentinel error
		name     string
		wantMsg  string
	}{
		{
			name:     "task not found",
			err:      NewTaskNotFoundError("T-9999"),
			sentinel: ErrNotFound,
			wantMsg:  "task T-9999 not found",
		},
		{
			name:     "conflict",
			err:      NewConflictError("task T-0001 already exists"),
			sentinel: ErrConflict,
			wantMsg:  "conflict: task T-0001 already exists",
		},
		{
			name:     "validation",
			err:      NewValidationError("title", "must not be empty"),
			sentinel: ErrInvalid,
			wantMsg:  "invalid title: must not be empty",
		},
		{
			name:     "queue not found",
			err:      NewQueueNotFoundError("review", ""),
			sentinel: ErrQueueNotFound,
			wantMsg:  `queue "review" not found`,
		},
		{
			name:     "queue not found at a location",
			err:      NewQueueNotFoundError("review", "/repo/.atta/review.db"),
			sentinel: ErrQueueNotFound,
			wantMsg:  `queue "review" not found at /repo/.atta/review.db`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wrapped := fmt.Errorf("context: %w", tt.err)

			assert.Equal(t, tt.wantMsg, tt.err.Error())
			assert.ErrorIs(t, wrapped, tt.sentinel)

			for _, other := range sentinels {
				if !errors.Is(other, tt.sentinel) {
					assert.NotErrorIs(t, wrapped, other)
				}
			}
		})
	}
}
