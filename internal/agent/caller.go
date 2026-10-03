package agent

import "context"

// Identitas pemanggil operasi multi-agent (M-3).
//
// M-2 menyimpan konteks giliran di r.curConvID/r.curOrchID — global untuk
// seluruh runtime. Itu cukup selama hanya orchestrator yang bisa memanggil
// operasi. Dengan 10 worker paralel, SETIAP worker bisa memanggil
// agent_spawn/agent_send, dan "siapa pemanggil" tidak lagi bisa dibaca dari
// satu variabel global: dua worker yang spawn bersamaan akan saling menimpa
// parent-nya.
//
// Identitas pemanggil adalah data request-scoped — bentuknya persis seperti
// identity di middleware HTTP — jadi ia lewat context.Value, bukan parameter
// tool (parameter tool divalidasi gateway; nama tak dikenal ditolak) dan
// bukan field runtime (itu kembali ke masalah global).
type agentCaller struct {
	// AgentID: baris agen pemanggil. Kosong berarti tidak diketahui —
	// pemanggil di luar giliran (dev/test) dan di-fallback ke turnCtx.
	AgentID string
	// ConvID: conversation AKAR (milik user) — tempat baris agen ditulis
	// dan task dijalankan. Untuk worker ini taskConvID-nya, bukan
	// conversation histori LLM-nya.
	ConvID string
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

// resolveCaller mengembalikan (convID, agentID) pemanggil operasi.
//
// Urutan: identitas di ctx dulu (worker/loop), lalu konteks giliran
// (orchestrator turn via Send), terakhir kosong (pemanggil langsung tanpa
// giliran — opSpawn akan menolaknya).
func (r *Runtime) resolveCaller(ctx context.Context) (convID, agentID string) {
	if c, ok := callerFromCtx(ctx); ok && c.AgentID != "" {
		return c.ConvID, c.AgentID
	}
	return r.turnCtx()
}
