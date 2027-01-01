package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/perf"
	"agent1337/internal/registry"
	"agent1337/internal/skills"
	"agent1337/internal/store"
)

// Runtime memenuhi gateway.AgentOp secara langsung: gateway menerima
// interface (bukan mengimpor package agent) supaya agent → gateway tidak
// jadi lingkaran. Pernyataan ini menangkap tanda tangan yang meleset.
var _ gateway.AgentOp = (*Runtime)(nil)

// Batas keras multi-agent (PLAN/11 §3.3).
const (
	// MaxConcurrentWorkers dinaikkan 1 → 10 di M-3 (parallel orchestrator).
	// Cap dihitung dari baris agen yang belum terminal, bukan dari
	// goroutine, jadi worker yang mati bersama proses tetap dihitung sampai
	// Recovery menutupnya — itu harga yang benar untuk "tidak pernah
	// melebihi 10 tanpa sadar".
	MaxConcurrentWorkers = 10
	MaxAgentDepth        = 3

	// Worker yang tidak menjawab dalam batas ini ditutup supaya collect
	// tidak menggantung selamanya.
	WorkerTimeout = 10 * time.Minute

	// Panjang maksimum objective dan isi pesan mailbox, supaya satu
	// objective/pesan tidak bisa jadi pemborosan konteks tanpa batas.
	workerObjectiveMax = 4000
	workerMessageMax   = 4000
	workerResultMax    = 8000
)

// askTimeout adalah berapa lama agent_ask menunggu jawaban sebelum menyerah
// (PLAN/11 §6: "ask_agent with a timeout; the mailbox never blocks totally").
// Var, bukan const, supaya test tidak menunggu 90 detik.
var (
	askTimeout      = 90 * time.Second
	askPollInterval = 200 * time.Millisecond
)

// ---------------------------------------------------------------------------
// Operasi multi-agent (implementasi gateway.AgentOp)
//
// Metodanya menempel pada *Runtime karena itu satu-satunya yang bisa
// menjalankan LLM loop DAN menulis ke DB.
//
// Identitas pemanggil dibaca dari context (caller.go).
// ---------------------------------------------------------------------------

// Op menjalankan satu operasi multi-agent.
func (r *Runtime) Op(ctx context.Context, op string, args map[string]any) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	switch op {
	case "agent_spawn":
		return r.opSpawn(ctx, args)
	case "agent_send":
		return r.opSend(ctx, args)
	case "agent_ask":
		return r.opAsk(ctx, args)
	case "broadcast":
		return r.opBroadcast(ctx, args)
	case "agent_collect":
		return r.opCollect(ctx, args)
	}
	return nil, nil, fmt.Errorf("operasi multi-agent tidak dikenal: %q", op)
}

// Tools memenuhi gateway.AgentOp.
func (r *Runtime) Tools() []*registry.Tool { return AgentOpTools() }

// ---------------------------------------------------------------------------
// Giliran: baris orchestrator
// ---------------------------------------------------------------------------

// beginTurn membuat baris agent orchestrator untuk satu giliran. Dibuat
// SEBELUM model dipanggil supaya agent_spawn punya parent_id.
func (r *Runtime) beginTurn(ctx context.Context, convID string) (string, error) {
	id := "ag_" + ulid.Make().String()
	runID := gateway.RunIDFromContext(ctx)
	a := store.Agent{
		ID:             id,
		ConversationID: convID,
		RunID:          runID,
		Role:           store.AgentRoleOrchestrator,
		Objective:      "orchestrator",
		Status:         store.AgentStatusRunning,
		CreatedAt:      time.Now().Unix(),
	}
	if err := r.db.InsertAgent(ctx, a); err != nil {
		return "", err
	}
	r.emitAgent(a)
	r.addRunEvent(ctx, runID, "agent.started", "Orchestrator started", "", id, map[string]any{"role": store.AgentRoleOrchestrator})
	return id, nil
}

// endTurn menutup baris orchestrator saat giliran selesai.
func (r *Runtime) endTurn(ctx context.Context, agentID string) {
	if agentID == "" {
		return
	}
	now := time.Now().Unix()
	if err := r.db.SetAgentStatus(context.WithoutCancel(ctx), agentID, store.AgentStatusDone, &now); err != nil {
		r.log.Warn("agent: end orchestrator turn", "err", err)
		return
	}
	if a, err := r.db.GetAgent(context.WithoutCancel(ctx), agentID); err == nil {
		r.emitAgent(a)
		runID := gateway.RunIDFromContext(ctx)
		if runID == "" {
			runID = a.RunID
		}
		r.addRunEvent(context.WithoutCancel(ctx), runID, "agent.finished", "Orchestrator finished", "", agentID, map[string]any{"status": store.AgentStatusDone})
	}
}

