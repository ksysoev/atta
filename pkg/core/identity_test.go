package core

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIdentityContext(t *testing.T) {
	tests := []struct {
		ctx       context.Context
		name      string
		wantAgent string
		wantClaim string
	}{
		{
			name: "empty context",
			ctx:  context.Background(),
		},
		{
			name:      "agent only",
			ctx:       WithAgentID(context.Background(), "host:42"),
			wantAgent: "host:42",
		},
		{
			name:      "agent and claim",
			ctx:       WithClaimID(WithAgentID(context.Background(), "host:42"), "c-1"),
			wantAgent: "host:42",
			wantClaim: "c-1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.wantAgent, AgentID(tt.ctx))
			assert.Equal(t, tt.wantClaim, ClaimID(tt.ctx))
		})
	}
}
