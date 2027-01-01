package agent

import (
	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/programs"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// loopSpec mendeskrips satu giliran agent: pesan, provider, dan tempat
// hasil disimpan.
//
// loopOutcome sengaja dipisah dari loopSpec supaya orchestrator dan worker
// memakai loop yang PERSIS sama. Saat dulu keduanya akan ditulis dua kali
// dan GuaranteedMd berjalur — worker jadi lupa tidak memanggil TaskSummary
// untuk pending_confirmation, dan bug seperti itu hanya muncul di jalur
// worker yang lebih jarang diuji.
type loopSpec struct {
	msgs     []llm.Message
	client   *llm.Client
	textOnly bool

	// convID: tempat pesan orkestrator/worker disimpan (worker punya
	// conversation sendiri).
	convID string
	// msgID hanya untuk event emit; worker mengosongkannya karena tidak
	// memancarkan event chat.
	msgID string
	// runID mengidentifikasi Run giliran ini di event chat:context in-turn,
	// supaya UI bisa membuang event dari run lain. Kosong untuk worker.
	runID string
	// taskConvID: conversation_id yang ditempelkan ke task. Worker memakai
	// conversation INDUK di sini supaya hasil worker tetap muncul di report
	// dan matriks ATT&CK milik user — itu justru alasan worker berguna.
	// Kalau worker memakai conversation-nya sendiri, hasil pindainya lenyap dari
	// report dan produk kehilangan seluruh nilainya.
	taskConvID  string
	attachments []store.Attachment

	// agentID: baris agen yang menjalankan loop ini (orchestrator turn atau
	// worker). Kalau terisi, ctx setiap tool call dilampiri identitas ini
	// (caller.go) supaya operasi multi-agent tahu SIAPA yang memanggil —
	// worker yang spawn menjadi parent anaknya, bukan orchestrator.
	agentID string
	// emit false untuk worker: event chat milik giliran user, bukan
	// worker, dan mencampurkannya akan merusak UI.
	emit bool
	// showThoughts false = jangan alirkan fragmen thinking ke UI
	// (setting ui.show_thinking). Reasoning tetap dikumpulkan dan
	// dipersist — mematikannya hanya menghemat bridge + render, bukan
	// riwayat.
	showThoughts bool
	// streamInterval jeda flush fragmen stream ke UI (0 = default
	// streamFlushInterval). Smart Agent memperpanjangnya.
	streamInterval time.Duration
	// parallelToolCalls jumlah tool call serentak per gelombang
	// (0 = MaxParallelToolCalls). Smart Agent menurunkannya.
	parallelToolCalls int
	// drain dipanggil tiap iterasi sebelum model dipanggil; isinya
	// disisipkan sebagai konteks tambahan. Dipakai worker untuk membaca
	// mailbox. Nil untuk orchestrator.
	drain func(iter int) []llm.Message
	// toolHook melihat setiap pemanggilan tool sebelum dieksekusi
	// (worker memakainya untuk mengaudit). Nil kalau tidak perlu.
	toolHook func(name string, args map[string]any)
}

type loopOutcome struct {
	content string
	// reasoning menampung thinking model lintas iterasi (dipisah \n\n
	// antar iterasi) — dipersist bersama baris assistant.
	reasoning   string
	toolCalls   []store.ToolCallRecord
	toolResults []store.ToolResultRecord
	// interrupted true kalau context dibatalkan (worker/turn dihentikan).
	interrupted   bool
	partialReason string
	// pendingTasks berisi task ID yang hasil tool-nya masih diparkir
	// menunggu keputusan user (pending_confirmation). Runtime memakai
	// ini untuk melaporkan akhir giliran sebagai waiting_approval, bukan
	// complete — model tidak boleh terlihat "selesai" padahal kerjaannya
	// baru di-approve/deny.
	pendingTasks []string
	// err menyimpan kegagalan yang terjadi di tengah loop (mis. stream LLM
	// putus). content pada saat itu tetap berisi apa pun yang SUDAH mengalir,
	// supaya parsial tidak hilang; pemanggil memakai err untuk memberi tahu
	// user lewat failTurn.
	err error
}

// streamOuterRetries meliputi retry internal client (3 attempt cepat):
// provider yang down 10-60 detik tidak boleh mematikan giliran yang
// sedang bekerja. Total kesabaran loop ≈ inner 3× + backoff luar.
const streamOuterRetries = 3

// streamOuterBackoff jeda antar percobaan luar. Var (bukan const)
// supaya test bisa memendekkannya alih-alih menunggu puluhan detik.
var streamOuterBackoff = []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second}

