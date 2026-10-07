package agent

import (
	"agent1337/internal/llm"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"context"
	"sync"
	"time"
)

// loopSpec mendeskrips satu giliran agent: pesan, provider, dan tempat
// hasil disimpan.
//
// loopOutcome sengaja dipisah dari loopSpec supaya orchestrator dan worker
// memakai loop yang PERSIS sama. Saat dulu keduanya akan ditulis dua kali
// dan GuaranteedMd berjalur — worker jadi lupa soal iteration cap, atau
// lupa tidak memanggil TaskSummary untuk pending_confirmation, dan bug
// seperti itu hanya muncul di jalur worker yang lebih jarang diuji.
type loopSpec struct {
	msgs   []llm.Message
	client *llm.Client

	// convID: tempat pesan orkestrator/worker disimpan (worker punya
	// conversation sendiri).
	convID string
	// msgID hanya untuk event emit; worker mengosongkannya karena tidak
	// memancarkan event chat.
	msgID string
	// taskConvID: conversation_id yang ditempelkan ke task. Worker memakai
	// conversation INDUK di sini supaya hasil worker tetap muncul di report
	// dan matriks ATT&CK milik user — itu justru alasan worker berguna.
	// Kalau worker memakai conversation-nya sendiri, hasil pindainya lenyap dari
	// report dan produk kehilangan seluruh nilainya.
	taskConvID  string
	attachments []store.Attachment

	// maxIter default ke MaxIterations bila 0.
	maxIter int
	// agentID: baris agen yang menjalankan loop ini (orchestrator turn atau
	// worker). Kalau terisi, ctx setiap tool call dilampiri identitas ini
	// (caller.go) supaya operasi multi-agent tahu SIAPA yang memanggil —
	// worker yang spawn menjadi parent anaknya, bukan orchestrator.
	agentID string
	// emit false untuk worker: event chat milik giliran user, bukan
	// worker, dan mencampurkannya akan merusak UI.
	emit bool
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
	interrupted bool
	// capped true kalau loop berhenti karena iteration cap tercapai
	// padahal model masih meminta tool call (PLAN/02 §8: berhenti +
	// tawarkan lanjut). Berbeda dari interrupted: ini bukan kegagalan,
	// tapi batas desain — pemanggil melaporkannya sebagai
	// iteration_cap, bukan complete/error.
	capped bool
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

// runAgentLoop menjalankan loop tool-calling sampai model menjawab final atau
// kena iteration cap.
func (r *Runtime) runAgentLoop(ctx context.Context, spec loopSpec) loopOutcome {
	var out loopOutcome
	maxIter := spec.maxIter
	if maxIter <= 0 {
		maxIter = MaxIterations
	}
	client := spec.client
	if client == nil {
		c, err := r.client(ctx)
		if err != nil {
			out.err = err
			return out
		}
		client = c
	}

	var (
		content       string
		turnReasoning string
		toolCalls     []store.ToolCallRecord
		toolResults   []store.ToolResultRecord
		final         bool
	)
	msgs := spec.msgs

	// Identitas pemanggil dilampirkan SEKALI di awal, bukan per Execute:
	// seluruh tool call dalam loop ini milik agen yang sama.
	if spec.agentID != "" {
		ctx = withAgentCaller(ctx, agentCaller{AgentID: spec.agentID, ConvID: spec.taskConvID})
	}

	for i := 0; i < maxIter; i++ {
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
		result, err := client.StreamChat(ctx, llm.Request{
			Model:    "", // client cfg
			Messages: msgs,
			Tools:    ToolDefinitions(r.turnToolsFiltered(ctx)),
		}, func(e llm.StreamEvent) error {
			switch {
			case e.Type == "delta" && e.Content != "" && spec.emit:
				r.emit.Emit("chat:delta", deltaPayload{ConvID: spec.convID, MsgID: spec.msgID, Delta: e.Content})
			case e.Type == "reasoning" && e.Content != "" && spec.emit:
				// Thinking model: fragmen reasoning dikirim sebagai event
				// terpisah supaya UI bisa menampilkannya sebagai "thoughts",
				// bukan mencampurnya ke jawaban.
				r.emit.Emit("chat:thought", thoughtPayload{ConvID: spec.convID, MsgID: spec.msgID, Delta: e.Content})
			}
			return nil
		})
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

		if result.FinishReason != "tool_calls" || len(result.ToolCalls) == 0 {
			final = true
			break // jawaban final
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
				r.emit.Emit("chat:tool", toolPayload{ConvID: spec.convID, MsgID: spec.msgID, Tool: call.Function.Name, Args: args[i]})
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
	out.capped = !final && out.err == nil && !out.interrupted
	return out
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
// Batasnya MaxParallelToolCalls, bukan "serb bebas": model boleh mengirim
// banyak call sekaligus, dan menjalankan semuanya tanpa batas akan
// membanjiri gateway, task manager, dan jaringan target bersamaan.
// Call melebihi batas dibagi menjadi gelombang — tidak ada yang dibuang,
// jadi tidak ada pekerjaan model yang hilang.
func (r *Runtime) runToolCalls(ctx context.Context, spec loopSpec, calls []llm.ToolCall, args []map[string]any, argErrs []error) []store.ToolResultRecord {
	out := make([]store.ToolResultRecord, len(calls))
	for start := 0; start < len(calls); start += MaxParallelToolCalls {
		end := start + MaxParallelToolCalls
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
	if spec.toolHook != nil {
		spec.toolHook(call.Function.Name, args)
	}
	res := r.gw.Execute(ctx, call.Function.Name, args, spec.taskConvID, spec.attachments)
	tr.Status = res.Status
	tr.TaskID = res.TaskID
	tr.Error = res.Error
	switch {
	case res.Status == "pending_confirmation":
		// JANGAN panggil TaskSummary di sini: ia menunggu task
		// terminal, sedangkan task ini menunggu keputusan user
		// (bisa 5 menit). Menunggu akan membekukan giliran ini.
		//
		// Note-nya BAHASA PROTOKOL, bukan basa-basi: dulu model sering
		// membaca status non-ok ini sebagai rejection (rule "rejections
		// are final") lalu menutup giliran sebagai gagal/selesai. Kini
		// system prompt rule 11 mendefinisikan protokolnya dan note di
		// bawah menegaskan langkah yang diharapkan.
		note := "This call is PARKED pending user approval in the UI (task " + res.TaskID + "). " +
			"It is NOT rejected and NOT failed. End your turn now with one short sentence " +
			"telling the user you are waiting for their approval. Once they decide, the " +
			"outcome arrives as a GATE RESOLUTION message and you continue the job. " +
			"Do not repeat or re-request this call, and do not apologize."
		if !spec.emit {
			// Worker tidak bisa bertanya ke user: persetujuan itu tidak
			// akan pernah datang untuknya.
			note = "This high-risk call was parked for user approval in the UI; a worker " +
				"cannot obtain that approval. Treat it as unavailable: do not wait and do " +
				"not repeat it — continue with the objective and mention this action was not executed."
		}
		tr.Summary = marshalJSON(map[string]any{
			"tool":  call.Function.Name,
			"task":  res.TaskID,
			"state": "pending_confirmation",
			"note":  note,
		})
		if spec.emit {
			// Baris timeline ikut tahu task-nya: setelah approve, status
			// running/completed mengalir lewat taskStore tanpa event baru.
			r.emit.Emit("chat:tool", toolPayload{ConvID: spec.convID, MsgID: spec.msgID,
				Tool: call.Function.Name, Args: args, TaskID: res.TaskID, Status: "pending_confirmation"})
		}
	case res.TaskID != "":
		// Tunggu task terminal → summary (UI melihat progres
		// langsung dari task manager, tidak lewat LLM).
		summary, arts, waitErr := r.gw.TaskSummary(ctx, res.TaskID)
		if waitErr == nil {
			tr.Summary = marshalJSON(summary)
			tr.Artifacts = arts
			if spec.emit {
				r.emit.Emit("chat:tool", toolPayload{ConvID: spec.convID, MsgID: spec.msgID, Tool: call.Function.Name, Args: args, TaskID: res.TaskID, Status: summary.Status})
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
			r.emit.Emit("chat:tool", toolPayload{ConvID: spec.convID, MsgID: spec.msgID,
				Tool: call.Function.Name, Args: args, Status: res.Summary.Status})
		}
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
