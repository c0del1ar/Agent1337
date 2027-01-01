package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/perf"
	"agent1337/internal/providerapi"
	"agent1337/internal/registry"
	"agent1337/internal/runstate"
	"agent1337/internal/store"
)

// Emitter mengirim event chat ke UI (bridge mengimplementasikan via
// Wails EventsEmit).
type Emitter interface {
	Emit(event string, payload any)
}

// ClientFunc menyediakan client LLM dari settings terkini (base URL,
// key, model bisa berubah tanpa restart).
type ClientFunc func(ctx context.Context) (*llm.Client, error)

// Runtime menjalankan giliran percakapan (agent loop, PLAN/02 §2).
type Runtime struct {
	gw     *gateway.Gateway
	db     *store.DB
	log    *slog.Logger
	client ClientFunc
	emit   Emitter
	runs   *runstate.Service
	turnMu sync.Mutex // satu giliran aktif global di MVP

	// summarize menjalankan SATU panggilan LLM murah untuk kompaksi
	// konteks (compaction.go). Diisi dari client() yang sama — model dan
	// API key sama dengan giliran chat, hanya prompt-nya berbeda.
	summarize compactionSummarizer

	// Antrean giliran (queue.go): pesan user yang dikirim saat giliran
	// lain masih berjalan. Satu antrean global, karena turnMu juga
	// global — dua giliran dari dua percakapan tidak bisa jalan
	// bersamaan juga.
	queueMu sync.Mutex
	queue   []queuedTurn

	// Giliran yang sedang berjalan. Operasi multi-agent butuh tahu
	// conversation mana dan siapa orchestrator-nya; itu konteks giliran,
	// bukan parameter tool (parameter tool divalidasi dan nama tak dikenal
	// akan ditolak). turnMu menjamin hanya ada satu giliran, jadi
	// turnStateMu hanya menjaga pembacaan dari goroutine worker.
	turnStateMu sync.Mutex
	curConvID   string
	curOrchID   string

	// turnCancels: cancel func giliran per conversation, dipakai StopTurn
	// (tombol Stop). Dijaga turnStateMu karena selalu disentuh bersama
	// konteks giliran.
	turnCancels      map[string]activeTurn
	responseMu       sync.Mutex
	unsavedResponses map[string]unsavedResponse
	// compactionRetryAfter menyimpan, per conversation, kapan penjumlah
	// konteks boleh dicoba lagi setelah satu kegagalan. Dijaga mutex sendiri
	// karena dibaca dari giliran user (memegang turnMu) DAN dari worker yang
	// berjalan di goroutine lain tanpa turnMu. Tidak pernah dipegang saat
	// provider I/O.
	compactionMu         sync.Mutex
	compactionRetryAfter map[string]time.Time
	compactionNow        func() time.Time
	// compactionRead adalah seam test untuk pembacaan ringkasan tersimpan
	// (nil = db.GetCompaction). Dipakai hanya oleh test untuk
	// mensimulasikan kegagalan baca pada tahap yang dipilih.
	compactionRead func(ctx context.Context, convID string) (store.CompactionRow, bool, error)

	// spawnMu membuat pasangan checkCaps+insert di opSpawn atomik (M-3:
	// 10 worker bisa spawn di detik yang sama; tanpa mutex, dua spawn
	// yang sama-sama membaca "active=9" menghasilkan 11 worker).
	spawnMu sync.Mutex

	// cancels: cancel func per worker yang hidup, dipakai CancelAgent /
	// StopTurn. Kunci ke agent id, bukan conversation, supaya membatalk
	// SATU worker (dan sub-pohonnya) tidak menyentuh worker lain.
	cancelsMu sync.Mutex
	cancels   map[string]context.CancelFunc

	// pendingAsks: pertanyaan ask_user yang menunggu jawaban user, dikunci
	// per id. Dipisah dari turnStateMu (askMu) supaya jawaban dari UI tidak
	// pernah menunggu pembacaan konteks giliran.
	askMu       sync.Mutex
	pendingAsks map[string]*pendingAsk
}

// New membuat runtime.
func New(gw *gateway.Gateway, db *store.DB, client ClientFunc, emit Emitter, logger *slog.Logger) *Runtime {
	if logger == nil {
		logger = slog.Default()
	}
	rt := &Runtime{gw: gw, db: db, client: client, emit: emit, log: logger}
	rt.runs = runstate.New(db, logger)
	rt.runs.SetEmitter(func(event string, payload any) {
		if rt.emit != nil {
			rt.emit.Emit(event, payload)
		}
	})
	// Kompaksi memakai client giliran yang SUDAH ditangkap — route, model,
	// dan kredensial yang sama persis dengan permintaan chat giliran itu.
	// Penjumlah tidak pernah menyelesaikan ulang route dari settings: bila
	// provider aktif berganti di tengah percakapan, isi percakapan yang
	// sudah dikirim ke provider lama tidak boleh diam-diam pindah ke
	// provider baru lewat panggilan ringkasan. Perubahan route berlaku
	// untuk giliran berikutnya (yang menyelesaikan client-nya sendiri).
	rt.summarize = rt.productionSummarizer()
	return rt
}

// productionSummarizer is the one summary implementation. It runs on the
// turn's captured client (route, model, and credential already pinned) and
// is shared by both summary paths so their evidence is classified alike:
//
//   - errNoSummaryClient  — nothing was sent
//   - errSummaryTooLarge  — refused locally before any network I/O
//   - errIncompleteCompaction — answered, but the digest is not usable
//   - any other error     — transmission is uncertain; content may have
//     been sent
func (r *Runtime) productionSummarizer() compactionSummarizer {
	return func(ctx context.Context, c *llm.Client, transcript string) (string, error) {
		if c == nil {
			return "", errNoSummaryClient
		}
		messages := compactionRequestMessages(transcript)
		tokens := estimateContextTokens(messages, nil)
		if tokens > c.InputBudget() {
			// Rejected locally before any network I/O: the provider never
			// receives this request, so it must not be reported as a failed
			// provider request. Typed so both summary paths classify it alike.
			return "", fmt.Errorf("%w: summary request of %d tokens exceeds the budget of %d",
				errSummaryTooLarge, tokens, c.InputBudget())
		}
		res, err := c.StreamChat(ctx, llm.Request{Messages: messages}, func(llm.StreamEvent) error { return nil })
		if err != nil {
			return "", err
		}
		// An incomplete digest must not advance coverage or replace a saved one.
		if res == nil || len(res.ToolCalls) != 0 || (res.FinishReason != "" && res.FinishReason != "stop") {
			return "", errIncompleteCompaction
		}
		return res.Content, nil
	}
}

// SetEmitter memasang emitter event (dipanggil bridge saat Wails startup).
func (r *Runtime) SetEmitter(e Emitter) { r.emit = e }

// contextOptions menyusun konteks workspace untuk satu giliran. Root
// diambil dari gateway supaya instruksi proyek, index skill, dan
// skill_load membaca daftar folder yang sama persis.
func (r *Runtime) contextOptions(convID string) ContextOptions {
	return ContextOptions{Roots: r.gw.RootsFor(convID)}
}