// transientLLMErr melaporkan apakah error layak dicoba ulang di lapisan
// loop: semuanya KECUALI auth, 4xx non-429, dan pembatalan ctx. 5xx,
// connection refused/reset, TLS, dan timeout dianggap sesaat.
//
// context.DeadlineExceeded ikut dianggap sesaat: http.Client.Timeout saat
// membaca body stream muncul sebagai deadline exceeded, dan itu bukan
// pembatalan giliran. Pembatalan sungguhan terdeteksi dari ctx.Err() di
// pemanggil (loop memeriksanya sebelum dan sesudah retry).
func transientLLMErr(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var auth *llm.ErrAuth
	if errors.As(err, &auth) {
		return false
	}
	var st *llm.ErrStatus
	if errors.As(err, &st) {
		return st.Status == 429 || st.Status >= 500
	}
	var redirect *llm.ErrRedirect
	return !errors.As(err, &redirect)
}

// Ambang coalescing fragmen stream (chat:delta / chat:thought).
//
// Provider mengalirkan jawaban dan reasoning sebagai fragmen SSE per
// token. Satu event Wails per fragmen berarti ratusan lintasan bridge +
// render ulang chat pane per detik — persis saat model menulis paling
// cepat, tombol berhenti merespons. Buffer dikirim per ambang waktu ATAU
// ukuran, dan selalu di-flush sebelum event chat lain supaya urutan
// pikiran → teks → tool tetap benar.
const (
	streamFlushInterval = 50 * time.Millisecond
	streamFlushBytes    = 4096
)

// streamCoalescer menahan fragmen satu jenis event dan mengirimnya
// berkala. Hanya dipakai dari goroutine callback stream (readSSE memanggil
// onEvent sinkron), jadi tidak perlu lock. Method nil-safe: coalescer nil
// berarti event ini tidak dialirkan.
type streamCoalescer struct {
	emit   Emitter
	event  string
	convID string
	msgID  string
	// interval jeda flush minimum. Smart Agent memperpanjangnya supaya
	// bridge + render tidak dipanggil sesering mode normal.
	interval time.Duration
	buf      strings.Builder
	last     time.Time
}

func newStreamCoalescer(emit Emitter, event, convID, msgID string, interval time.Duration) *streamCoalescer {
	if interval <= 0 {
		interval = streamFlushInterval
	}
	return &streamCoalescer{
		emit: emit, event: event, convID: convID, msgID: msgID,
		interval: interval, last: time.Now(),
	}
}

func (c *streamCoalescer) add(fragment string) {
	if c == nil || fragment == "" {
		return
	}
	c.buf.WriteString(fragment)
	if c.buf.Len() >= streamFlushBytes || time.Since(c.last) >= c.interval {
		c.flush()
	}
}

func (c *streamCoalescer) flush() {
	if c == nil || c.emit == nil || c.buf.Len() == 0 {
		return
	}
	payload := c.buf.String()
	c.buf.Reset()
	c.last = time.Now()
	c.emit.Emit(c.event, streamFragmentPayload{ConvID: c.convID, MsgID: c.msgID, Delta: payload})
}

// discard membuang buffer tanpa mengirim. Dipakai saat attempt baru
// meregenerasi jawaban dari awal (chat:reset): fragmen attempt yang putus
// tidak boleh menempel ke jawaban attempt berikutnya.
func (c *streamCoalescer) discard() {
	if c == nil {
		return
	}
	c.buf.Reset()
	c.last = time.Now()
}

type turnClientKey struct{}

