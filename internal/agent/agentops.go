package agent

import "agent1337/internal/registry"

// Manifest operasi multi-agent (PLAN/11 §3.5).
//
// Sifat penting: kind utility, TIDAK punya Run, dan TIDAK punya artifact
// sendiri. Orkestrasi agen bukan manajemen task — berbeda dengan
// `port_scan`, yang menghasilkan baris terstruktur di report.
// Dispatch-nya di-intercept gateway lewat gateway.AgentOp, bukan lewat
// tool run biasa; lihat gateway.isAgentOp.
//
// Tool ini sengaja TIDAK masuk tools.RegisterAll(). Daftarnya milik runtime
// agent karena harus ikut ke prompt hanya ketika runtime-nya hidup;
// didaftarkan sebagai tool fixed akan membuat model bisa memanggil operasi
// multi-agent di build/dev mode yang runtime-nya belum terpasang, dan
// gateway akan menolaknya dengan "multi-agent runtime tidak aktif" —
// UX yang mahal untuk sesuatu yang memang belum bisa dipakai.

// AgentSpawn membuat worker baru dan memberi objective.
func AgentSpawn() *registry.Tool {
	return &registry.Tool{
		Name:        "agent_spawn",
		Version:     "1.0.0",
		Category:    "agent",
		Kind:        registry.KindUtility,
		Description: "Spawn a worker agent with its own context to carry out one self-contained objective, then report back. Use it to parallelise independent work (e.g. scan three different subnets at once) or to keep a long subtask out of your own context. The worker has the same tools you do. It runs in the background: use agent_collect to fetch its result. Spawning is not free — prefer doing it yourself when the subtask is small.",
		Params: []registry.Param{
			{Name: "objective", Type: registry.ParamString, Required: true,
				Description: "Self-contained task for the worker. Must say what to do, which targets, and what to report back — the worker does NOT see this conversation"},
			{Name: "role", Type: registry.ParamEnum,
				Enum:        []string{"scout", "analyst", "verifier"},
				Default:     "scout",
				Description: "scout = gather data; analyst = reason over results; verifier = re-check a previous finding. Advisory only: it shapes the system prompt, nothing more"},
		},
	}
}

// AgentSend menulis pesan ke mailbox agen lain. Async: tidak menunggu balasan.
func AgentSend() *registry.Tool {
	return &registry.Tool{
		Name:        "agent_send",
		Version:     "1.0.0",
		Category:    "agent",
		Kind:        registry.KindUtility,
		Description: "Send a message to another agent's mailbox. Asynchronous — it does not wait for a reply. Use it to hand a finding to a worker, or to pass a constraint down. Only messages that arrive BEFORE a worker finishes are read by it.",
		Params: []registry.Param{
			{Name: "agent_id", Type: registry.ParamString, Required: true,
				Description: "Target agent id (ag_…), from agent_spawn or agent_collect"},
			{Name: "text", Type: registry.ParamString, Required: true,
				Description: "Message body"},
		},
	}
}

// AgentCollect mengambil hasil akhir worker beserta statusnya.
func AgentCollect() *registry.Tool {
	return &registry.Tool{
		Name:        "agent_collect",
		Version:     "1.0.0",
		Category:    "agent",
		Kind:        registry.KindUtility,
		Description: "Fetch a worker's status and final result. If it is still running you get status=running and no result — poll again later rather than spawning a duplicate worker. Once done, the result text is yours to use and cite.",
		Params: []registry.Param{
			{Name: "agent_id", Type: registry.ParamString, Required: true,
				Description: "Agent id to collect"},
		},
	}
}

// AgentAsk bertanya ke agen lain dan MENUNGGU jawabannya (sinkron, dengan
// timeout) — beda dengan agent_send yang async.
func AgentAsk() *registry.Tool {
	return &registry.Tool{
		Name:        "agent_ask",
		Version:     "1.0.0",
		Category:    "agent",
		Kind:        registry.KindUtility,
		Description: "Ask another agent a question and BLOCK until it answers (or the timeout hits). Use it when the next step depends on the answer — otherwise prefer agent_send. The target reads the question at its next iteration and must reply with agent_send. Prefer agent_collect when you just want the worker's final result.",
		Params: []registry.Param{
			{Name: "agent_id", Type: registry.ParamString, Required: true,
				Description: "Agent id (ag_…) to ask; must be a non-terminal agent"},
			{Name: "question", Type: registry.ParamString, Required: true,
				Description: "One self-contained question — the target does not see this conversation"},
		},
	}
}

// Broadcast mengirim satu pesan ke semua agen aktif dalam conversation.
func Broadcast() *registry.Tool {
	return &registry.Tool{
		Name:        "broadcast",
		Version:     "1.0.0",
		Category:    "agent",
		Kind:        registry.KindUtility,
		Description: "Send one message to ALL active agents in this conversation at once (asynchronous, like agent_send). Use it for shared updates that change everyone's work — a changed deadline, a corrected target, a stop-work notice. Do not use it for messages meant for one agent.",
		Params: []registry.Param{
			{Name: "text", Type: registry.ParamString, Required: true,
				Description: "Message body, delivered to every non-terminal agent except yourself"},
		},
	}
}

// AgentOpTools mengembalikan seluruh operasi multi-agent yang boleh dipanggil
// model.
func AgentOpTools() []*registry.Tool {
	return []*registry.Tool{AgentSpawn(), AgentSend(), AgentAsk(), Broadcast(), AgentCollect()}
}