var ErrTurnInProgress = errors.New("agent: giliran lain sedang berjalan")

var errChatImageUnavailable = errors.New("an attached image is no longer available")
var errChatImageChanged = errors.New("an attached image has changed since it was added")
var errChatImageUnsupported = errors.New("the selected model does not accept images")

// streamFragmentPayload adalah bentuk JSON bersama chat:delta dan
// chat:thought: keduanya fragmen teks untuk pesan giliran yang sama.
type streamFragmentPayload struct {
	ConvID string `json:"convId"`
	MsgID  string `json:"msgId"`
	Delta  string `json:"delta"`
}

// thoughtPayload membawa fragmen thinking model (reasoning_content) —
// ditampilkan terpisah dari konten jawaban, bukan dicampur ke chat:delta.
type thoughtPayload = streamFragmentPayload

// SettingShowThinking mengatur apakah reasoning model dialirkan ke UI
// sebagai chat:thought. Default ON (perilaku lama). Mematikannya
// menghentikan seluruh lintasan bridge + render blok "Thought process" —
// jalur yang membuat UI membeku saat model mengalirkan reasoning panjang.
// Reasoning tetap dipersist di kolom messages.reasoning, jadi menyalakan
// kembali tidak menghilangkan riwayat.
const SettingShowThinking = "ui.show_thinking"

// showThinkingEnabled membaca setting ui.show_thinking. Gagal baca
// diperlakukan fail-open (ON), sama seperti kebijakan settings lain:
// settings rusak tidak boleh diam-diam menyembunyikan thinking.
func showThinkingEnabled(ctx context.Context, db *store.DB) bool {
	raw, ok, err := db.GetSetting(ctx, SettingShowThinking)
	if err != nil || !ok {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(unquote(raw))) {
	case "false", "0", "off", "no":
		return false
	}
	return true
}

// perfStreamInterval adalah jeda flush fragmen stream ke UI. Smart Agent
// memperpanjangnya; mode normal memakai default coalescer.
func perfStreamInterval(ctx context.Context, db *store.DB) time.Duration {
	ms := perf.StreamFlushInterval(ctx, db, int(streamFlushInterval/time.Millisecond))
	return time.Duration(ms) * time.Millisecond
}

type toolPayload struct {
	ConvID string         `json:"convId"`
	MsgID  string         `json:"msgId"`
	Tool   string         `json:"tool"`
	Args   map[string]any `json:"args,omitempty"`
	TaskID string         `json:"taskId,omitempty"`
	Status string         `json:"status,omitempty"`
}

type donePayload struct {
	ConvID        string `json:"convId"`
	RunID         string `json:"runId,omitempty"`
	UserMessageID string `json:"userMessageId,omitempty"`
	MsgID         string `json:"msgId,omitempty"`
	// Reason: complete | error | partial | context_limit | output_limit | no_progress | waiting_approval | save_failed.
	// waiting_approval = giliran berakhir dengan task masih diparkir
	// menunggu keputusan user — UI menampilkan "menunggu persetujuan",
	// bukan kondisi selesai, dan giliran lanjutan akan datang otomatis
	// dari ResumeAfterGate setelah user memutuskan.
	Reason string `json:"reason"`
	// Kind mengklasifikasikan error untuk UI (auth|quota|rate_limit|
	// network|interrupted|provider|unknown). UI memakai ini untuk judul
	// kartu error supaya tidak perlu menebak dari teks pesan.
	Kind  string `json:"kind,omitempty"`
	Error string `json:"error,omitempty"`
}

// turnStartPayload → event chat:turn_start: giliran benar-benar mulai,
// apa pun pemicunya (composer, Continue, resume gate, antrean). UI
// memakai ini untuk menampilkan indikator "thinking" tanpa menunggu
// token pertama.
type turnStartPayload struct {
	ConvID        string `json:"convId"`
	RunID         string `json:"runId"`
	MsgID         string `json:"msgId"`
	UserMessageID string `json:"userMessageId,omitempty"`
}

func (r *Runtime) emitDone(payload donePayload) {
	if r.emit != nil {
		r.emit.Emit("chat:done", payload)
	}
}

// resetPayload → event chat:reset: attempt baru meregenerasi jawaban
// dari awal setelah stream putus — UI membuang teks in-flight agar
// tidak menggandakan.
type resetPayload struct {
	ConvID      string `json:"convId"`
	MsgID       string `json:"msgId,omitempty"`
	Replacement string `json:"replacement,omitempty"`
}

// retryPayload → event chat:retry: koneksi ke provider terputus dan
// loop menunggu backoff sebelum mencoba ulang. UI menampilkan status
// "reconnecting" alih-alih diam atau langsung error.
type retryPayload struct {
	ConvID  string `json:"convId"`
	MsgID   string `json:"msgId,omitempty"`
	Attempt int    `json:"attempt"`
	Max     int    `json:"max"`
	RetryAt int64  `json:"retryAt,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Error   string `json:"error,omitempty"`
}

// providerStatusPayload event provider:status (PLAN/01 §5) — detak
// kesehatan LLM: dikirim setiap panggilan StreamChat (sukses/gagal),
// bukan polling. UI menampilkan titik status di header chat.
type providerStatusPayload struct {
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latencyMs"`
	Error     string `json:"error,omitempty"`
}

// emitProviderStatus mengirim detak kesehatan provider. Event opsional:
// tanpa emitter (unit test) diam saja.
func (r *Runtime) emitProviderStatus(ok bool, latency time.Duration, errMsg string) {
	if r.emit == nil {
		return
	}
	r.emit.Emit("provider:status", providerStatusPayload{
		OK: ok, LatencyMs: latency.Milliseconds(), Error: errMsg,
	})
}

// agentPayload event agent:update — penuh baris agen, karena UI pohon
// butuh status + parent + objective sekaligus dan frekuensinya rendah
// (sekali per transisi status, bukan per token).
type agentPayload struct {
	ConvID string      `json:"convId"`
	Agent  store.Agent `json:"agent"`
}

// emitAgent memberi tahu UI bahwa satu baris agen berubah (dibuat /
// terminal). Aman dari goroutine worker: EventsEmit thread-safe.
func (r *Runtime) emitAgent(a store.Agent) {
	if r.emit == nil {
		return
	}
	r.emit.Emit("agent:update", agentPayload{ConvID: a.ConversationID, Agent: a})
}

type activeTurn struct {
	status ActiveChatTurn
	runID  string
	cancel context.CancelFunc
}

type ActiveChatTurn struct {
	RunID     string `json:"runId"`
	MessageID string `json:"messageId"`
	StartedAt int64  `json:"startedAt"`
}

func (r *Runtime) ActiveChatTurn(convID string) *ActiveChatTurn {
	r.turnStateMu.Lock()
	defer r.turnStateMu.Unlock()
	turn, ok := r.turnCancels[convID]
	if !ok {
		return nil
	}
	return &turn.status
}

func (r *Runtime) activateTurn(convID, runID, messageID string, cancel context.CancelFunc) {
	r.turnStateMu.Lock()
	defer r.turnStateMu.Unlock()
	if r.turnCancels == nil {
		r.turnCancels = make(map[string]activeTurn)
	}
	r.turnCancels[convID] = activeTurn{runID: runID, cancel: cancel, status: ActiveChatTurn{RunID: runID, MessageID: messageID, StartedAt: time.Now().UnixMilli()}}
}