// checkCaps menegakkan batas aktif dan kedalaman sebelum membuat worker baru.
func (r *Runtime) checkCaps(ctx context.Context, convID, parentID string) error {
	active, err := r.db.CountActiveAgents(ctx, convID)
	if err != nil {
		return err
	}
	// Smart Agent menurunkan cap worker: 10 loop LLM + 10 job taskmgr
	// sekaligus adalah beban terberat yang bisa dibuat aplikasi ini
	// sendiri, dan justru itu yang membuat perangkat tersendat.
	limit := perf.WorkerLimit(ctx, r.db, MaxConcurrentWorkers)
	// CountActiveAgents menghitung orchestrator juga; slot worker =
	// active - 1. Menambah satu lagi = worker yang akan dibuat.
	if live := active - 1; live+1 > limit {
		return fmt.Errorf(
			"batas %d worker aktif tercapai (saat ini %d masih jalan). "+
				"Tunggu dengan agent_collect, atau kerjakan subtask itu sendiri",
			limit, live)
	}
	if parentID != "" {
		depth, err := r.db.AgentDepth(ctx, parentID)
		if err != nil {
			return err
		}
		if depth+1 > MaxAgentDepth {
			return fmt.Errorf("batas kedalaman %d tercapai — sub-orkestrasi tidak boleh lebih dalam", MaxAgentDepth)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// agent_spawn
// ---------------------------------------------------------------------------

func (r *Runtime) opSpawn(ctx context.Context, args map[string]any) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	convID, parentID := r.resolveCaller(ctx)

	objective := strings.TrimSpace(strArg(args, "objective"))
	if objective == "" {
		return nil, nil, errors.New("objective wajib diisi")
	}
	if len(objective) > workerObjectiveMax {
		objective = objective[:workerObjectiveMax] + "… [dipotong]"
	}
	role := strings.TrimSpace(strArg(args, "role"))
	if role == "" {
		role = "scout"
	}
	if !validWorkerRole(role) {
		role = "scout"
	}

	if convID == "" {
		return nil, nil, errors.New("tidak ada giliran aktif — agent_spawn hanya bisa dipanggil dari dalam percakapan")
	}

	// spawnMu memperlakukan checkCaps + insert sebagai satu langkah atomik.
	//
	// Dengan 10 worker paralel, dua worker yang spawn di mikrodetik yang
	// sama sama-sama membaca "active = 9", keduanya lolos, dan hasilnya 11
	// worker — cap dilanggar tanpa satu pun operasi yang salah. Cap yang
	// bisa dilanggar oleh race bukan cap. Spawn jarang dibanding latensi
	// LLM, jadi mutex di sini tidak pernah jadi bottleneck.
	r.spawnMu.Lock()
	spawnLocked := true
	defer func() {
		if spawnLocked {
			r.spawnMu.Unlock()
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	r.queueMu.Lock()
	err := r.turnAdmissionErrorLocked(convID)
	r.queueMu.Unlock()
	if err != nil {
		return nil, nil, err
	}

	if err := r.checkCaps(ctx, convID, parentID); err != nil {
		return nil, nil, err
	}

	// Worker punya conversation sendiri untuk histori LLM-nya, TAPI task
	// yang ia jalankan menunjuk conversation INDUK (lihat loopSpec
	// taskConvID) supaya hasilnya tetap masuk report milik user.
	workConv, err := r.db.CreateConversation(ctx, "worker: "+truncateFor(objective, 60), "")
	if err != nil {
		return nil, nil, fmt.Errorf("gagal membuat context worker: %w", err)
	}

	id := "ag_" + ulid.Make().String()
	runID := gateway.RunIDFromContext(ctx)
	a := store.Agent{
		ID:             id,
		ConversationID: convID,
		RunID:          runID,
		Role:           store.AgentRoleWorker,
		Objective:      objective,
		Status:         store.AgentStatusRunning,
		CreatedAt:      time.Now().Unix(),
	}
	if parentID != "" {
		p := parentID
		a.ParentID = &p
	}
	if err := r.db.InsertAgent(ctx, a); err != nil {
		return nil, nil, err
	}

	sysPrompt := workerSystemPrompt(role, objective)
	roots := r.contextOptions(convID).Roots
	if idx := skills.Index(skills.Discover(roots)); idx != "" {
		sysPrompt += "\n\n" + idx
	}
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: sysPrompt},
		{Role: llm.RoleUser, Content: "OBJECTIVE:\n" + objective + "\n\nMulai sekarang."},
	}
	// Instruksi proyek berlaku untuk worker juga: aturan scope dan
	// konvensi tim tidak berhenti di orchestrator. Tanpa ini worker bisa
	// memindai di luar batas yang ditetapkan untuk engagement.
	if block := instructionBlock(roots); block != "" {
		msgs = append(msgs, llm.Message{Role: llm.RoleUser, Content: block})
	}

	// Siklus hidup worker vs giliran (keputusan M-3):
	//
	// - Dipanggil ORCHESTRATOR: ctx adalah ctx giliran, yang sekarang bisa
	//   di-cancel oleh StopTurn, TAPI juga berakhir normal saat giliran
	//   selesai. Worker TIDAK boleh ikut mati begitu giliran selesai —
	//   kalau model lupa collect lalu menjawab final, user masih bisa
	//   menanyakan hasilnya di pesan berikutnya (mailbox persisten). Maka
	//   rantai cancel giliran DIPUTUS: WithoutCancel.
	//
	// - Dipanggil WORKER (sub-orkestrasi): ctx adalah ctx loop worker itu,
	//   dan anak HARUS ikut mati saat parent di-cancel (cancel-tree, §3.3).
	//   Tanpa WithoutCancel di jalur ini, membatalk satu worker
	//   meninggalkan seluruh sub-pohonnya hidup — kebalikan fitur yang
	//   diminta.
	//
	// Pembedanya peran baris parent (bukan ada-tidaknya caller identity —
	// orchestrator juga membawa identitas sejak M-3).
	runCtx := ctx
	if parentID != "" {
		if parent, err := r.db.GetAgent(ctx, parentID); err != nil || parent.Role != store.AgentRoleWorker {
			runCtx = context.WithoutCancel(ctx)
		}
	} else {
		runCtx = context.WithoutCancel(ctx)
	}
	workerCtx, cancel := context.WithTimeout(runCtx, WorkerTimeout)
	r.registerCancel(id, convID, runID, cancel)
	r.spawnMu.Unlock()
	spawnLocked = false

	go r.runWorker(workerCtx, cancel, id, workConv.ID, convID, parentID, msgs)
	r.emitAgent(a)
	r.addRunEvent(ctx, runID, "agent.spawned", "Worker started: "+role, "", id, map[string]any{"role": role})

	return &registry.SummarySpec{
		Tool:     "agent_spawn",
		Status:   "running",
		Counters: map[string]int64{"active": 1},
		Samples:  []string{"agent_id=" + id + " (worker berjalan di background, role=" + role + ")"},
		Notes: []string{
			"Worker tidak melihat percakapan ini — objective di atas adalah seluruh konteksnya.",
			"Ambil hasilnya dengan agent_collect(agent_id=\"" + id + "\"). " +
				"Jangan spawn worker lain untuk objective yang sama.",
		},
	}, nil, nil
}

func validWorkerRole(r string) bool {
	switch r {
	case "scout", "analyst", "verifier":
		return true
	}
	return false
}

func truncateFor(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// workerSystemPrompt memberi worker peran + aturan pelaporan. Sengaja
// pendek: context worker adalah budget yang harus dihormati.
func workerSystemPrompt(role, objective string) string {
	duty := map[string]string{
		"analyst":  "You reason over results. Find patterns across findings and explain what they mean.",
		"verifier": "You re-check claims. Try to disprove them before reporting them as confirmed.",
		"scout":    "You gather data. Run the tools needed to collect facts about the target.",
	}[role]
	return "You are a worker agent in Agent1337, a local security assessment tool.\n\n" +
		"ROLE: " + role + " — " + duty + "\n\n" +
		"OBJECTIVE:\n" + objective + "\n\n" +
		"RULES:\n" +
		"- You have your own context and do not see the main conversation. Everything you need is in the objective.\n" +
		"- Run real tools to get real data. Never state a finding you have not observed from a tool result.\n" +
		"- Stay inside the objective and only scan the targets named in it.\n" +
		"- If you receive a QUESTION from another agent, answer it promptly with agent_send — the asker is blocked waiting.\n" +
		"- If you spawned sub-workers, collect their results with agent_collect BEFORE you finish: finishing cancels any children still running.\n" +
		"- Your final message is the report back to the orchestrator: what you did, what you found, any blockers.\n" +
		"- A high-risk command needs user approval you cannot request — note it as blocked and move on.\n" +
		"- Do not call ask_user: you have no user turn. Put the question in your final report and the orchestrator will ask it."
}

// ---------------------------------------------------------------------------
// Menjalankan worker
// ---------------------------------------------------------------------------

func (r *Runtime) runWorker(ctx context.Context, cancel context.CancelFunc, agentID, workConvID, taskConvID, parentID string, msgs []llm.Message) {
	// cancel() di defer adalah separuh dari invarian cancel-tree M-3:
	// loop worker BERAKHIR — selesai normal, cancel user, timeout, atau
	// panic — maka seluruh sub-pohonnya ikut berakhir, karena ctx anak
	// diturunkan dari ctx worker ini (lihat opSpawn). Anak yang masih jalan
	// saat parent selesai memang sengaja dibunuh: laporan parent tidak bisa
	// memuat hasil anak yang belum terkumpul, jadi membiarkannya jalan hanya
	// membakar token tanpa ada yang mengoleksi — persis kasus "runaway
	// multi-agent" yang dijaga §3.3/§6. workerSystemPrompt memperingatkan
	// model soal ini.
	defer cancel()
	defer r.unregisterCancel(agentID)
	defer func() {
		// Satu worker yang panic tidak boleh menutup proses — seluruh
		// worker lain ikut hilang secara diam-diam. Status tetap ditulis
		// supaya tidak menggantung.
		if rec := recover(); rec != nil {
			r.log.Error("agent: worker panic", "agent", agentID, "recovered", rec)
			r.finishWorker(context.WithoutCancel(ctx), agentID, parentID,
				store.AgentStatusFailed, "", fmt.Sprintf("panic: %v", rec))
		}
	}()

	mailbox := &mailboxCursor{}
	out := r.runAgentLoop(ctx, loopSpec{
		msgs:       msgs,
		convID:     workConvID,
		taskConvID: taskConvID,
		agentID:    agentID,
		emit:       false, // worker bukan giliran user
		// Worker juga menjalankan tool call paralel: batas Smart Agent
		// berlaku sama di sini, kalau tidak worker bisa menumpuk beban
		// yang justru ingin dihindari mode itu.
		parallelToolCalls: perf.ParallelToolLimit(ctx, r.db, MaxParallelToolCalls),
		drain:             func(int) []llm.Message { return mailbox.drain(ctx, r, agentID) },
		toolHook: func(name string, args map[string]any) {
			r.log.Debug("agent: worker tool call", "agent", agentID, "tool", name)
		},
	})

	// Simpan pesan assistant worker ke conversation-nya sendiri.
	msgID := "m_" + ulid.Make().String()
	msg := store.Message{
		ID: msgID, ConversationID: workConvID, RunID: gateway.RunIDFromContext(ctx),
		Role: "assistant", Content: out.content,
		ToolCalls: out.toolCalls, ToolResults: out.toolResults,
	}
	if err := r.db.InsertMessage(context.WithoutCancel(ctx), msg); err != nil {
		r.log.Warn("agent: persist worker message", "agent", agentID, "err", err)
	}

	switch {
	case out.interrupted:
		r.finishWorker(context.WithoutCancel(ctx), agentID, parentID,
			store.AgentStatusCanceled, out.content,
			"dibatalkan: cancel tree, Stop, atau context habis")
	case out.err != nil:
		// Stream worker putus di tengah. out.content masih berisi temuan
		// parsial yang layak dikirim, TAPI status HARUS failed.
		//
		// Kalau ini jatuh ke cabang default, worker dilaporkan "done" dengan
		// teks error sebagai laporannya — parent lalu mengoleksi string itu
		// dan menyimpulkan pekerjaannya selesai, padahal separuh belum
		// dikerjakan. Kegagalan yang dilaporkan sebagai keberhasilan adalah
		// kegagalan yang paling mahal di sistem multi-agent.
		r.finishWorker(context.WithoutCancel(ctx), agentID, parentID,
			store.AgentStatusFailed, out.content,
			"worker gagal di tengah jalan: "+friendlyTurnError(out.err))
	case strings.TrimSpace(out.content) == "":
		r.finishWorker(context.WithoutCancel(ctx), agentID, parentID,
			store.AgentStatusFailed, "", "worker selesai tanpa jawaban")
	default:
		r.finishWorker(context.WithoutCancel(ctx), agentID, parentID,
			store.AgentStatusDone, out.content, "")
	}
}

// finishWorker menutup baris agent lalu mengirim hasilnya ke mailbox induk
// sebagai pesan kind=result — itulah yang dibaca agent_collect.
func (r *Runtime) finishWorker(ctx context.Context, agentID, parentID, status, result, failReason string) {
	now := time.Now().Unix()

	body := result
	switch {
	case failReason != "" && body == "":
		body = "worker gagal: " + failReason
	case failReason != "":
		body = result + "\n\n[catatan: " + failReason + "]"
	case body == "":
		body = "worker selesai tanpa laporan."
	}
	if len(body) > workerResultMax {
		body = body[:workerResultMax] + "… [dipotong]"
	}

	// Urutan itu penting: hasil DIKIRIM lebih dulu, baru status jadi terminal.
	//
	// Kalau dibalik ada jendela di mana worker sudah "done" tapi mailbox-nya
	// masih kosong, dan agent_collect pada jendela itu akan melapor "worker
	// selesai tanpa menulis hasil" — laporan palsu yang membuat orchestrator
	// menyimpulkan pekerjaannya gagal padahal tidak. Dengan urutan ini, siapa
	// pun yang melihat status terminal pasti sudah melihat hasilnya.
	if parentID != "" {
		msg := store.AgentMessage{
			ID:        "am_" + ulid.Make().String(),
			FromAgent: agentID,
			ToAgent:   parentID,
			Kind:      store.AgentMsgResult,
			Content:   body,
			CreatedAt: now,
		}
		if err := r.db.InsertAgentMessage(ctx, msg); err != nil {
			r.log.Warn("agent: deliver worker result", "agent", agentID, "err", err)
			r.gw.RecordAgentEvent(audit.EventAgentResult, "agent",
				audit.Detail{"agent": agentID, "deliver": "gagal", "err": err.Error()},
				audit.OutcomeError)
			// Gagal mengantarkan hasil berarti laporan ini hilang. Kalau worker
			// tetap ditandai done, parent tidak akan pernah tahu ada masalah,
			// jadi statusnya ikut jujur: gagal.
			status = store.AgentStatusFailed
			failReason = "gagal menyimpan laporan ke mailbox induk"
			body = failReason
		} else {
			// Laporan worker adalah output dari seluruh operasi multi-agent,
			// jadi harus masuk audit dengan sendirinya — bukan cuma
			// agent_spawn di awal.
			r.gw.RecordAgentEvent(audit.EventAgentResult, "agent",
				audit.Detail{
					"agent":  agentID,
					"parent": parentID,
					"status": status,
					"report": gateway.TextDetail("preview", body),
				}, audit.OutcomeOk)
		}
	}

	if err := r.db.SetAgentStatus(ctx, agentID, status, &now); err != nil {
		r.log.Warn("agent: finish worker", "agent", agentID, "err", err)
		return
	}
	if a, err := r.db.GetAgent(ctx, agentID); err == nil {
		r.emitAgent(a)
		runID := gateway.RunIDFromContext(ctx)
		if runID == "" {
			runID = a.RunID
		}
		r.addRunEvent(ctx, runID, "agent.finished", "Worker "+status, "", agentID, map[string]any{"status": status})
	}
}

// ---------------------------------------------------------------------------
// agent_send + mailbox
// ---------------------------------------------------------------------------

func (r *Runtime) opSend(ctx context.Context, args map[string]any) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	convID, fromID := r.resolveCaller(ctx)
	toID := strings.TrimSpace(strArg(args, "agent_id"))
	text := strings.TrimSpace(strArg(args, "text"))
	if toID == "" || text == "" {
		return nil, nil, errors.New("agent_id dan text wajib diisi")
	}
	if len(text) > workerMessageMax {
		text = text[:workerMessageMax] + "… [dipotong]"
	}
	target, err := r.db.GetAgent(ctx, toID)
	if err != nil {
		return nil, nil, err
	}
	if target.ConversationID != convID {
		return nil, nil, errors.New("the agent belongs to another conversation")
	}
	if target.Terminal() {
		return nil, nil, fmt.Errorf("agent %s sudah selesai (%s) dan tidak bisa menerima pesan lagi", toID, target.Status)
	}
	if fromID == "" {
		return nil, nil, errors.New("tidak ada giliran aktif — agent_send hanya bisa dipanggil dari dalam percakapan")
	}
	msg := store.AgentMessage{
		ID:        "am_" + ulid.Make().String(),
		FromAgent: fromID,
		ToAgent:   toID,
		Kind:      store.AgentMsgMessage,
		Content:   text,
		CreatedAt: time.Now().Unix(),
	}
	if err := r.db.InsertAgentMessage(ctx, msg); err != nil {
		return nil, nil, err
	}
	return &registry.SummarySpec{
		Tool:     "agent_send",
		Status:   "ok",
		Counters: map[string]int64{"sent": 1},
		Samples:  []string{"terkirim ke " + toID},
		Notes:    []string{"Worker membacanya pada iterasi berikutnya; mailbox ini tidak menyinkronkan — tidak ada balasan otomatis."},
	}, nil, nil
}

// mailboxCursor menyontek pesan yang sudah dibacakan worker.
//
// Tanpa kursor, drain akan memasukkan pesan yang sama ke konteks SETIAP
// iterasi: konteks membengkak, model increasingly confusing, dan tidak ada
// yang menangkapnya karena isinya "benar". Kursor di-close per worker.
type mailboxCursor struct {
	mu      sync.Mutex
	lastKey string
}

// drain mengembalikan hanya pesan baru saja.
func (m *mailboxCursor) drain(ctx context.Context, r *Runtime, agentID string) []llm.Message {
	m.mu.Lock()
	defer m.mu.Unlock()

	msgs, err := r.db.ListAgentMessages(ctx, agentID, 200)
	if err != nil {
		r.log.Warn("agent: drain mailbox", "agent", agentID, "err", err)
		return nil
	}
	var out []llm.Message
	for _, msg := range msgs {
		key := msgKey(msg)
		if key <= m.lastKey {
			continue
		}
		m.lastKey = key
		// Pesan kind=result DARI AGENT INI SENDIRI tidak pernah ada di
		// mailbox-nya (hasil dikirim ke induk), tapi kalau barisnya ada
		// (data lama/manual), skip — agen yang membaca laporannya sendiri
		// adalah loop yang tidak ada gunanya. Result dari ANAK (sub-
		// orkestrasi) justru harus dibacakan: itu laporan yang harus masuk
		// report parent.
		if msg.Kind == store.AgentMsgResult && msg.FromAgent == agentID {
			continue
		}
		who := "orchestrator"
		if a, err := r.db.GetAgent(ctx, msg.FromAgent); err == nil && a.Role != "" {
			who = a.Role
		}
		out = append(out, llm.Message{
			Role:    llm.RoleUser,
			Content: renderMailboxMessage(who, msg),
		})
	}
	return out
}

// renderMailboxMessage memformat satu pesan mailbox untuk konteks model.
//
// Hasil (kind=result) dan pertanyaan (kind=question) butuh format berbeda
// dari pesan biasa: hasil adalah laporan anak yang selesai (penerima tidak
// perlu lagi agent_collect untuk itu), pertanyaan HARUS dijawab lewat
// agent_send karena pengirimnya sedang terblokir menunggu (agent_ask).
func renderMailboxMessage(who string, msg store.AgentMessage) string {
	switch msg.Kind {
	case store.AgentMsgResult:
		return fmt.Sprintf("RESULT FROM %s (%s):\n%s\n\n(worker ini sudah terminal; hasil di atas boleh dipakai langsung)",
			who, msg.FromAgent, msg.Content)
	case store.AgentMsgQuestion:
		return fmt.Sprintf("QUESTION FROM %s (%s):\n%s\n\nReply NOW with agent_send(agent_id=%q, text=...) — the asker is blocked waiting for your answer.",
			who, msg.FromAgent, msg.Content, msg.FromAgent)
	default:
		return fmt.Sprintf("MESSAGE FROM %s (%s):\n%s", who, msg.FromAgent, msg.Content)
	}
}

// msgKey menghasilkan kunci kronologis yang bisa dibandingkan dengan ">=".
func msgKey(m store.AgentMessage) string {
	return fmt.Sprintf("%020d|%s", m.CreatedAt, m.ID)
}

// ---------------------------------------------------------------------------
// agent_ask (sinkron) + broadcast
// ---------------------------------------------------------------------------

// opAsk mengirim pertanyaan lalu MENUNGGU jawaban (beda dengan agent_send).
//
// Jawaban dikirim target lewat agent_send biasa; ask hanya mencocokkan
// "pesan baru dari target ke aku setelah pertanyaan ini". Tidak ada tabel
// state tambahan: mailbox yang sama, dibaca dua cara.
func (r *Runtime) opAsk(ctx context.Context, args map[string]any) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	convID, fromID := r.resolveCaller(ctx)
	if fromID == "" {
		return nil, nil, errors.New("tidak ada giliran aktif — agent_ask hanya bisa dipanggil dari dalam percakapan")
	}
	toID := strings.TrimSpace(strArg(args, "agent_id"))
	question := strings.TrimSpace(strArg(args, "question"))
	if toID == "" || question == "" {
		return nil, nil, errors.New("agent_id dan question wajib diisi")
	}
	if len(question) > workerMessageMax {
		question = question[:workerMessageMax] + "… [dipotong]"
	}
	if toID == fromID {
		return nil, nil, errors.New("tidak bisa bertanya ke diri sendiri")
	}
	target, err := r.db.GetAgent(ctx, toID)
	if err != nil {
		return nil, nil, err
	}
	if target.ConversationID != convID {
		return nil, nil, errors.New("the agent belongs to another conversation")
	}
	if target.Terminal() {
		return nil, nil, fmt.Errorf("agent %s sudah selesai (%s) — ambil hasilnya dengan agent_collect", toID, target.Status)
	}

	qMsg := store.AgentMessage{
		ID:        "am_" + ulid.Make().String(),
		FromAgent: fromID,
		ToAgent:   toID,
		Kind:      store.AgentMsgQuestion,
		Content:   question,
		CreatedAt: time.Now().Unix(),
	}
	if err := r.db.InsertAgentMessage(ctx, qMsg); err != nil {
		return nil, nil, err
	}
	questionKey := msgKey(qMsg)

	// Poll: jawaban datang sebagai pesan dari target ke aku. Juga berhenti
	// awal kalau target terminal tanpa menjawab — menunggu penuh 90 detik
	// untuk agen yang sudah mati adalah bug polos yang mahal.
	deadline := time.Now().Add(askTimeout)
	for {
		msgs, err := r.db.ListAgentMessages(ctx, fromID, 200)
		if err != nil {
			return nil, nil, err
		}
		for _, msg := range msgs {
			if msg.FromAgent == toID && msg.Kind != store.AgentMsgResult && msgKey(msg) > questionKey {
				return &registry.SummarySpec{
					Tool:     "agent_ask",
					Status:   "ok",
					Counters: map[string]int64{"answered": 1},
					Samples:  []string{"dari " + toID},
					Notes:    []string{"ANSWER:\n" + msg.Content},
				}, nil, nil
			}
		}
		cur, err := r.db.GetAgent(ctx, toID)
		if err != nil {
			return nil, nil, err
		}
		if cur.Terminal() {
			return nil, nil, fmt.Errorf(
				"agent %s selesai (%s) tanpa menjawab pertanyaan — ambil hasil akhirnya dengan agent_collect",
				toID, cur.Status)
		}
		if time.Now().After(deadline) {
			return nil, nil, fmt.Errorf("agent %s tidak menjawab dalam %s — pertanyaan tetap ada di mailbox-nya, kirim agent_send atau lanjut tanpa jawaban",
				toID, askTimeout)
		}
		select {
		case <-ctx.Done():
			return nil, nil, errors.New("agent_ask dibatalkan: giliran/cancel-tree dihentikan")
		case <-time.After(askPollInterval):
		}
	}
}

// opBroadcast mengirim satu pesan ke SEMUA agen aktif conversation ini
// (kecuali si pengirim). Worker yang sudah terminal tidak punya mailbox
// yang akan dibaca lagi, jadi mengirim ke mereka hanya menambah baris yang
// tidak pernah dibaca.
func (r *Runtime) opBroadcast(ctx context.Context, args map[string]any) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	convID, fromID := r.resolveCaller(ctx)
	if convID == "" {
		return nil, nil, errors.New("tidak ada giliran aktif — broadcast hanya bisa dipanggil dari dalam percakapan")
	}
	if fromID == "" {
		return nil, nil, errors.New("tidak ada giliran aktif — broadcast hanya bisa dipanggil dari dalam percakapan")
	}
	text := strings.TrimSpace(strArg(args, "text"))
	if text == "" {
		return nil, nil, errors.New("text wajib diisi")
	}
	if len(text) > workerMessageMax {
		text = text[:workerMessageMax] + "… [dipotong]"
	}

	agents, err := r.db.ListAgentsByConversation(ctx, convID)
	if err != nil {
		return nil, nil, err
	}
	now := time.Now().Unix()
	var ids []string
	for _, a := range agents {
		if a.Terminal() || a.ID == fromID {
			continue
		}
		msg := store.AgentMessage{
			ID:        "am_" + ulid.Make().String(),
			FromAgent: fromID,
			ToAgent:   a.ID,
			Kind:      store.AgentMsgMessage,
			Content:   text,
			CreatedAt: now,
		}
		if err := r.db.InsertAgentMessage(ctx, msg); err != nil {
			return nil, nil, err
		}
		ids = append(ids, a.ID)
	}
	if len(ids) == 0 {
		return &registry.SummarySpec{
			Tool:     "broadcast",
			Status:   "ok",
			Counters: map[string]int64{"recipients": 0},
			Notes:    []string{"Tidak ada worker aktif selain kamu — broadcast tidak mengirim apa pun."},
		}, nil, nil
	}
	return &registry.SummarySpec{
		Tool:     "broadcast",
		Status:   "ok",
		Counters: map[string]int64{"recipients": int64(len(ids))},
		Samples:  ids,
		Notes:    []string{"Setiap worker membacanya pada iterasi berikutnya; tidak ada balasan otomatis."},
	}, nil, nil
}

