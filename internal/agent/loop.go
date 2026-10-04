package agent

import (
	"agent1337/internal/llm"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"context"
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
	content     string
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
		content     string
		toolCalls   []store.ToolCallRecord
		toolResults []store.ToolResultRecord
		final       bool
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
			Tools:    ToolDefinitions(turnTools()),
		}, func(e llm.StreamEvent) error {
			if e.Type == "delta" && e.Content != "" && spec.emit {
				r.emit.Emit("chat:delta", deltaPayload{ConvID: spec.convID, MsgID: spec.msgID, Delta: e.Content})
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
			}
			out.err = err
			break
		}
		r.emitProviderStatus(true, time.Since(start), "")
		content = result.Content

		if result.FinishReason != "tool_calls" || len(result.ToolCalls) == 0 {
			final = true
			break // jawaban final
		}

		// Eksekusi berurutan; MVP maks 1 call per langkah — kalau model
		// mengirim lebih, sisanya dijawab dengan pesan error ringan.
		call := result.ToolCalls[0]
		args, argErr := call.Function.Args()
		record := store.ToolCallRecord{ID: call.ID, Name: call.Function.Name, Args: args}
		toolCalls = append(toolCalls, record)
		msgs = append(msgs, llm.Message{
			Role:      llm.RoleAssistant,
			Content:   result.Content,
			ToolCalls: []llm.ToolCall{call},
		})

		tr := store.ToolResultRecord{ID: call.ID}
		if argErr != nil {
			tr = r.rejectTool(call.ID, "argumen tool tidak valid JSON", spec.convID, spec.msgID, call.Function.Name, nil)
		} else {
			if spec.toolHook != nil {
				spec.toolHook(call.Function.Name, args)
			}
			if spec.emit {
				r.emit.Emit("chat:tool", toolPayload{ConvID: spec.convID, MsgID: spec.msgID, Tool: call.Function.Name, Args: args})
			}
			res := r.gw.Execute(ctx, call.Function.Name, args, spec.taskConvID, spec.attachments)
			tr.ID = call.ID
			tr.Status = res.Status
			tr.TaskID = res.TaskID
			tr.Error = res.Error
			switch {
			case res.Status == "pending_confirmation":
				// JANGAN panggil TaskSummary di sini: ia menunggu task
				// terminal, sedangkan task ini menunggu keputusan user
				// (bisa 5 menit). Menunggu akan membekukan giliran ini.
				//
				// Untuk worker yang tidak bisa bertanya ke user, catatannya
				// dibuat lebih tegas: ia tidak akan pernah disetujui.
				note := "Menunggu persetujuan user di UI. Jangan mengulang perintah ini; " +
					"task yang sama akan berjalan otomatis setelah disetujui."
				if !spec.emit {
					note = "Perintah ini berisiko tinggi dan diparkir untuk persetujuan user di UI. " +
						"Kamu tidak bisa meminta persetujuan itu, jadi JANGAN menunggu atau mengulang: " +
						"lanjutkan dengan objective lain dan sebutkan perintah ini belum dijalankan."
				}
				tr.Summary = marshalJSON(map[string]any{
					"tool":  call.Function.Name,
					"task":  res.TaskID,
					"state": "pending_confirmation",
					"note":  note,
				})
			case res.TaskID != "":
				// Tunggu task terminal → summary (UI melihat progres
				// langsung dari task manager, tidak lewat LLM).
				summary, arts, waitErr := r.gw.TaskSummary(ctx, res.TaskID)
				if waitErr == nil {
					tr.Summary = marshalJSON(summary)
					tr.Artifacts = arts
					if spec.emit {
						r.emit.Emit("chat:tool", toolPayload{ConvID: spec.convID, MsgID: spec.msgID, Tool: call.Function.Name, TaskID: res.TaskID, Status: summary.Status})
					}
				} else {
					tr.Error = "menunggu task: " + waitErr.Error()
				}
			case res.Summary != nil:
				tr.Summary = marshalJSON(res.Summary)
				tr.Artifacts = artifactsFromRefs(res.Artifacts)
			}
		}
		toolResults = append(toolResults, tr)
		msgs = append(msgs, llm.Message{
			Role:       llm.RoleTool,
			ToolCallID: call.ID,
			Content:    toolResultPayload(tr),
		})

		if len(result.ToolCalls) > 1 {
			msgs = append(msgs, llm.Message{
				Role:    llm.RoleUser,
				Content: "Only one tool call per turn is supported; extra tool calls were ignored. Continue with the first tool's result.",
			})
		}
	}

	out.content = content
	out.toolCalls = toolCalls
	out.toolResults = toolResults
	out.capped = !final && out.err == nil && !out.interrupted
	return out
}

// turnTools mengembalikan daftar tool untuk giliran ini: tool fixed plus
// operasi multi-agent.
//
// Worker mendapat operasi yang SAMA supaya cap kedalaman benar-benar bisa
// diuji (bukan sekadar aturan yang tak pernah dijalankan). Yang membatasi
// jumlah adalah MaxConcurrentWorkers/MaxAgentDepth, bukan disembunyikan
// daftar tool — model harus bisa melihat risikonya.
func turnTools() []*registry.Tool {
	tools := registry.All()
	return append(tools, AgentOpTools()...)
}
