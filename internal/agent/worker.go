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
	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// Runtime memenuhi gateway.AgentOp secara langsung: gateway menerima
// interface (bukan mengimpor package agent) supaya agent → gateway tidak
// jadi lingkaran. Pernyataan ini menangkap tanda tangan yang meleset.
var _ gateway.AgentOp = (*Runtime)(nil)

// Batas keras multi-agent (PLAN/11 §3.3).
//
// MaxConcurrentWorkers masih 1 pada M-2 — itu definisi "basic spawn" di
// §5. M-3 menaikkan ke 10; kodenya tidak berubah, hanya konstanta ini.
const (
	MaxConcurrentWorkers = 1
	MaxAgentDepth        = 3

	// Batas per-worker supaya objective yang macet tidak memakai token
	// tanpa henti.
	WorkerMaxIterations = 12
	// Worker yang tidak menjawab dalam batas ini ditutup supaya collect
	// tidak menggantung selamanya.
	WorkerTimeout = 10 * time.Minute

	// Panjang maksimum objective dan isi pesan mailbox, supaya satu
	// objective/pesan tidak bisa jadi pemborosan konteks tanpa batas.
	workerObjectiveMax = 4000
	workerMessageMax   = 4000
	workerResultMax    = 8000
)

// ---------------------------------------------------------------------------
// Operasi multi-agent (implementasi gateway.AgentOp)
//
// Metodanya menempel pada *Runtime karena itu satu-satunya yang bisa
// menjalankan LLM loop DAN menulis ke DB.
//
// Konteks giliran (conversation + orchestrator id) dibaca dari
// r.curConvID / r.curOrchID, BUKAN lewat param tool. Parameter tool
// melewati ValidateParams dan akan ditolak kalau namanya tidak dikenal,
// jadi "__conv" tidak akan pernah sampai ke sini.
// ---------------------------------------------------------------------------

// Op menjalankan satu operasi multi-agent.
func (r *Runtime) Op(ctx context.Context, op string, args map[string]any) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	switch op {
	case "agent_spawn":
		return r.opSpawn(ctx, args)
	case "agent_send":
		return r.opSend(ctx, args)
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
	a := store.Agent{
		ID:             id,
		ConversationID: convID,
		Role:           store.AgentRoleOrchestrator,
		Objective:      "orchestrator",
		Status:         store.AgentStatusRunning,
		CreatedAt:      time.Now().Unix(),
	}
	if err := r.db.InsertAgent(ctx, a); err != nil {
		return "", err
	}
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
	}
}

// checkCaps menegakkan batas aktif dan kedalaman sebelum membuat worker baru.
func (r *Runtime) checkCaps(ctx context.Context, convID, parentID string) error {
	active, err := r.db.CountActiveAgents(ctx, convID)
	if err != nil {
		return err
	}
	// CountActiveAgents menghitung orchestrator juga; slot worker =
	// active - 1. Menambah satu lagi = worker yang akan dibuat.
	if live := active - 1; live+1 > MaxConcurrentWorkers {
		return fmt.Errorf(
			"batas %d worker aktif tercapai (saat ini %d masih jalan). "+
				"Tunggu dengan agent_collect, atau kerjakan subtask itu sendiri",
			MaxConcurrentWorkers, live)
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
	convID, parentID := r.turnCtx()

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
	if err := r.checkCaps(ctx, convID, parentID); err != nil {
		return nil, nil, err
	}

	// Worker punya conversation sendiri untuk histori LLM-nya, TAPI task
	// yang ia jalankan menunjuk conversation INDUK (lihat loopSpec
	// taskConvID) supaya hasilnya tetap masuk report milik user.
	workConv, err := r.db.CreateConversation(ctx, "worker: "+truncateFor(objective, 60))
	if err != nil {
		return nil, nil, fmt.Errorf("gagal membuat context worker: %w", err)
	}

	id := "ag_" + ulid.Make().String()
	a := store.Agent{
		ID:             id,
		ConversationID: convID,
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

	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: workerSystemPrompt(role, objective)},
		{Role: llm.RoleUser, Content: "OBJECTIVE:\n" + objective + "\n\nMulai sekarang."},
	}

	// Context diturunkan dari ctx giliran: cancel orchestrator berarti
	// cancel seluruh pohon (§3.3).
	workerCtx, cancel := context.WithTimeout(ctx, WorkerTimeout)
	go r.runWorker(workerCtx, cancel, id, workConv.ID, convID, parentID, msgs)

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
		"- Your final message is the report back to the orchestrator: what you did, what you found, any blockers.\n" +
		"- A high-risk command needs user approval you cannot request — note it as blocked and move on."
}