func (r *Runtime) deactivateTurn(convID string) {
	r.turnStateMu.Lock()
	defer r.turnStateMu.Unlock()
	delete(r.turnCancels, convID)
}

// Send menjalankan satu giliran: simpan pesan user → loop LLM/tool →
// simpan jawaban → event chat:done. Method kembali segera setelah
// giliran selesai; UI mengikuti lewat event. Kegagalan LLM tidak
// membatalkan task yang sudah jalan (prinsip 6 PLAN/00 §7).
func (r *Runtime) Send(ctx context.Context, convID, text string, attachmentIDs []string) error {
	if r.turnMu.TryLock() {
		defer r.pump()
		return r.sendLocked(ctx, convID, text, attachmentIDs, "", store.RunTriggerUserMessage, "")
	}
	// Giliran lain sedang berjalan: antrekan, jangan ditolak. Pesan
	// yang hilang begitu saja adalah bug — user sudah mengetik dan
	// mengirakannya terkirim.
	return r.enqueue(ctx, convID, text, attachmentIDs)
}

// widenConversationAttachments membangun himpunan live-reference giliran:
// attachment giliran INI lebih dulu, lalu semua attachment yang pernah
// dirujuk percakapan (riwayat persist) — file yang dilampirkan di giliran
// sebelumnya tetap bisa dirujuk sepanjang sesi. Himpunan tetap tertutup
// milik user; kegagalan perluasan bukan fatal (fallback ke set giliran).
func (r *Runtime) widenConversationAttachments(ctx context.Context, convID string, attachmentIDs []string) ([]store.Attachment, error) {
	attachments, err := r.db.GetAttachments(ctx, attachmentIDs)
	if err != nil {
		return nil, err
	}
	if convID == "" {
		return attachments, nil
	}
	convIDs, err := r.db.GetConversationAttachmentIDs(ctx, convID)
	if err != nil || len(convIDs) == 0 {
		return attachments, nil
	}
	seen := make(map[string]bool, len(attachmentIDs)+len(convIDs))
	merged := make([]string, 0, len(attachmentIDs)+len(convIDs))
	for _, id := range attachmentIDs {
		if id != "" && !seen[id] {
			seen[id] = true
			merged = append(merged, id)
		}
	}
	for _, id := range convIDs {
		if id != "" && !seen[id] {
			seen[id] = true
			merged = append(merged, id)
		}
	}
	wider, err := r.db.GetAttachments(ctx, merged)
	if err != nil {
		return attachments, nil // fallback: giliran ini saja
	}
	return wider, nil
}

// sendLocked menyimpan pesan user lalu menjalankan satu giliran.
// turnMu harus dipegang pemanggil. persistedMsgID terisi untuk giliran
// dari antrean: pesan sudah ditulis saat diantre dan baru dihubungkan ke
// Run ketika eksekusi benar-benar dimulai (tidak ada Run untuk antrean).
func (r *Runtime) sendLocked(ctx context.Context, convID, text string, attachmentIDs []string, persistedMsgID, trigger, parentRunID string) error {
	// 1. Konteks. Daftarnya memuat operasi multi-agent supaya model tahu
	// bahwa mendelegate itu mungkin dilakukan.
	attachments, err := r.widenConversationAttachments(ctx, convID, attachmentIDs)
	if err != nil {
		return err
	}
	msgID := persistedMsgID
	if msgID == "" {
		msgID, err = r.persistUserMessage(ctx, convID, text, attachmentIDs)
		if err != nil {
			return err
		}
	}
	runCtx, runID, err := r.startExecutionRun(ctx, store.Run{
		ConversationID: convID, Trigger: trigger, ParentRunID: parentRunID,
		InitiatingMessageID: msgID,
	})
	if err != nil {
		return err
	}
	if err := r.db.SetMessageRunID(ctx, msgID, runID); err != nil {
		r.failExecutionBeforeTurn(ctx, runID, "message_link")
		return fmt.Errorf("agent: link the initiating message to its run: %w", err)
	}
	return r.executeTurn(runCtx, convID, text, attachments, runID, msgID)
}

// executeTurn registers cancellation before any context or provider request.
func (r *Runtime) executeTurn(ctx context.Context, convID, text string, attachments []store.Attachment, runID, userMessageID string) error {
	ctx, cancel := context.WithCancel(ctx)
	msgID := "m_" + ulid.Make().String()
	r.activateTurn(convID, runID, msgID, cancel)
	defer r.deactivateTurn(convID)
	defer cancel()
	if r.emit != nil {
		r.emit.Emit("chat:turn_start", turnStartPayload{ConvID: convID, RunID: runID, MsgID: msgID, UserMessageID: userMessageID})
	}
	client, err := r.client(ctx)
	if ctx.Err() != nil {
		r.endInterruptedTurn(ctx, convID, msgID, runID)
		return nil
	}
	if err != nil {
		kind := errorKind(err)
		r.finishRun(context.WithoutCancel(ctx), runID, store.RunStatusFailed, kind, map[string]any{"reason": "provider"})
		r.emitProviderStatus(false, 0, err.Error())
		r.failTurn(context.WithoutCancel(ctx), convID, msgID, runID, kind, friendlyTurnError(err))
		return nil
	}
	var msgs []llm.Message
	var usage ContextUsage
	prompt, textOnly := strings.CutPrefix(text, "/reply ")
	textOnly = textOnly || strings.TrimSpace(text) == "/reply"
	if textOnly {
		msgs, err = r.prepareTextReply(ctx, convID, userMessageID, prompt, client.InputBudget())
	} else {
		msgs, usage, err = r.prepareChatContext(ctx, client, convID, text, attachments, userMessageID, client.InputBudget(), client.RejectsImageInput())
	}
	if ctx.Err() != nil {
		r.endInterruptedTurn(ctx, convID, msgID, runID)
		return nil
	}
	if err != nil {
		r.failExecutionBeforeTurn(ctx, runID, "context")
		message := "Could not prepare the turn. Try this message again."
		if errors.Is(err, errTextReplyEmpty) {
			message = "Enter a message after /reply."
		} else if errors.Is(err, errChatSkillUnavailable) {
			message = "The selected skill is no longer available. Open Library Skills to check whether it is enabled."
		} else if errors.Is(err, errChatImageUnsupported) {
			message = "The selected model does not accept images. Select an image-capable model before retrying."
		} else if errors.Is(err, errChatImageUnavailable) {
			message = "The attached image is no longer available. Attach the file again from its current location."
		} else if errors.Is(err, errChatImageChanged) {
			message = "The attached image changed after it was added. Attach the current file in a new message to send it."
		} else if errors.Is(err, errTextReplyImage) {
			message = "Text replies can include attached text and pastes. Turn off Send image and try again."
		} else if errors.Is(err, errChatWorkspaceTooLarge) {
			message = "The workspace context exceeds this model’s input budget. Choose a model with a larger context window or use /reply for text-only work."
		} else if errors.Is(err, errChatInputTooLarge) {
			message = "The prompt and attachments exceed the estimated context budget. Shorten the message or remove an attachment."
		}
		r.failTurn(context.WithoutCancel(ctx), convID, msgID, runID, "preparation", message)
		return nil
	}
	if r.emit != nil && (usage.OmittedMessages > 0 || usage.CompactedMessages > 0) {
		r.emit.Emit("chat:context", chatContextPayload{ConvID: convID, RunID: runID, ContextUsage: usage})
	}
	return r.runTurn(ctx, convID, msgs, attachments, runID, msgID, client, textOnly)
}