// ---------------------------------------------------------------------------
// agent_collect
// ---------------------------------------------------------------------------

func (r *Runtime) opCollect(ctx context.Context, args map[string]any) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	id := strings.TrimSpace(strArg(args, "agent_id"))
	if id == "" {
		return nil, nil, errors.New("agent_id wajib diisi")
	}
	a, err := r.db.GetAgent(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	convID, _ := r.resolveCaller(ctx)
	if convID == "" || a.ConversationID != convID {
		return nil, nil, errors.New("the agent belongs to another conversation")
	}
	result, has, err := r.db.WorkerResult(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	kids, _ := r.db.ListChildAgents(ctx, id)
	sum := &registry.SummarySpec{
		Tool:     "agent_collect",
		Status:   a.Status,
		Counters: map[string]int64{"children": int64(len(kids))},
		Samples: []string{
			"agent_id=" + a.ID,
			"role=" + a.Role,
			"objective=" + a.Objective,
		},
	}
	switch {
	case has:
		sum.Counters["hasResult"] = 1
		sum.Notes = []string{"RESULT:\n" + result}
	case !a.Terminal():
		sum.Notes = []string{
			"Masih berjalan. Panggil agent_collect lagi nanti — jangan spawn worker lain untuk objective yang sama.",
		}
	default:
		sum.Notes = []string{"Worker selesai tanpa menulis hasil."}
	}
	return sum, nil, nil
}

// ---------------------------------------------------------------------------
// Cancel tree (M-3)
// ---------------------------------------------------------------------------

// registerCancel mencatat cancel func worker supaya bisa dibatalkan dari UI.
// Anak dari worker ini diturunkan dari ctx worker (bukan WithoutCancel,
// lihat opSpawn), jadi memanggil cancel di sini mematikan SELURUH
// sub-pohonnya — itulah "cancel tree".
type workerSlot struct {
	convID, runID string
	cancel        context.CancelFunc
	done          chan struct{}
}

func (r *Runtime) registerCancel(agentID, convID, runID string, cancel context.CancelFunc) {
	r.cancelsMu.Lock()
	defer r.cancelsMu.Unlock()
	if r.cancels == nil {
		r.cancels = make(map[string]workerSlot)
	}
	r.cancels[agentID] = workerSlot{convID: convID, runID: runID, cancel: cancel, done: make(chan struct{})}
}

func (r *Runtime) unregisterCancel(agentID string) {
	r.cancelsMu.Lock()
	defer r.cancelsMu.Unlock()
	if worker, ok := r.cancels[agentID]; ok {
		close(worker.done)
		delete(r.cancels, agentID)
	}
}

// stopWorkers snapshots ownership after any already admitted spawn has
// registered. It never waits for a worker while holding a runtime lock.
func (r *Runtime) stopWorkers(ctx context.Context, convID, runID string, wait bool) error {
	r.spawnMu.Lock()
	r.cancelsMu.Lock()
	var workers []workerSlot
	for _, worker := range r.cancels {
		if (convID == "" || worker.convID == convID) && (runID == "" || worker.runID == runID) {
			workers = append(workers, worker)
		}
	}
	r.cancelsMu.Unlock()
	r.spawnMu.Unlock()
	for _, worker := range workers {
		worker.cancel()
	}
	if wait {
		for _, worker := range workers {
			select {
			case <-worker.done:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	return nil
}

// CancelAgent membatalkan satu worker beserta seluruh sub-pohonnya.
// Dipanggil dari UI (tombol cancel di kartu agent). Agen yang sudah
// terminal ditolak — membatalk yang sudah selesai adalah noop yang
// menyembunyikan bug pemanggil.
func (r *Runtime) CancelAgent(ctx context.Context, agentID string) error {
	a, err := r.db.GetAgent(ctx, agentID)
	if err != nil {
		return err
	}
	if a.Terminal() {
		return fmt.Errorf("agent %s sudah selesai (%s)", agentID, a.Status)
	}
	r.cancelsMu.Lock()
	cancel := r.cancels[agentID].cancel
	r.cancelsMu.Unlock()
	if cancel == nil {
		// Baris aktif tanpa goroutine hidup: sisa restart sebelum Recovery
		// jalan, atau worker milik proses sebelumnya. Statusnya tetap harus
		// terminal supaya budget aktifnya lepas.
		now := time.Now().Unix()
		if err := r.db.SetAgentStatus(ctx, agentID, store.AgentStatusCanceled, &now); err != nil {
			return err
		}
		r.addRunEvent(ctx, a.RunID, "agent.finished", "Worker canceled", "", agentID, map[string]any{"status": store.AgentStatusCanceled})
		r.gw.RecordAgentEvent(audit.EventAgentCancel, "agent",
			audit.Detail{"agent": agentID, "how": "no-runtime"}, audit.OutcomeOk)
		return nil
	}
	r.gw.RecordAgentEvent(audit.EventAgentCancel, "agent",
		audit.Detail{"agent": agentID, "how": "tree"}, audit.OutcomeOk)
	cancel()
	return nil
}

// StopTurn membatalkan giliran aktif sebuah conversation beserta SELURUH
// worker yang masih hidup di conversation itu — tombol Stop di UI.
//
// Context propagation saja tidak cukup untuk worker level-orkestrator:
// rantai cancel ke worker sengaja diputus (worker hidup melewati akhir
// giliran, lihat opSpawn), jadi Stop harus membatalk mereka eksplisit.
func (r *Runtime) StopTurn(ctx context.Context, convID string) error {
	return r.StopRun(ctx, convID, "")
}

// StopRun ignores a stale stop request after its run has already ended.
func (r *Runtime) StopRun(ctx context.Context, convID, runID string) error {
	if convID == "" {
		return errors.New("the conversation is unavailable")
	}
	// Capture the slot before requesting cancellation. The current turn
	// can finish and release its slot as soon as its context is canceled.
	var slot *turnSlot
	if runID == "" {
		r.queueMu.Lock()
		slot = r.scheduled[convID]
	}
	r.turnStateMu.Lock()
	turn := r.turnCancels[convID]
	r.turnStateMu.Unlock()
	if runID == "" {
		r.queueMu.Unlock()
	}
	if runID != "" && turn.runID != runID {
		return nil
	}
	if slot != nil {
		slot.cancel()
	}
	if turn.cancel != nil {
		turn.cancel()
	}
	if runID == "" {
		runID = turn.runID
	}
	if err := r.stopWorkers(ctx, convID, runID, false); err != nil {
		return err
	}
	r.gw.RecordAgentEvent(audit.EventAgentCancel, "agent",
		audit.Detail{"conversation": convID, "how": "stop-turn"}, audit.OutcomeOk)
	return nil
}

// strArg membaca param string dari map yang sudah tervalidasi.
func strArg(args map[string]any, key string) string {
	v, _ := args[key].(string)
	return v
}

// Recovery menandai worker yang masih aktif dari proses sebelumnya sebagai
// canceled. Tanpa ini cap "worker aktif" terkunci selamanya setelah aplikasi
// ditutup di tengah giliran.
func (r *Runtime) Recovery(ctx context.Context) error {
	if err := r.db.InterruptChatSubmissions(ctx); err != nil {
		return err
	}
	stale, err := r.db.ListUnfinishedAgents(ctx)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, a := range stale {
		// SEMUA agen yang belum terminal dibatalkan, orchestrator included.
		//
		// Orchestrator normal ditutup oleh endTurn, tapi kalau proses mati
		// di tengah turn, tidak ada yang menutupnya: barisnya menggantung
		// sebagai "running" selamanya. Karena CountActiveAgents menghitung
		// semua agen aktif, satu orchestrator yatim akan membuat budget
		// worker conversation itu habis permanen — user tidak bisa spawn
		// lagi sampai chat dihapus.
		//
		// Idempoten: restart kedua tidak mengubah apa pun karena hanya
		// agen nonterminal yang diambil, dan terminal ≠ nonterminal.
		if err := r.db.SetAgentStatus(ctx, a.ID, store.AgentStatusCanceled, &now); err != nil {
			return err
		}
	}
	return nil
}
