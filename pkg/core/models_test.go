package core

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateQueueName(t *testing.T) {
	tests := []struct {
		name    string
		queue   string
		wantErr bool
	}{
		{name: "default", queue: DefaultQueue},
		{name: "digits, dash and underscore", queue: "review-2_x"},
		{name: "empty", queue: "", wantErr: true},
		{name: "space", queue: "Bad Name", wantErr: true},
		{name: "upper case", queue: "Review", wantErr: true},
		{name: "path separator", queue: "../x", wantErr: true},
		{name: "dot", queue: "a.b", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateQueueName(tt.queue)

			if tt.wantErr {
				assert.ErrorIs(t, err, ErrInvalid)

				return
			}

			assert.NoError(t, err)
		})
	}
}

func TestTaskDetailsJSON(t *testing.T) {
	tests := []struct {
		want    map[string]any
		name    string
		absent  []string
		details TaskDetails
	}{
		{
			name:    "root task omits parent_id",
			details: TaskDetails{Task: Task{ID: "T-0001", Status: StatusOpen, Labels: []string{}}, Children: []ID{"T-0002"}},
			want:    map[string]any{"id": "T-0001", "status": "open", "labels": []any{}, "children": []any{"T-0002"}},
			absent:  []string{"parent_id"},
		},
		{
			name:    "child task has parent_id",
			details: TaskDetails{Task: Task{ID: "T-0002", ParentID: "T-0001"}, Children: []ID{}},
			want:    map[string]any{"id": "T-0002", "parent_id": "T-0001", "children": []any{}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.details)
			require.NoError(t, err)

			var got map[string]any
			require.NoError(t, json.Unmarshal(data, &got))

			for key, value := range tt.want {
				assert.Equal(t, value, got[key], key)
			}

			for _, key := range tt.absent {
				assert.NotContains(t, got, key)
			}
		})
	}
}