func (r *Runtime) endInterruptedTurn(ctx context.Context, convID, msgID, runID string) {
	pctx := context.WithoutCancel(ctx)
	status, kind, message := store.RunStatusCanceled, "interrupted", "Turn stopped."
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		status, kind, message = store.RunStatusFailed, "timeout", "The turn timed out."
	}
	r.finishRun(pctx, runID, status, kind, map[string]any{"reason": "interrupted", "messageId": msgID})
	r.failTurn(pctx, convID, msgID, runID, kind, message)
}

type chatContextPayload struct {
	ConvID string `json:"convId"`
	RunID  string `json:"runId"`
	ContextUsage
}

// prepareChatContext budgets the full request before deciding what history
// can be sent live or summarized. Its snapshot excludes pending input.
// prepareChatContext budgets the full request before deciding what history
// can be sent live or summarized. Its snapshot excludes pending input.
// client is the turn's captured client: the summary request rides the same
// route and credential as the chat, never a re-resolved one.
func (r *Runtime) prepareChatContext(ctx context.Context, client *llm.Client, convID, userText string, attachments []store.Attachment, userMessageID string, budget int, rejectImages bool) ([]llm.Message, ContextUsage, error) {
	history, err := r.db.ListMessages(ctx, convID)
	var usage ContextUsage
	if err != nil {
		return nil, usage, err
	}
	for _, message := range history {
		if message.ID != userMessageID {
			continue
		}
		for _, input := range message.Inputs {
			if input.Kind == "skill" && !r.canReferenceSkill(ctx, convID, input.Name) {
				return nil, usage, errChatSkillUnavailable
			}
		}
		break
	}
	history = slices.DeleteFunc(history, func(message store.Message) bool {
		if message.ID == userMessageID {
			return false
		}
		return message.SubmissionState == "queued" || message.SubmissionState == "canceled" ||
			message.SubmissionState == "interrupted" || message.SubmissionState == "failed"
	})
	options := r.contextOptions(convID)
	options.Usage, options.InputBudget = &usage, budget
	options.loadCompaction = r.loadCompaction
	tools := r.turnToolsFiltered(ctx)
	msgs, err := buildContextWithHistory(ctx, r.db, convID, userText, attachments, tools, options, history, userMessageID)
	if err == nil && rejectImages && slices.ContainsFunc(msgs, func(msg llm.Message) bool { return len(msg.Images) > 0 }) {
		return nil, usage, errChatImageUnsupported
	}
	if err != nil || usage.OmittedMessages == 0 || usage.SummaryRefresh != "" {
		return msgs, usage, err
	}
	if r.summaryPaused(convID) {
		usage.SummaryRefresh = "deferred"
		return msgs, usage, nil
	}
	rows := compactableHistory(history)
	rows = slices.DeleteFunc(rows, func(message store.Message) bool { return message.ID == userMessageID })
	if err := r.summarizeDroppedHistory(ctx, client, convID, rows[:usage.OmittedMessages], budget); err != nil {
		switch {
		case errors.Is(err, errNoSummaryClient):
			// Tidak ada client untuk penjumlahan: bukan kegagalan provider,
			// jadi tidak ada jeda dan tidak ada pemberitahuan gagal.
			return msgs, usage, nil
		case errors.Is(err, errSummaryCanceled):
			// Stop saat ringkasan berjalan bukan kegagalan provider. Tidak ada
			// jeda, giliran ini memang berhenti — pesan berikutnya boleh
			// meminta ringkasan lagi segera.
			r.log.Info("agent: context summary canceled", "conv", convID)
			return msgs, usage, nil
		case errors.Is(err, errSummaryTooLarge):
			// Permintaan REFRESH baru ditolak di lokal karena budget; provider
			// tidak dihubungi. Bukan kegagalan. Berbeda dari ringkasan
			// tersimpan yang dilewati untuk ruang: ringkasan lama (bila
			// disertakan) tetap ada; hanya refresh-nya yang dilewati.
			r.log.Info("agent: context summary request does not fit the budget", "conv", convID)
			usage.SummaryRefresh = summaryRefreshBudgetSkipped
			return msgs, usage, nil
		case errors.Is(err, errSummaryUnavailable):
			// Ringkasan tidak bisa dibaca SEBELUM provider dihubungi pada
			// pembacaan kedua (pembangun sempat berhasil). Bukan kegagalan
			// provider: tidak ada jeda; dilaporkan sebagai tidak tersedia.
			r.log.Warn("agent: saved context summary could not be read", "conv", convID, "err", err)
			usage.SummaryRefresh = summaryUnavailable
			return msgs, usage, nil
		case errors.Is(err, errSummaryStore):
			// Provider SUDAH menjawab, hanya penyimpanan lokal yang gagal.
			// Bukan kegagalan provider: tidak ada jeda. Ringkasan lama tetap
			// dipakai, dan notice jujur bahwa yang baru tidak tersimpan.
			r.log.Warn("agent: context summary could not be saved", "conv", convID, "err", err)
			usage.SummaryRefresh = summaryUnsaved
			return msgs, usage, nil
		}
		// Hanya kegagalan provider sungguhan yang memulai jeda satu menit.
		r.pauseSummaries(convID)
		r.log.Warn("agent: context compaction skipped", "conv", convID, "err", err)
		usage.SummaryRefresh = "failed"
		return msgs, usage, nil
	}
	// Rebuild from the same history snapshot so the notice describes the
	// request after any saved summary was included.
	msgs, err = buildContextWithHistory(ctx, r.db, convID, userText, attachments, tools, options, history, userMessageID)
	return msgs, usage, err
}

// loadCompaction membaca ringkasan tersimpan lewat seam test bila ada.
func (r *Runtime) loadCompaction(ctx context.Context, convID string) (store.CompactionRow, bool, error) {
	if r.compactionRead != nil {
		return r.compactionRead(ctx, convID)
	}
	return r.db.GetCompaction(ctx, convID)
}

// compactionPause adalah jeda setelah satu kegagalan penjumlah. Sebuah
// provider yang sedang tumbang tidak boleh menerima satu panggilan
// ringkasan (yang pasti gagal lagi) di setiap kompaksi; giliran tetap
// berjalan dengan ringkasan lokal selama jeda ini.
const compactionPause = time.Minute

// summaryPaused melaporkan apakah percakapan ini masih dalam jeda setelah
// kegagalan penjumlah terakhir.
func (r *Runtime) summaryPaused(convID string) bool {
	r.compactionMu.Lock()
	defer r.compactionMu.Unlock()
	return r.now().Before(r.compactionRetryAfter[convID])
}

