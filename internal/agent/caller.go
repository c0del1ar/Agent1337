package agent

import "context"

// Caller identity belongs to the invocation context and is inherited by
// tool calls. Multiple conversations can execute independently.
type agentCaller struct {
	// AgentID: baris agen pemanggil. Kosong berarti identitas tidak tersedia.
	AgentID string
	// ConvID: conversation AKAR (milik user) — tempat baris agen ditulis
	// dan task dijalankan. Untuk worker ini taskConvID-nya, bukan
	// conversation histori LLM-nya.
	ConvID       string
	Orchestrator bool
}

type callerCtxKey struct{}

// withAgentCaller melampirkan identitas pemanggil ke ctx. Dipanggil satu
// kali di awal runAgentLoop untuk worker, dan di Send untuk orchestrator.
func withAgentCaller(ctx context.Context, c agentCaller) context.Context {
	return context.WithValue(ctx, callerCtxKey{}, c)
}

// callerFromCtx membaca identitas pemanggil; ok=false kalau tidak ada.
func callerFromCtx(ctx context.Context) (agentCaller, bool) {
	c, ok := ctx.Value(callerCtxKey{}).(agentCaller)
	return c, ok
}

func (r *Runtime) resolveCaller(ctx context.Context) (convID, agentID string) {
	if c, ok := callerFromCtx(ctx); ok {
		return c.ConvID, c.AgentID
	}
	return "", ""
}
