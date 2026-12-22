package gateway

import "context"

// RunID and ProjectID travel in the execution context from the runtime /
// Playbook runner to the gateway choke point. They are execution metadata,
// never tool params, and do not alter authorization: scope, mode, deny
// lists, gates, and audit still read their existing sources.
type runCtxKey struct{}
type projectCtxKey struct{}

// WithRunID attaches the active Run ID to ctx.
func WithRunID(ctx context.Context, runID string) context.Context {
	return context.WithValue(ctx, runCtxKey{}, runID)
}

// RunIDFromContext returns the active Run ID ("" when absent).
func RunIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(runCtxKey{}).(string)
	return v
}

// WithProjectID attaches the project association for runs without a
// conversation (Playbook runs). A real conversation still resolves its own
// project authoritatively inside the gateway.
func WithProjectID(ctx context.Context, projectID string) context.Context {
	return context.WithValue(ctx, projectCtxKey{}, projectID)
}

// ProjectIDFromContext returns the fallback project ID ("" when absent).
func ProjectIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(projectCtxKey{}).(string)
	return v
}

// projectIDFor resolves the project for a gateway call: a real conversation
// always wins (and never borrows a project from context); without a
// conversation, the Run's explicit project applies.
func (g *Gateway) projectIDFor(ctx context.Context, convID string) string {
	if convID != "" {
		if conv, err := g.db.GetConversation(ctx, convID); err == nil {
			return conv.WorkspaceID
		}
		return ""
	}
	return ProjectIDFromContext(ctx)
}