// pauseSummaries memulai jeda satu menit untuk percakapan. Entri yang sudah
// kedaluwarsa dibersihkan saat menulis supaya peta tidak tumbuh tanpa batas
// mengikuti jumlah percakapan yang pernah dibuka.
func (r *Runtime) pauseSummaries(convID string) {
	r.compactionMu.Lock()
	defer r.compactionMu.Unlock()
	now := r.sweepExpiredPausesLocked()
	if r.compactionRetryAfter == nil {
		r.compactionRetryAfter = make(map[string]time.Time)
	}
	r.compactionRetryAfter[convID] = now.Add(compactionPause)
}

// sweepExpiredPausesLocked membuang entri jeda yang sudah kedaluwarsa
// supaya peta tidak tumbuh tanpa batas, lalu mengembalikan waktu sekarang.
// Pemanggil HARUS sudah memegang compactionMu.
func (r *Runtime) sweepExpiredPausesLocked() time.Time {
	now := r.now()
	for id, until := range r.compactionRetryAfter {
		if !now.Before(until) {
			delete(r.compactionRetryAfter, id)
		}
	}
	return now
}

// DropConversationContext membuang state konteks dalam memori milik satu
// percakapan: jeda penjumlah dan entri jeda yang kedaluwarsa. Dipanggil saat
// sesi Private ditutup dan saat percakapan dihapus, supaya state percakapan
// yang sudah tidak ada tidak tertinggal di memori.
func (r *Runtime) DropConversationContext(convID string) {
	r.compactionMu.Lock()
	defer r.compactionMu.Unlock()
	delete(r.compactionRetryAfter, convID)
	r.sweepExpiredPausesLocked()
}

// now adalah jam untuk jeda penjumlah; nil memakai time.Now. Test
// menggantinya dengan jam terkontrol supaya kedaluwarsa tidak perlu
// menunggu satu menit sungguhan.
func (r *Runtime) now() time.Time {
	if r.compactionNow != nil {
		return r.compactionNow()
	}
	return time.Now()
}

// turnToolsFiltered adalah turnTools ditambah deny list kebijakan user
// (PLAN/13 §5 #6): tool yang dilarang tidak ditawarkan ke model.
// Pemeriksaan di gateway tetap ada — manifest dan choke point adalah dua
// lapis yang independen, dan manifest bisa basi terhadap settings yang
// berubah di tengah giliran. Gagal baca settings diperlakukan fail-open
// (sama seperti gateway.DenyReason) dan dicatat.
func (r *Runtime) turnToolsFiltered(ctx context.Context) []*registry.Tool {
	tools := turnTools()
	pats, err := gateway.DenyPatterns(ctx, r.db)
	if err != nil {
		r.log.Warn("agent: deny list tidak terbaca, semua tool ditawarkan", "err", err)
		return tools
	}
	return gateway.FilterAllowed(pats, tools)
}

// persistUserMessage menulis pesan user ke riwayat dan menyentuh judul
// percakapan. Id pesannya dikembalikan supaya giliran dari antrean bisa
// menghapusnya kembali saat user membatalkan antrean.
func (r *Runtime) persistUserMessage(ctx context.Context, convID, text string, attachmentIDs []string) (string, error) {
	return r.persistUserMessageWithState(ctx, convID, text, attachmentIDs, "")
}

func (r *Runtime) persistUserMessageWithState(ctx context.Context, convID, text string, attachmentIDs []string, state string) (string, error) {
	msg := store.Message{
		ID:              "m_" + ulid.Make().String(),
		ConversationID:  convID,
		Role:            "user",
		Content:         text,
		Attachments:     attachmentIDs,
		SubmissionState: state,
	}
	if err := r.db.InsertMessage(ctx, msg); err != nil {
		return "", err
	}
	title := text
	if len(title) > 60 {
		title = title[:60]
	}
	_ = r.db.TouchConversation(ctx, convID, title)
	return msg.ID, nil
}

// continueInstruction disuntikkan ke konteks saat melanjutkan giliran
// yang berhenti di tengah pekerjaan; tidak pernah dipersist sebagai pesan
// user — user tidak mengetiknya.
const continueInstruction = "The previous turn stopped mid-task. " +
	"Continue exactly where you left off; do not repeat steps whose results are already in the conversation."

// Continue melanjutkan giliran yang berhenti di tengah pekerjaan (tombol
// "Continue") TANPA menambah pesan user baru: konteks dibangun ulang dari
// riwayat percakapan, lalu loop berjalan tanpa batas iterasi. Creates a
// continuation Run linked to the latest Run of this conversation.
func (r *Runtime) Continue(ctx context.Context, convID string) error {
	return r.ContinueRun(ctx, convID, "")
}

func (r *Runtime) ContinueRun(ctx context.Context, convID, parent string) error {
	if !r.turnMu.TryLock() {
		return ErrTurnInProgress
	}
	defer r.pump()

	latest := r.latestRunID(ctx, convID)
	if parent == "" {
		parent = latest
	} else if parent != latest {
		return fmt.Errorf("the conversation has a newer turn")
	} else if previous, err := r.db.GetRun(ctx, parent); err != nil || previous.Status != store.RunStatusCapped {
		return fmt.Errorf("this turn cannot be continued")
	}
	runCtx, runID, err := r.startExecutionRun(ctx, store.Run{
		ConversationID: convID, Trigger: store.RunTriggerContinuation, ParentRunID: parent,
	})
	if err != nil {
		return err
	}
	return r.executeTurn(runCtx, convID, continueInstruction, nil, runID, "")
}

// Retry re-executes a failed/stopped user turn as a new Run with retry
// trigger linked to the latest Run of the conversation.
func (r *Runtime) Retry(ctx context.Context, convID, text string, attachmentIDs []string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("pesan kosong")
	}
	if !r.turnMu.TryLock() {
		return ErrTurnInProgress
	}
	defer r.pump()
	parent := r.latestRunID(ctx, convID)
	return r.sendLocked(ctx, convID, text, attachmentIDs, "", store.RunTriggerRetry, parent)
}

// gateResumeWait batas menunggu giliran lain selesai sebelum resume
// gate menyerah. Panjangnya sengaja selaras ApprovalTimeout taskmgr:
// melebihi itu, keputusan gate sendiri sudah kedaluwarsa.
const gateResumeWait = 10 * time.Minute

// gateResumePoll jeda antar percobaan TryLock saat giliran lain
// sedang berjalan. Resume berjalan di goroutine sendiri, jadi tidur
// di sini tidak memblokir siapa pun.
const gateResumePoll = 2 * time.Second