// ---------------------------------------------------------------------------
// Menjalankan worker
// ---------------------------------------------------------------------------

func (r *Runtime) runWorker(ctx context.Context, cancel context.CancelFunc, agentID, workConvID, taskConvID, parentID string, msgs []llm.Message) {
	defer cancel()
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
		maxIter:    WorkerMaxIterations,
		emit:       false, // worker bukan giliran user
		drain:      func(int) []llm.Message { return mailbox.drain(ctx, r, agentID) },
		toolHook: func(name string, args map[string]any) {
			r.log.Debug("agent: worker tool call", "agent", agentID, "tool", name)
		},
	})

	// Simpan pesan assistant worker ke conversation-nya sendiri.
	msgID := "m_" + ulid.Make().String()
	msg := store.Message{
		ID: msgID, ConversationID: workConvID, Role: "assistant", Content: out.content,
		ToolCalls: out.toolCalls, ToolResults: out.toolResults,
	}
	if err := r.db.InsertMessage(context.WithoutCancel(ctx), msg); err != nil {
		r.log.Warn("agent: persist worker message", "agent", agentID, "err", err)
	}

	switch {
	case out.interrupted:
		r.finishWorker(context.WithoutCancel(ctx), agentID, parentID,
			store.AgentStatusCanceled, out.content,
			"dibatalkan: orchestrator berhenti atau context habis")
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
			"worker gagal di tengah jalan: "+out.err.Error())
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
	}
}

// ---------------------------------------------------------------------------
// agent_send + mailbox
// ---------------------------------------------------------------------------

func (r *Runtime) opSend(ctx context.Context, args map[string]any) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	_, parentID := r.turnCtx()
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
	if target.Terminal() {
		return nil, nil, fmt.Errorf("agent %s sudah selesai (%s) dan tidak bisa menerima pesan lagi", toID, target.Status)
	}
	from := parentID
	if from == "" {
		from = "orchestrator"
	}
	msg := store.AgentMessage{
		ID:        "am_" + ulid.Make().String(),
		FromAgent: from,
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
		// Hasil milik worker itu sendiri: jangan dibacakan balik.
		if msg.Kind == store.AgentMsgResult {
			continue
		}
		key := msgKey(msg)
		if key <= m.lastKey {
			continue
		}
		m.lastKey = key
		who := "orchestrator"
		if a, err := r.db.GetAgent(ctx, msg.FromAgent); err == nil && a.Role != "" {
			who = a.Role
		}
		out = append(out, llm.Message{
			Role:    llm.RoleUser,
			Content: fmt.Sprintf("MESSAGE FROM %s (%s):\n%s", who, msg.FromAgent, msg.Content),
		})
	}
	return out
}

// msgKey menghasilkan kunci kronologis yang bisa dibandingkan dengan ">=".
func msgKey(m store.AgentMessage) string {
	return fmt.Sprintf("%020d|%s", m.CreatedAt, m.ID)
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

// strArg membaca param string dari map yang sudah tervalidasi.
func strArg(args map[string]any, key string) string {
	v, _ := args[key].(string)
	return v
}

// turnCtx mengembalikan conversation + orchestrator id untuk giliran yang
// sedang berjalan.
func (r *Runtime) turnCtx() (convID, orchID string) {
	r.turnStateMu.Lock()
	defer r.turnStateMu.Unlock()
	return r.curConvID, r.curOrchID
}

func (r *Runtime) setTurnCtx(convID, orchID string) {
	r.turnStateMu.Lock()
	defer r.turnStateMu.Unlock()
	r.curConvID, r.curOrchID = convID, orchID
}

// Recovery menandai worker yang masih aktif dari proses sebelumnya sebagai
// canceled. Tanpa ini cap "worker aktif" terkunci selamanya setelah aplikasi
// ditutup di tengah giliran.
func (r *Runtime) Recovery(ctx context.Context) error {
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