// runAgentLoop menjalankan loop tool-calling sampai model menjawab final,
// dibatalkan, atau gagal. Tidak ada batas jumlah iterasi: agen boleh terus
// memanggil tool sampai pekerjaannya selesai.
func (r *Runtime) runAgentLoop(ctx context.Context, spec loopSpec) loopOutcome {
	var out loopOutcome
	client := spec.client
	if client == nil {
		client, _ = ctx.Value(turnClientKey{}).(*llm.Client)
	}
	if client == nil {
		c, err := r.client(ctx)
		if err != nil {
			out.err = err
			return out
		}
		client = c
	}
	// Detached workers keep the provider selected by their parent Run.
	ctx = context.WithValue(ctx, turnClientKey{}, client)

	var (
		content       string
		turnReasoning string
		toolCalls     []store.ToolCallRecord
		toolResults   []store.ToolResultRecord
	)
	msgs := spec.msgs
	// Prefix awal (system + riwayat + prompt user) tidak pernah
	// dikompaksi di tengah giliran; hanya pesan yang ditambahkan loop.
	baseLen := len(msgs)
	var inTurnCompaction loopCompactionState

	// Identitas pemanggil dilampirkan SEKALI di awal, bukan per Execute:
	// seluruh tool call dalam loop ini milik agen yang sama.
	if spec.agentID != "" {
		ctx = withAgentCaller(ctx, agentCaller{AgentID: spec.agentID, ConvID: spec.taskConvID, Orchestrator: spec.emit})
	}

	for i := 0; ; i++ {
		if err := ctx.Err(); err != nil {
			out.interrupted = true
			break
		}
		// Mailbox dibaca di awal iterasi: pesan yang tiba sebelum worker
		// menyelesaikan iterasi ini masih influential. Ini batas nyata
		// dari mailbox async — pesan sesudahnya akan waited sampai giliran
		// berikutnya.
		if spec.drain != nil {
			msgs = append(msgs, spec.drain(i)...)
		}

		// provider:status (PLAN/01 §5): detak kesehatan LLM diukur dari
		// panggilan nyata — bukan polling terpisah. Interrupt (Stop)
		// tidak dilaporkan sebagai kegagalan provider.
		start := time.Now()
		var (
			result *llm.StreamResult
			err    error
		)
		// Coalescer fragmen stream untuk iterasi ini. Nil saat emitter
		// tidak dipakai (worker) atau thinking dimatikan — method-nya
		// nil-safe, jadi callback di bawah tidak perlu cabang tambahan.
		var (
			deltas   *streamCoalescer
			thoughts *streamCoalescer
		)
		if spec.emit {
			deltas = newStreamCoalescer(chatEmitter(r.emitLive), "chat:delta", spec.convID, spec.msgID, spec.streamInterval)
			if spec.showThoughts {
				thoughts = newStreamCoalescer(chatEmitter(r.emitLive), "chat:thought", spec.convID, spec.msgID, spec.streamInterval)
			}
		}
		flushStream := func() {
			// Urutan: teks dulu, lalu pikiran. Reasoning yang masuk
			// di-flush segera sebelum delta berikutnya ditambahkan, jadi
			// isi buffer thought selalu berasal dari SESUDAH teks yang
			// masih tertahan — membalik urutan ini akan menampilkan
			// pikiran mendahului jawaban yang sudah mengalir.
			deltas.flush()
			thoughts.flush()
		}

		// Lapisan retry luar: provider yang tumbang sesaat tidak boleh
		// mematikan giliran di tengah pekerjaan. Tiap attempt baru
		// meregenerasi jawaban dari awal — chat:reset diberitahu ke UI
		// supaya teks in-flight attempt putus tidak menggandakan.
		var tools []llm.ToolDefinition
		if !spec.textOnly {
			tools = ToolDefinitions(r.turnToolsFiltered(ctx))
		}
		if estimateContextTokens(msgs, tools) > client.InputBudget() {
			if compacted, ok := r.compactLoopContext(
				ctx, client, spec.convID, msgs, baseLen, tools, client.InputBudget(), &inTurnCompaction,
			); ok {
				msgs = compacted
				r.log.Info("agent: context compacted in-turn",
					"conv", spec.convID, "exchanges", inTurnCompaction.count)
				// Beri tahu pembaca bahwa request berikutnya berbeda: hanya
				// metadata (jumlah pertukaran, disposisi, estimasi), bukan isi.
				// Giliran yang dibatalkan tidak melaporkan ringkasan sebagai
				// "terkirim" — event hanya diterbitkan setelah request benar-
				// benar dibentuk, dan di sini ctx masih hidup.
				if spec.emit && r.emit != nil && spec.runID != "" && inTurnCompaction.latest != nil && ctx.Err() == nil {
					r.emitLive("chat:context", chatContextPayload{
						ConvID: spec.convID, RunID: spec.runID,
						ContextUsage: ContextUsage{InTurn: inTurnCompaction.latest},
					})
				}
			} else if i == 0 {
				out.err = errChatInputTooLarge
				break
			} else {
				out.partialReason = "context_limit"
				break
			}
		}
		request := llm.Request{Messages: msgs, Tools: tools}
		onStream := func(e llm.StreamEvent) error {
			switch {
			case e.Type == "delta" && e.Content != "":
				// Pikiran yang tertahan harus tampil SEBELUM jawaban.
				thoughts.flush()
				deltas.add(e.Content)
			case e.Type == "reasoning" && e.Content != "":
				// Teks yang sudah tertahan mendahului pikiran ini —
				// tanpa flush di sini, ambang waktu coalescer bisa
				// memancarkan pikiran sebelum jawaban yang lebih awal.
				deltas.flush()
				// Thinking model: fragmen reasoning dikirim sebagai event
				// terpisah supaya UI bisa menampilkannya sebagai "thoughts",
				// bukan mencampurnya ke jawaban.
				thoughts.add(e.Content)
			case e.Type == "finish":
				flushStream()
			}
			return nil
		}
		if spec.textOnly {
			result, err = client.StreamTextWithRetry(ctx, request, onStream, func(retry llm.TextRetryNotice) {
				if spec.emit && r.emit != nil {
					r.emitLive("chat:retry", retryPayload{
						ConvID: spec.convID, MsgID: spec.msgID,
						Attempt: retry.Attempt, Max: retry.Max,
						RetryAt: retry.RetryAt.UnixMilli(), Error: friendlyTurnError(retry.Cause),
					})
				}
			})
			flushStream()
		} else {
			for outer := 0; ; outer++ {
				result, err = client.StreamChatWithRetry(ctx, request, onStream, func(int, error) {
					// Attempt baru mulai dari nol: buang sisa fragmen attempt
					// yang putus sebelum UI menyusun ulang.
					thoughts.discard()
					deltas.discard()
					if spec.emit {
						r.emitLive("chat:reset", resetPayload{ConvID: spec.convID, MsgID: spec.msgID})
					}
				})
				// Iterasi berakhir (normal, error, atau akan retry): sisa buffer
				// tidak boleh menggantung sampai iterasi berikutnya — dan event
				// tool di bawah harus datang SETELAH teks yang mendahuluinya.
				flushStream()
				if err == nil || !transientLLMErr(err) || ctx.Err() != nil || outer >= streamOuterRetries {
					break
				}
				if spec.emit {
					r.emitLive("chat:retry", retryPayload{
						ConvID: spec.convID, MsgID: spec.msgID,
						Attempt: outer + 1, Max: streamOuterRetries, Error: err.Error(),
					})
				}
				r.log.Warn("agent: stream terputus, mencoba ulang", "conv", spec.convID, "attempt", outer+1, "err", err)
				select {
				case <-ctx.Done():
				case <-time.After(streamOuterBackoff[outer]):
				}
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				out.interrupted = true
				break
			}
			r.emitProviderStatus(false, time.Since(start), err.Error())
			// Stream putus. Client mengembalikan hasil parsial dari percobaan
			// TERAKHIR; isinya dipakai apa adanya, TIDAK digabung dengan delta
			// di sini — delta sudah diputar ulang tiap retry, jadi
			// menjumlahkannya di pemanggil akan menduplikasi teks.
			if result != nil {
				content = result.Content
				turnReasoning = joinTurnThought(turnReasoning, result.Reasoning)
			}
			out.err = err
			break
		}
		r.emitProviderStatus(true, time.Since(start), "")
		content = result.Content
		turnReasoning = joinTurnThought(turnReasoning, result.Reasoning)

		if spec.textOnly && (result.FinishReason == "tool_calls" || len(result.ToolCalls) != 0) {
			out.err = errTextReplyTool
			break
		}
		if result.FinishReason != "tool_calls" || len(result.ToolCalls) == 0 {
			if result.FinishReason == "length" {
				out.partialReason = "output_limit"
			} else if result.FinishReason == "content_filter" || result.FinishReason == "tool_calls" {
				out.partialReason = "partial"
			} else if strings.TrimSpace(content) == "" {
				content = ""
				out.partialReason = "no_progress"
				if len(toolCalls) != 0 {
					out.partialReason = "partial"
				}
			}
			canRecover := out.partialReason == "output_limit" || out.partialReason == "no_progress"
			if canRecover && spec.textOnly {
				if recovered, ok := r.recoverTextReply(ctx, client, spec, msgs, content); ok {
					content = recovered
					out.partialReason = ""
				}
			} else if canRecover && len(toolCalls) == 0 && spec.emit {
				if recovered, ok := r.finishIncompleteDraft(ctx, client, spec, msgs, content); ok {
					content = recovered
					out.partialReason = ""
				}
			}
			out.interrupted = ctx.Err() != nil
			break
		}

		calls := result.ToolCalls
		// Argumen di-parse sekali di muka, sekuensial: catatan tool
		// call, event chat:tool, dan eksekusinya harus memakai hasil
		// parse yang sama.
		args := make([]map[string]any, len(calls))
		argErrs := make([]error, len(calls))
		for i, call := range calls {
			args[i], argErrs[i] = call.Function.Args()
		}
		// LeadText: teks yang model alirkan pada iterasi ini sebelum
		// meminta tool — narasi antar-langkah untuk timeline UI.
		// Hanya call PERTAMA yang membawanya; renderer menampilkan
		// teks sekali di depan grup call iterasi ini.
		lead := result.Content
		for i, call := range calls {
			rec := store.ToolCallRecord{ID: call.ID, Name: call.Function.Name, Args: args[i]}
			if i == 0 {
				rec.LeadText = lead
			}
			toolCalls = append(toolCalls, rec)
			if argErrs[i] == nil && spec.emit {
				// Semua call diumumkan sebelum satu pun dijalankan, supaya
				// UI menunjukkan langkah yang sebenarnya sedang berjalan —
				// bukan cuma yang kebetulan selesai duluan.
				r.emitLive("chat:tool", toolPayload{ConvID: spec.convID, MsgID: spec.msgID, Tool: call.Function.Name, Args: args[i]})
			}
		}

		msgs = append(msgs, llm.Message{
			Role:      llm.RoleAssistant,
			Content:   result.Content,
			ToolCalls: calls,
		})

		// Satu pesan assistant berisi semua call, lalu SATU tool message
		// per call dalam urutan pemanggilan — model mencocokkannya lewat
		// tool_call_id, jadi urutannya harus persis seperti yang dikirim.
		for i, tr := range r.runToolCalls(ctx, spec, calls, args, argErrs) {
			toolResults = append(toolResults, tr)
			if tr.Status == "pending_confirmation" && tr.TaskID != "" {
				out.pendingTasks = append(out.pendingTasks, tr.TaskID)
			}
			msgs = append(msgs, llm.Message{
				Role:       llm.RoleTool,
				ToolCallID: calls[i].ID,
				Content:    toolResultPayload(tr),
			})
		}
	}

	out.content = content
	out.reasoning = turnReasoning
	out.toolCalls = toolCalls
	out.toolResults = toolResults
	return out
}

