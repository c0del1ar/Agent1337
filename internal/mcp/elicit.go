package mcp

// Elicitation (spesifikasi MCP 2025-06-18): DI TENGAH tools/call,
// server dapat menanyakan sesuatu ke user — form kecil berskema.
// Client handler kami menampilkannya ke chat (event mcp:elicit),
// MEMBLOKIR call sampai user menjawab (channel), lalu mengembalikan
// accept/decline + content ke server. Watchdog timeout call dijeda
// selama form menunggu — waktu manusia bukan kegagalan jaringan.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/oklog/ulid/v2"
)

// Emitter mengirim event ke UI — bentuk identik dengan agent.Emitter
// dan taskmgr.EventSink; dipenuhi bridge wails.
type Emitter interface {
	Emit(event string, payload any)
}

// ElicitPayload → event mcp:elicit: form yang harus dijawab user.
type ElicitPayload struct {
	ID      string          `json:"id"`
	Server  string          `json:"server"`
	Tool    string          `json:"tool,omitempty"`
	ConvID  string          `json:"convId,omitempty"`
	Message string          `json:"message"`
	Schema  json.RawMessage `json:"schema,omitempty"`
}

// elicitClosedPayload → event mcp:elicit_closed: form ditutup tanpa
// jawaban (call timeout/stop) — UI membersihkan kartunya.
type elicitClosedPayload struct {
	ID     string `json:"id"`
	ConvID string `json:"convId,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// pendingElicit satu form yang sedang menunggu jawaban user.
// answered di-CAS di ElicitResponse supaya hanya jawaban pertama yang
// berlaku — setelah handler membaca channel, kirim kedua akan muat
// lagi di buffer dan menipu.
type pendingElicit struct {
	prompt   ElicitPayload
	respond  chan *mcp.ElicitResult
	mu       sync.Mutex
	answered bool
}

// SetEmitter memasang pengirim event elicitation (dipanggil dari
// startup app dengan wails sink).
func (m *Manager) SetEmitter(e Emitter) {
	m.mu.Lock()
	m.emit = e
	m.mu.Unlock()
}

// elicitHandlerFor membangun ElicitationHandler untuk sesi satu
// server. Identitas percakapan dibaca dari slot per-call (call
// diserialisasi per server), jadi handler yang sama jalan untuk
// orchestrator maupun worker — form selalu ditampilkan ke user di
// percakapan akarnya.
func (m *Manager) elicitHandlerFor(s *server) func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
	return func(ctx context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		// Jeda watchdog timeout call: menunggu manusia bukan hang.
		if w := s.watchdog.Load(); w != nil {
			w.timer.Stop()
		}
		defer func() {
			if w := s.watchdog.Load(); w != nil {
				w.timer.Reset(w.timeout)
			}
		}()

		var convID string
		if p := s.elicitConv.Load(); p != nil {
			convID = *p
		}

		schemaRaw, _ := json.Marshal(req.Params.RequestedSchema)
		id := "e_" + ulid.Make().String()
		tool := ""
		if t := s.elicitTool.Load(); t != nil {
			tool = *t
		}
		p := &pendingElicit{
			prompt: ElicitPayload{ID: id, Server: s.cfg.Name, Tool: tool, ConvID: convID,
				Message: req.Params.Message, Schema: schemaRaw},
			respond: make(chan *mcp.ElicitResult, 1),
		}
		m.mu.Lock()
		if m.elicitPending == nil {
			m.elicitPending = map[string]*pendingElicit{}
		}
		m.elicitPending[id] = p
		emit := m.emit
		m.mu.Unlock()
		reason := "call berakhir"
		defer func() {
			m.mu.Lock()
			delete(m.elicitPending, id)
			m.mu.Unlock()
			if emit != nil {
				emit.Emit("mcp:elicit_closed", elicitClosedPayload{ID: id, ConvID: convID, Reason: reason})
			}
		}()
		if emit != nil {
			emit.Emit("mcp:elicit", p.prompt)
		}

		select {
		case res := <-p.respond:
			reason = "answered"
			return res, nil
		case <-ctx.Done():
			return &mcp.ElicitResult{Action: "cancel"}, nil
		}
	}
}

// PendingElicitations mirrors open form events, without submitted answers.
func (m *Manager) PendingElicitations() []ElicitPayload {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ElicitPayload, 0, len(m.elicitPending))
	for _, p := range m.elicitPending {
		p.mu.Lock()
		if !p.answered {
			out = append(out, p.prompt)
		}
		p.mu.Unlock()
	}
	return out
}

// ElicitRespond menyampaikan jawaban user atas satu form. Dipanggil
// binding UI — hanya jawaban PERTAMA yang berlaku; jawaban kedua
// ditolak agar tidak membingungkan server.
func (m *Manager) ElicitRespond(id, action string, content map[string]any) error {
	m.mu.Lock()
	p, ok := m.elicitPending[id]
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("elicitation %q tidak ditemukan (sudah dijawab atau call berakhir)", id)
	}
	action = strings.ToLower(strings.TrimSpace(action))
	switch action {
	case "accept", "decline", "cancel":
	default:
		return fmt.Errorf("action %q tidak dikenal (accept|decline|cancel)", action)
	}
	p.mu.Lock()
	if p.answered {
		p.mu.Unlock()
		return fmt.Errorf("elicitation %q sudah dijawab", id)
	}
	p.answered = true
	p.mu.Unlock()
	p.respond <- &mcp.ElicitResult{Action: action, Content: content}
	return nil
}