// ResumeAfterGate melanjutkan percakapan setelah user memutuskan satu
// confirmation gate. Dipanggil dari callback taskmgr (goroutine worker/
// timer), jadi giliran lanjutan dijalankan di goroutine sendiri. Late
// decisions create a new gate_resume Run carrying parent_run_id and
// resumed_task_id while the original task keeps its original run_id.
func (r *Runtime) ResumeAfterGate(taskID, convID, tool string, approved bool, denyReason string) {
	if convID == "" {
		return
	}
	// Giliran yang sedang berjalan untuk percakapan ini sedang
	// MENUNGGU keputusan gate di dalam loop (awaitGateDecision) —
	// ia yang akan mengonsumsi hasilnya sendiri.
	if r.currentConv() == convID {
		return
	}
	go func() {
		instr := r.gateInstruction(taskID, tool, approved, denyReason)
		deadline := time.Now().Add(gateResumeWait)
		for {
			if r.turnMu.TryLock() {
				func() {
					defer r.pump()
					ctx, cancel := context.WithTimeout(context.Background(), queuedTurnTimeout)
					defer cancel()
					parentRunID := ""
					if task, err := r.db.GetTask(ctx, taskID); err == nil {
						parentRunID = task.RunID
					}
					// Repeated late-approval notifications for the same parked
					// task must never create duplicate continuation Runs.
					if existing, ok, err := r.db.FindGateResumeRun(ctx, taskID); err == nil && ok {
						_ = existing
						if parentRunID != "" {
							if parent, perr := r.db.GetRun(ctx, parentRunID); perr == nil &&
								parent.Status == store.RunStatusWaitingApproval {
								r.finishRun(ctx, parentRunID, store.RunStatusCompleted, "",
									map[string]any{"reason": "gate_resolved", "taskId": taskID, "approved": approved})
								r.addRunEvent(ctx, parentRunID, "gate.resolved",
									"Gate resolved; continuing in a resumed run", taskID, "",
									map[string]any{"approved": approved})
							}
						}
						return
					}
					// A prior attempt that ended waiting for this gate is
					// terminal now: continuation lives in the new Run. A Run
					// that was already terminal (e.g. canceled by Stop) keeps
					// its terminal status but still gets a clear resolution event.
					if parentRunID != "" {
						if parent, err := r.db.GetRun(ctx, parentRunID); err == nil {
							if parent.Status == store.RunStatusWaitingApproval {
								r.finishRun(ctx, parentRunID, store.RunStatusCompleted, "",
									map[string]any{"reason": "gate_resolved", "taskId": taskID, "approved": approved})
							}
							r.addRunEvent(ctx, parentRunID, "gate.resolved",
								"Gate resolved; continuing in a resumed run", taskID, "",
								map[string]any{"approved": approved})
						}
					}
					runCtx, runID, err := r.startExecutionRun(ctx, store.Run{
						ConversationID: convID, Trigger: store.RunTriggerGateResume,
						ParentRunID: parentRunID, ResumedTaskID: taskID,
					})
					if err != nil {
						r.log.Warn("agent: create gate resume run", "conv", convID, "task", taskID, "err", err)
						return
					}
					r.addRunEvent(runCtx, runID, "gate.resume",
						"Resuming conversation after gate decision", taskID, "",
						map[string]any{"approved": approved})
					if err := r.runResumeTurn(runCtx, convID, instr, runID); err != nil {
						r.log.Warn("agent: gate resume turn failed", "conv", convID, "task", taskID, "err", err)
					}
				}()
				return
			}
			// Giliran lain sedang berjalan (user mengetik sambil gate
			// pending). Tunggu; resume tetap wajib jalan setelahnya.
			if time.Now().After(deadline) {
				r.log.Warn("agent: gate resume ditinggalkan — turnMu tidak kunjung bebas", "task", taskID, "conv", convID)
				return
			}
			time.Sleep(gateResumePoll)
		}
	}()
}

// currentConv membaca conversation milik giliran yang sedang berjalan
// ("" bila tidak ada). Dipakai ResumeAfterGate supaya keputusan gate
// yang sedang dikonsumsi giliran hidup tidak memicu giliran resume
// redundan.
func (r *Runtime) currentConv() string {
	r.turnStateMu.Lock()
	defer r.turnStateMu.Unlock()
	return r.curConvID
}

// gateInstruction merakit pesan synthetic untuk giliran lanjutan.
// Hasil task diambil lewat TaskSummary (task sudah terminal saat
// callback tiba, jadi tidak menunggu); kegagalan membacanya tidak
// boleh membatalkan resume — model tetap diberi tahu keputusannya.
func (r *Runtime) gateInstruction(taskID, tool string, approved bool, denyReason string) string {
	if approved {
		resultJSON := `{"status":"unknown"}`
		if spec, _, err := r.gw.TaskSummary(context.Background(), taskID); err == nil {
			if b, err := json.Marshal(spec); err == nil {
				resultJSON = string(b)
			}
		} else {
			r.log.Warn("agent: gate resume TaskSummary", "task", taskID, "err", err)
		}
		return fmt.Sprintf(
			"GATE RESOLUTION: the user APPROVED task %s (tool %s) and it has finished running. "+
				"Its result, in the same shape as a tool result:\n%s\n\n"+
				"Continue the job from where you left off: interpret the result, take the "+
				"next steps the objective needs, or report the outcome to the user.",
			taskID, tool, resultJSON)
	}
	denied := "it was DENIED by the user"
	switch {
	case denyReason == "canceled_by_user":
		denied = "the user CANCELED the parked task before it ran"
	case denyReason != "":
		denied = fmt.Sprintf("it was DENIED by the user (reason: %s)", denyReason)
	}
	return fmt.Sprintf(
		"GATE RESOLUTION: task %s (tool %s) was not executed — %s. "+
			"Do not retry the same call and do not wait for it: continue the job a "+
			"different way, or ask the user how to proceed.",
		taskID, tool, denied)
}

// runResumeTurn menjalankan giliran lanjutan dari instruksi synthetic
// (tidak dipersist sebagai pesan user — user tidak mengetiknya, pola
// yang sama dengan Continue).
func (r *Runtime) runResumeTurn(ctx context.Context, convID, instruction, runID string) error {
	return r.executeTurn(ctx, convID, instruction, nil, runID, "")
}