// finishIncompleteDraft is limited to text generation in Plan mode. The
// recovery request has no tools or dispatch path, and never restarts a run.
func (r *Runtime) finishIncompleteDraft(ctx context.Context, client *llm.Client, spec loopSpec, messages []llm.Message, draft string) (string, bool) {
	if gateway.ModeFor(ctx, r.db, spec.convID) != gateway.ModePlan || programs.BugHuntingEnabledForConv(ctx, r.db, spec.convID) {
		return "", false
	}
	for _, message := range messages {
		if len(message.ToolCalls) > 0 || message.Role == llm.RoleTool || len(message.Images) > 0 {
			return "", false
		}
	}
	recovery := append([]llm.Message(nil), messages...)
	if draft != "" {
		recovery = append(recovery, llm.Message{Role: llm.RoleAssistant, Content: draft})
	}
	recovery = append(recovery, llm.Message{
		Role:    llm.RoleUser,
		Content: "The previous draft ended before delivery. Write one concise, self-contained response to the original request using the information already in this conversation.",
	})
	return r.synthesizeTextDraft(ctx, client, spec, recovery)
}

// joinTurnThought menggabungkan thinking lintas iterasi/percobaan: tiap
// iterasi adalah fase pikir terpisah, jadi dipisah baris kosong — bukan
// direplace seperti content (content iterasi tool-call memang bukan
// jawaban final).
func joinTurnThought(acc, next string) string {
	switch {
	case acc == "":
		return next
	case next == "":
		return acc
	default:
		return acc + "\n\n" + next
	}
}

