// Package core provides atta's business logic: tasks, claims, leases and the
// context passed between agents. Interfaces for the storage it consumes are
// declared here, next to the code that uses them.
package core

import "context"

type ctxKey int

const (
	agentIDKey ctxKey = iota
	claimIDKey
)

// WithAgentID returns a copy of ctx that carries the given agent identity.
func WithAgentID(ctx context.Context, agentID string) context.Context {
	return context.WithValue(ctx, agentIDKey, agentID)
}

// AgentID returns the agent identity stored in ctx, or an empty string if there is none.
func AgentID(ctx context.Context) string {
	id, _ := ctx.Value(agentIDKey).(string)

	return id
}

// WithClaimID returns a copy of ctx that carries the given claim ID.
func WithClaimID(ctx context.Context, claimID string) context.Context {
	return context.WithValue(ctx, claimIDKey, claimID)
}

// ClaimID returns the claim ID stored in ctx, or an empty string if there is none.
func ClaimID(ctx context.Context) string {
	id, _ := ctx.Value(claimIDKey).(string)

	return id
}