// runTurn mengeksekusi satu giliran dengan konteks yang sudah siap.
// turnMu harus dipegang pemanggil (Send/Continue/Retry/Resume) supaya dua
// giliran tidak bercampur di satu conversation.
func (r *Runtime) runTurn(ctx context.Context, convID string, msgs []llm.Message, attachments []store.Attachment, runID, msgID string, client *llm.Client, textOnly bool) error {
	if runID != "" {
		ctx = gateway.WithRunID(ctx, runID)
	}
	tracker := newRunTracker(r, runID)
	ctx = withRunTracker(ctx, tracker)
	defer tracker.close()

	// Baris orchestrator untuk giliran ini: parent dari setiap worker
	// yang nanti di-spawn.
	var orchID string
	if !textOnly {
		var err error
		orchID, err = r.beginTurn(ctx, convID)
		if err != nil {
			r.log.Error("agent: begin orchestrator turn", "err", err)
		}
	}
	r.setTurnCtx(convID, orchID)
	defer func() {
		r.endTurn(context.WithoutCancel(ctx), orchID)
		r.setTurnCtx("", "")
	}()

	// Identitas pemanggil untuk operasi multi-agent dari giliran ini: baris
	// orchestrator (bukan variabel global) — supaya worker yang memanggil
	// operasi yang sama dibedakan lewat caller.go, bukan saling menimpa.
	if orchID != "" {
		ctx = withAgentCaller(ctx, agentCaller{AgentID: orchID, ConvID: convID})
	}

	// 3. Loop tool-calling tanpa batas iterasi; 1 tool call per langkah.
	// Loop-nya diekstrak ke runAgentLoop supaya worker memakai kode yang
	// persis sama (lihat loop.go).
	spec := loopSpec{
		textOnly:    textOnly,
		msgs:        msgs,
		client:      client,
		convID:      convID,
		msgID:       msgID,
		runID:       runID,
		taskConvID:  convID,
		attachments: attachments,
		emit:        true,
		agentID:     orchID,
		// Dibaca sekali per giliran: setting berubah di tengah giliran
		// berlaku pada giliran berikutnya, bukan memotong stream yang
		// sedang berjalan.
		showThoughts:      showThinkingEnabled(ctx, r.db),
		streamInterval:    perfStreamInterval(ctx, r.db),
		parallelToolCalls: perf.ParallelToolLimit(ctx, r.db, MaxParallelToolCalls),
	}
	if orchID != "" {
		// Orchestrator ikut membaca mailbox-nya (M-3): worker bisa bertanya
		// balik lewat agent_ask, dan hasil worker yang selesai saat giliran
		// masih berjalan masuk konteks tanpa harus di-collect satu-satu.
		// Drain yang sama seperti worker — cursor per giliran.
		mb := &mailboxCursor{}
		spec.drain = func(int) []llm.Message { return mb.drain(ctx, r, orchID) }
	}
	out := r.runAgentLoop(ctx, spec)

	// 4. Kalau loop gagal di tengah, parsial yang sudah mengalir tetap
	//    disimpan lalu errornya dilaporkan sebagai system_error — supaya user
	//    melihat kenapa giliran ini berhenti, bukan cuma jawaban yang terpotong.
	//    Persist-nya PAKAI WithoutCancel: penyebab paling umum loop berhenti
	//    adalah Stop/cancel (tombol Stop M-3), dan menulis DB dengan ctx yang
	//    sudah cancel membuang riwayat parsial persis saat user meminta
	//    berhenti.
	if out.err != nil {
		pctx := context.WithoutCancel(ctx)
		tracker.close()
		r.persistPartial(pctx, convID, msgID, runID, "provider_error", out.content, out.reasoning, out.toolCalls, out.toolResults)
		kind := errorKind(out.err)
		r.finishRun(pctx, runID, store.RunStatusFailed, kind, map[string]any{"reason": "error", "messageId": msgID})
		r.failTurn(pctx, convID, msgID, runID, kind, friendlyTurnError(out.err))
		return nil
	}
	if out.interrupted {
		pctx := context.WithoutCancel(ctx)
		tracker.close()
		r.persistPartial(pctx, convID, msgID, runID, "interrupted", out.content, out.reasoning, out.toolCalls, out.toolResults)
		r.endInterruptedTurn(ctx, convID, msgID, runID)
		return nil
	}

	// 5. Persist jawaban (satu baris assistant berisi semua tool call +
	// hasil + konten final) lalu selesaikan giliran.
	final := store.Message{
		ID:             msgID,
		ConversationID: convID,
		RunID:          runID,
		Role:           "assistant",
		CreatedAt:      time.Now().Unix(),
		Content:        out.content,
		Reasoning:      out.reasoning,
		ToolCalls:      out.toolCalls,
		ToolResults:    out.toolResults,
	}
	// Giliran yang berakhir dengan task masih diparkir di confirmation
	// gate BUKAN giliran selesai: laporkan waiting_approval supaya UI
	// tidak terlihat "sudah dikerjakan" padahal tool-nya belum jalan.
	reason := "complete"
	if out.partialReason != "" {
		reason = out.partialReason
	}
	for _, id := range out.pendingTasks {
		if st, ok := r.gw.TaskStatus(id); ok && st == "pending_confirmation" {
			reason = "waiting_approval"
			break
		}
	}
	tracker.close()
	rctx := context.WithoutCancel(ctx)
	status := store.RunStatusCompleted
	if reason == "waiting_approval" {
		status = store.RunStatusWaitingApproval
	} else if reason != "complete" {
		status = store.RunStatusCapped
	}
	final.ResponseState = reason

	if err := r.runs.CommitChatResponse(rctx, final, status); err != nil {
		r.log.Error("agent: persist assistant message", "err", err)
		r.keepUnsavedResponse(final, status)
		r.transitionRun(rctx, runID, store.RunStatusPausing, "", map[string]any{"reason": "save_failed"})
		r.transitionRun(rctx, runID, store.RunStatusPaused, "", map[string]any{"reason": "save_failed"})
		r.emitDone(donePayload{ConvID: convID, RunID: runID, MsgID: msgID, Reason: "save_failed",
			Kind: "storage", Error: "The response could not be saved."})
		return nil
	}
	_ = r.db.TouchConversation(rctx, convID, "")
	r.emitDone(donePayload{ConvID: convID, RunID: runID, MsgID: msgID, Reason: reason})
	return nil
}

// persistPartial menyimpan konten yang sudah mengalir sebelum error,
// agar riwayat tetap utuh untuk giliran berikutnya.
func (r *Runtime) persistPartial(ctx context.Context, convID, msgID, runID, responseState, content, reasoning string, calls []store.ToolCallRecord, results []store.ToolResultRecord) {
	if content == "" && len(calls) == 0 {
		return
	}
	msg := store.Message{
		ID: msgID, ConversationID: convID, RunID: runID, Role: "assistant",
		Content: content, Reasoning: reasoning, ToolCalls: calls, ToolResults: results, ResponseState: responseState,
	}
	if err := r.db.InsertMessage(ctx, msg); err != nil {
		r.log.Error("agent: persist partial", "err", err)
	}
}

// failTurn menyimpan pesan error dan memberi tahu UI — tool yang sudah
// jalan tetap berjalan (prinsip "kegagalan LLM tidak membatalkan kerja").
//
// Pesan yang dipersist adalah teksnya saja, tanpa prefiks "Terjadi
// kesalahan: ". Prefiks itu dulu ditambahkan di sini sekaligus muncul
// sebagai judul kartu di UI, sehingga satu kegagalan tampil sebagai dua
// kalimat berbeda tentang hal yang sama. Judul kartu kini datang dari
// kind, dan isi kartu adalah pesannya apa adanya.
func (r *Runtime) failTurn(ctx context.Context, convID, msgID, runID, kind, errMsg string) {
	msg := store.Message{
		ConversationID: convID,
		RunID:          runID,
		Role:           "system_error",
		Content:        errMsg,
		ErrorKind:      kind,
	}
	if err := r.db.InsertMessage(ctx, msg); err != nil {
		r.log.Error("agent: persist error message", "err", err)
	}
	var userMessageID string
	if run, err := r.db.GetRun(ctx, runID); err == nil {
		userMessageID = run.InitiatingMessageID
		_ = r.db.SetSubmissionState(ctx, userMessageID, "failed")
	}
	r.emitDone(donePayload{
		ConvID: convID, RunID: runID, MsgID: msgID, UserMessageID: userMessageID, Reason: "error", Kind: kind, Error: errMsg,
	})
}