// runToolCalls menjalankan seluruh tool call satu iterasi dengan
// konkurensi terbatas dan mengembalikan hasil DALAM URUTAN PEMANGGILAN.
//
// Batasnya MaxParallelToolCalls (atau batas Smart Agent), bukan "serb
// bebas": model boleh mengirim banyak call sekaligus, dan menjalankan
// semuanya tanpa batas akan membanjiri gateway, task manager, dan jaringan
// target bersamaan. Call melebihi batas dibagi menjadi gelombang — tidak
// ada yang dibuang, jadi tidak ada pekerjaan model yang hilang.
func (r *Runtime) runToolCalls(ctx context.Context, spec loopSpec, calls []llm.ToolCall, args []map[string]any, argErrs []error) []store.ToolResultRecord {
	limit := spec.parallelToolCalls
	if limit <= 0 {
		limit = MaxParallelToolCalls
	}
	out := make([]store.ToolResultRecord, len(calls))
	for start := 0; start < len(calls); start += limit {
		end := start + limit
		if end > len(calls) {
			end = len(calls)
		}
		var wg sync.WaitGroup
		for i := start; i < end; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				// Tulis ke indeks sendiri: hasil tetap dikembalikan
				// dalam urutan model mengirim, bukan urutan selesai.
				out[i] = r.executeToolCall(ctx, spec, calls[i], args[i], argErrs[i])
			}(i)
		}
		wg.Wait()
	}
	return out
}

// executeToolCall menjalankan satu tool call dan merakit hasil untuk
// model. Tidak menyentuh msgs/toolCalls/toolResults — itu milik goroutine
// loop dan hanya boleh ditulis setelah seluruh gelombang selesai.
func (r *Runtime) executeToolCall(ctx context.Context, spec loopSpec, call llm.ToolCall, args map[string]any, argErr error) store.ToolResultRecord {
	tr := store.ToolResultRecord{ID: call.ID}
	if argErr != nil {
		return r.rejectTool(call.ID, "argumen tool tidak valid JSON", spec.convID, spec.msgID, call.Function.Name, nil)
	}
	if trk := runTrackerFromContext(ctx); trk != nil {
		trk.beginCall()
		defer trk.endCall()
	}
	if spec.toolHook != nil {
		spec.toolHook(call.Function.Name, args)
	}
	res := r.gw.Execute(ctx, call.Function.Name, args, spec.taskConvID, spec.attachments)
	tr.Status = res.Status
	tr.TaskID = res.TaskID
	tr.Error = res.Error
	switch {
	case res.Status == "pending_confirmation" && !spec.emit:
		// Worker tidak bisa meminta persetujuan user — persetujuan itu
		// tidak akan pernah datang untuknya, dan menunggu akan memegang
		// slot worker sampai auto-deny. Perlakukan sebagai tidak tersedia.
		note := "This high-risk call was parked for user approval in the UI; a worker " +
			"cannot obtain that approval. Treat it as unavailable: do not wait and do " +
			"not repeat it — continue with the objective and mention this action was not executed."
		tr.Summary = marshalJSON(map[string]any{
			"tool":  call.Function.Name,
			"task":  res.TaskID,
			"state": "pending_confirmation",
			"note":  note,
		})
	case res.Status == "pending_confirmation":
		// Orchestrator: TUNGGU keputusan user DI DALAM giliran (desain
		// approval yang mulus). Baris tool di timeline adalah "tanya"-nya
		// — ber-status pending dengan tombol Allow/Deny inline — jadi
		// model tidak perlu menulis kalimat "menunggu persetujuan" yang
		// pasti basi begitu user memutuskan. Setelah keputusan: approve →
		// task jalan → hasil nyata balik sebagai tool result biasa dan
		// giliran LANJUT; deny → result rejected, model menyesuaikan.
		tr = r.awaitGateDecision(ctx, spec, call, args, res, tr)
	case res.TaskID != "":
		// Tunggu task terminal → summary (UI melihat progres
		// langsung dari task manager, tidak lewat LLM).
		summary, arts, waitErr := r.gw.TaskSummary(ctx, res.TaskID)
		if waitErr == nil {
			tr.Summary = marshalJSON(summary)
			tr.Artifacts = arts
			if spec.emit {
				r.emitLive("chat:tool", toolPayload{ConvID: spec.convID, MsgID: spec.msgID, Tool: call.Function.Name, Args: args, TaskID: res.TaskID, Status: summary.Status})
			}
		} else {
			tr.Error = "menunggu task: " + waitErr.Error()
		}
	case res.Summary != nil:
		tr.Summary = marshalJSON(res.Summary)
		tr.Artifacts = artifactsFromRefs(res.Artifacts)
		if spec.emit {
			// Utility sinkron juga wajib menutup baris timeline-nya —
			// tanpa event ini baris "Running…" tidak pernah selesai.
			r.emitLive("chat:tool", toolPayload{ConvID: spec.convID, MsgID: spec.msgID,
				Tool: call.Function.Name, Args: args, Status: res.Summary.Status})
		}
	}
	return tr
}