func (r *Runtime) rejectTool(callID, reason, convID, msgID, tool string, args map[string]any) store.ToolResultRecord {
	r.emit.Emit("chat:tool", toolPayload{ConvID: convID, MsgID: msgID, Tool: tool, Args: args, Status: "rejected"})
	return store.ToolResultRecord{ID: callID, Status: "rejected", Error: reason}
}

func marshalJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("{}")
	}
	return b
}

// ProviderFromSettings membangun ClientFunc produksi: endpoint, model,
// dan credential mengikuti route aktif — override dev/test
// AGENT1337_API_BASE_URL menang dengan managed credential, lalu custom
// provider aktif (BaseURL + APIKey miliknya apa adanya), lalu Developer
// API (base konstan + key dari settings/env lewat keyFunc). Bila app
// belum diaktifkan (model kosong dan tidak ada fallback), giliran gagal
// dengan pesan yang mengarahkan ke Settings.
func ProviderFromSettings(db *store.DB, keyFunc func() (string, error), fallbackModel string) ClientFunc {
	return ProviderFromSettingsWithCapabilities(db, keyFunc, fallbackModel, nil)
}

// ProviderFromSettingsWithCapabilities applies capability evidence only when
// the caller can tie it to this exact settings snapshot and resolved route.
func ProviderFromSettingsWithCapabilities(db *store.DB, keyFunc func() (string, error), fallbackModel string,
	modelCapabilities func(map[string]string, llm.Config) providerapi.ModelCapabilities) ClientFunc {
	return func(ctx context.Context) (*llm.Client, error) {
		settings, err := db.AllSettings(ctx)
		if err != nil {
			return nil, err
		}
		// Resolve the active route fail-closed: explicit dev/test override wins;
		// otherwise a valid active custom provider uses its own endpoint/model/
		// credential; an invalid/missing explicit custom route returns a safe
		// configuration error without any outbound request or managed fallback.
		base, customKey, customEndpoint, endpointErr := providerapi.EffectiveChatEndpointInfo(settings)
		if endpointErr != nil {
			return nil, endpointErr
		}
		// Model ownership follows endpoint ownership: only the active custom
		// endpoint uses the custom provider's model. Managed/override routes
		// use the managed model preference and never inherit a custom model.
		var protocol string
		model := unquote(settings["provider.model"])
		if customEndpoint {
			cp, ok := providerapi.ActiveCustom(settings)
			if !ok || strings.TrimSpace(cp.Model) == "" {
				return nil, errors.New("custom provider has no model — choose a model in Settings")
			}
			protocol = cp.Protocol
			model = strings.TrimSpace(cp.Model)
		}
		if model == "" {
			model = fallbackModel
		}
		if model == "" {
			return nil, errors.New("no model configured — activate the Developer API or add a custom provider in Settings")
		}
		// Credential mengikuti kepemilikan endpoint, bukan sekadar ada/tidaknya
		// string key: custom aktif selalu memakai APIKey-nya sendiri (kosong
		// berarti tanpa auth), tidak pernah fallback ke keyFunc managed. Override
		// dev/test dan route managed tetap memakai managed credential via keyFunc.
		var key string
		if customEndpoint {
			key = customKey
		} else if keyFunc != nil {
			key, err = keyFunc()
			if err != nil {
				return nil, fmt.Errorf("provider credential unavailable: %w", err)
			}
		}
		cfg := llm.Config{Protocol: protocol, BaseURL: base, APIKey: key, Model: model}
		if modelCapabilities != nil {
			capabilities := modelCapabilities(settings, cfg)
			cfg.ImageInput = capabilities.ImageInput
			cfg.ContextWindowTokens = capabilities.ContextLimits.WindowTokens
			cfg.MaxInputTokens = capabilities.ContextLimits.InputTokens
			effort := unquote(settings["provider.reasoning_effort"])
			if cfg.Protocol != providerapi.ProtocolAnthropic && slices.Contains(capabilities.ReasoningEfforts, effort) {
				cfg.ReasoningEffort = effort
			}
		}
		return llm.New(cfg), nil
	}
}

// friendlyTurnError mengubah error gateway menjadi pesan yang bisa
// dibaca user di bubble chat (PLAN/09 §5.4: 402/429 → pesan ramah).
func friendlyTurnError(err error) string {
	if errors.Is(err, errTextReplyTool) {
		return "The provider returned a tool call for a text-only request. Try another model."
	}
	var auth *llm.ErrAuth
	if errors.As(err, &auth) {
		return "API key ditolak gateway (401/403) — periksa atau aktifkan ulang key di Settings."
	}
	var st *llm.ErrStatus
	if errors.As(err, &st) {
		switch st.Status {
		case 402:
			return "Kredit Developer API habis (402) — isi ulang di panel developer, lalu lanjutkan."
		case 429:
			return "The provider is rate limiting requests (HTTP 429). Wait briefly before retrying."
		}
		if st.Status >= 500 {
			return fmt.Sprintf("Provider unavailable (HTTP %d). Try the request again when the provider recovers.", st.Status)
		}
		return fmt.Sprintf("The provider rejected the request (HTTP %d). Check the selected model and endpoint.", st.Status)
	}
	var redirect *llm.ErrRedirect
	if errors.As(err, &redirect) {
		return "Provider redirected the request. Redirects are blocked to protect credentials — check the provider Base URL in Settings."
	}
	// A provider read timeout can arrive as context.DeadlineExceeded even
	// while the parent turn remains active.
	if timeoutErr(err) {
		return "The provider did not respond in time."
	}
	if transientLLMErr(err) {
		return "The connection to the provider was interrupted."
	}
	return err.Error()
}

// timeoutErr melaporkan apakah rantai error berakhir pada timeout baca
// (net.Error timeout atau context deadline), termasuk pembungkusan
// "gagal setelah retry" dan "stream read" dari client LLM.
func timeoutErr(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// errorKind mengklasifikasikan error giliran untuk judul kartu di UI.
// Nilainya stabil dan dipakai frontend; jangan ganti tanpa memperbarui
// pemetaan di ChatErrorCard.
func errorKind(err error) string {
	if errors.Is(err, errTextReplyTool) {
		return "provider"
	}
	var auth *llm.ErrAuth
	if errors.As(err, &auth) {
		return "auth"
	}
	var st *llm.ErrStatus
	if errors.As(err, &st) {
		switch st.Status {
		case 402:
			return "quota"
		case 429:
			return "rate_limit"
		}
		return "provider"
	}
	if errors.Is(err, context.Canceled) {
		return "interrupted"
	}
	if timeoutErr(err) {
		return "timeout"
	}
	if transientLLMErr(err) {
		return "network"
	}
	return "unknown"
}

func unquote(s string) string {
	var out string
	if err := json.Unmarshal([]byte(s), &out); err == nil {
		return out
	}
	return s
}

// artifactsFromRefs mengubah referensi ringan → baris artifact (utility).
func artifactsFromRefs(refs []registry.ArtifactRef) []store.Artifact {
	out := make([]store.Artifact, 0, len(refs))
	for _, r := range refs {
		out = append(out, store.Artifact{Name: r.Name, Kind: r.Kind, Entries: r.Entries, SizeBytes: r.SizeBytes})
	}
	return out
}