// gateDecisionPollInterval jeda antar pengecekan status gate. Polling,
// bukan channel: taskmgr tidak punya jalan push ke agent (arah
// dependensinya sengaja terbalik) dan TaskSummary memakai pola yang
// sama. Bound-nya ApprovalTimeout (auto-deny) dan ctx (tombol Stop).
const gateDecisionPollInterval = 250 * time.Millisecond

// awaitGateDecision menunggu keputusan user atas satu call ber-gate
// DI DALAM giliran, lalu merakit tool result sesuai keputusan:
//
//	approved → task dijalankan taskmgr, hasilnya diambil lewat
//	           TaskSummary (task sudah non-pending, jadi tinggal
//	           menunggu terminal) dan model melanjutkan dengan hasil
//	           nyata — bukan simulasi "menunggu persetujuan".
//	denied / timeout / canceled → result rejected dengan pesan yang
//	           melarang retry; model menyesuaikan jalannya.
//
// Saat menunggu, ctx (tombol Stop) tetap dihormati: giliran dihentikan
// dan task DIBIARKAN pending di inbox — user masih bisa menyetujuinya
// nanti, dan ResumeAfterGate yang menyambut keputusan itu.
func (r *Runtime) awaitGateDecision(ctx context.Context, spec loopSpec, call llm.ToolCall, args map[string]any, res gateway.Result, tr store.ToolResultRecord) store.ToolResultRecord {
	trk := runTrackerFromContext(ctx)
	blocked := false
	if trk != nil {
		trk.beginBlocked()
		blocked = true
	}
	endBlocked := func() {
		if blocked {
			blocked = false
			trk.endBlocked()
		}
	}
	defer endBlocked()
	// Baris timeline langsung tahu task-nya: tampil sebagai gate
	// pending (Allow/Deny inline), lalu status berikutnya mengalir
	// lewat taskStore join tanpa event tambahan.
	if spec.emit {
		r.emitLive("chat:tool", toolPayload{ConvID: spec.convID, MsgID: spec.msgID,
			Tool: call.Function.Name, Args: args, TaskID: res.TaskID, Status: "pending_confirmation"})
	}

	var status string
	for {
		if ctx.Err() != nil {
			// Stop/timeout giliran: jangan memutuskan apa-apa atas
			// nama user. Task tetap pending di inbox.
			endBlocked()
			return tr
		}
		st, ok := r.gw.TaskStatus(res.TaskID)
		if !ok {
			// Task menghilang dari memori (restart) — tidak ada yang
			// bisa ditunggu; laporkan sebagai error yang jujur.
			endBlocked()
			tr.Error = "gate task hilang dari task manager (app restart?) — ulangi call jika masih diperlukan"
			return tr
		}
		if st != "pending_confirmation" {
			status = st
			break
		}
		select {
		case <-ctx.Done():
			endBlocked()
			return tr
		case <-time.After(gateDecisionPollInterval):
		}
	}

	// Decision arrived: this call is no longer blocked on the gate. Approved
	// tasks now execute via TaskSummary below, which keeps the Run executing
	// while independent task progress is possible.
	endBlocked()

	if status == string(taskmgr.StatusCanceled) {
		// Deny / approval_timeout / cancel — semuanya "tidak jalan".
		tr.Status = "rejected"
		tr.Error = "the user did not approve this call (denied or canceled) — do not retry it; " +
			"continue the job another way or ask the user how to proceed"
		if spec.emit {
			r.emitLive("chat:tool", toolPayload{ConvID: spec.convID, MsgID: spec.msgID,
				Tool: call.Function.Name, Args: args, TaskID: res.TaskID, Status: "rejected"})
		}
		return tr
	}

	// Approved: task sudah masuk antrean/berjalan — tinggal menunggu
	// terminal seperti task scanner biasa.
	summary, arts, waitErr := r.gw.TaskSummary(ctx, res.TaskID)
	if waitErr != nil {
		tr.Error = "menunggu task: " + waitErr.Error()
		return tr
	}
	tr.Status = "ok"
	tr.Summary = marshalJSON(summary)
	tr.Artifacts = arts
	if spec.emit {
		r.emitLive("chat:tool", toolPayload{ConvID: spec.convID, MsgID: spec.msgID,
			Tool: call.Function.Name, Args: args, TaskID: res.TaskID, Status: summary.Status})
	}
	return tr
}

// Worker mendapat operasi yang SAMA supaya cap kedalaman benar-benar bisa
// diuji (bukan sekadar aturan yang tak pernah dijalankan). Yang membatasi
// jumlah adalah MaxConcurrentWorkers/MaxAgentDepth, bukan disembunyikan
// daftar tool — model harus bisa melihat risikonya.
//
// turnTools mengembalikan daftar tool untuk giliran ini: tool fixed,
// operasi multi-agent, dan tool MCP (PLAN/12 §3).
// mcpSource adalah sumber tool MCP untuk giliran ini. Disimpan
// sebagai pointer di balik mutex, bukan variabel biasa: penyetelan
// terjadi di goroutine startup bridge sementara turnTools dipanggil
// dari goroutine giliran, dan -race akan menandainya sebagai data
// race kalau keduanya tidak disinkronkan.
var (
	mcpMu     sync.RWMutex
	mcpSource ToolsSource
)

// ToolsSource adalah bentuk minimal dari gateway.MCPProvider yang
// dibutuhkan loop: daftar tool yang boleh dipanggil model. Agent
// hanya butuh daftar, bukan Invoke — Invoke发生时 dipanggil gateway,
// di choke point yang sama dengan tool biasa.
type ToolsSource interface {
	Tools() []*registry.Tool
}

// SetMCPTools memasang sumber tool MCP. Dipanggil sekali dari main
// saat Manager MCP dibuat. Provider boleh nil (MCP tidak dikonfigurasi).
func SetMCPTools(src ToolsSource) {
	mcpMu.Lock()
	defer mcpMu.Unlock()
	mcpSource = src
}

// mcpTools mengembalikan salinan daftar tool MCP saat ini. Salinan
// supaya append di turnTools tidak menulis ke slice milik Manager.
func mcpTools() []*registry.Tool {
	mcpMu.RLock()
	defer mcpMu.RUnlock()
	if mcpSource == nil {
		return nil
	}
	return append([]*registry.Tool(nil), mcpSource.Tools()...)
}

func turnTools() []*registry.Tool {
	tools := registry.All()
	tools = append(tools, AgentOpTools()...)
	// Sumber ketiga: tool MCP. Manager hanya mengembalikan cache
	// (hasil tools/list terakhir), jadi menyambungkannya di sini tidak
	// menjalankan server — proses baru hidup saat tool-nya dipanggil.
	tools = append(tools, mcpTools()...)
	return tools
}
