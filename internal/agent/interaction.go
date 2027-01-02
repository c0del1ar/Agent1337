package agent

// Harness interaktif (implementasi gateway.Interaction):
//
//   TodoList/TodoSave — daftar kerja per percakapan, dipersist di tabel
//   settings dengan key "todo.<convID>". Sengaja bukan tabel baru: isinya
//   satu dokumen kecil yang selalu ditulis utuh (bukan query per item),
//   dan ikut terhapus bersama percakapan.
//
//   AskUser — pertanyaan terstruktur yang MEMBLOKIR giliran. Mekanismenya
//   sengaja meniru elicitation MCP: event ke UI, tunggu channel, lalu
//   jawaban kembali sebagai tool result biasa. Bedanya, pertanyaan di sini
//   berasal dari model (bukan server MCP), jadi bentuknya pilihan + teks
//   bebas, bukan JSON Schema.
//
// Keduanya hidup di Runtime karena hanya runtime yang punya emitter dan
// siklus hidup giliran. Gateway hanya melihat interface-nya.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// settingTodoPrefix awalan key settings untuk daftar kerja percakapan.
const settingTodoPrefix = "todo."

// askUserTimeout batas menunggu jawaban user. Var (bukan const) supaya
// test tidak menunggu menit. Lebih panjang dari ApprovalTimeout: gate
// menyangkut satu perintah berisiko, sedangkan pertanyaan bisa muncul di
// tengah pekerjaan panjang dan user mungkin sedang membaca konteksnya.
var askUserTimeout = 10 * time.Minute

// AskUserPayload → event chat:ask: pertanyaan yang harus dijawab user.
type AskUserPayload struct {
	ID          string               `json:"id"`
	ConvID      string               `json:"convId"`
	Question    string               `json:"question"`
	Header      string               `json:"header"`
	Options     []registry.AskOption `json:"options"`
	MultiSelect bool                 `json:"multiSelect"`
}

// askClosedPayload → event chat:ask_closed: kartu pertanyaan ditutup
// (dijawab, dibatalkan, atau giliran berhenti).
type askClosedPayload struct {
	ID     string `json:"id"`
	ConvID string `json:"convId"`
	Reason string `json:"reason,omitempty"`
}

// pendingAsk satu pertanyaan yang menunggu jawaban user. answered di-CAS
// supaya jawaban kedua tidak menimpa yang pertama (pola sama dengan
// elicitation MCP).
type pendingAsk struct {
	prompt   AskUserPayload
	respond  chan registry.AskResult
	mu       sync.Mutex
	answered bool
}

// askRegistry mengembalikan peta pertanyaan menggantung beserta mutex-nya.
// Ditaruh di Runtime (bukan global) supaya test paralel tidak saling
// melihat.
func (r *Runtime) askRegistry() (map[string]*pendingAsk, *sync.Mutex) {
	r.askMu.Lock()
	defer r.askMu.Unlock()
	if r.pendingAsks == nil {
		r.pendingAsks = map[string]*pendingAsk{}
	}
	return r.pendingAsks, &r.askMu
}

// TodoList membaca daftar kerja percakapan.
func (r *Runtime) TodoList(convID string) ([]registry.TodoItem, error) {
	return readTodoList(context.Background(), r.db, convID)
}

func readTodoList(ctx context.Context, db *store.DB, convID string) ([]registry.TodoItem, error) {
	if convID == "" {
		return nil, nil
	}
	raw, ok, err := db.GetSetting(ctx, settingTodoPrefix+convID)
	if err != nil || !ok {
		return nil, err
	}
	var list []registry.TodoItem
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		// Nilai rusak bukan alasan menggagalkan giliran: anggap kosong.
		return nil, nil
	}
	return list, nil
}

// TodoSave mengganti seluruh daftar kerja percakapan.
func (r *Runtime) TodoSave(convID string, items []registry.TodoItem) error {
	if convID == "" {
		return errors.New("todo_write membutuhkan percakapan")
	}
	// Daftar kosong = hapus key, bukan menyimpan "[]": percakapan yang
	// rencananya sudah selesai tidak perlu menyisakan baris.
	if len(items) == 0 {
		return r.db.DeleteSetting(context.Background(), settingTodoPrefix+convID)
	}
	b, err := json.Marshal(items)
	if err != nil {
		return err
	}
	return r.db.SetSetting(context.Background(), settingTodoPrefix+convID, string(b))
}

// AskUser menampilkan pertanyaan ke user dan menunggu jawabannya.
//
// Hanya ORCHESTRATOR yang boleh bertanya: worker berjalan tanpa giliran
// user sendiri (emit=false) dan menahan slot worker selama menunggu
// manusia. Worker yang butuh keputusan harus melaporkannya ke induk,
// yang lalu bertanya dengan konteks penuh.
func (r *Runtime) AskUser(ctx context.Context, req registry.AskRequest) (registry.AskResult, error) {
	if req.ConvID == "" {
		return registry.AskResult{}, errors.New("ask_user membutuhkan percakapan")
	}
	if !r.isOrchestratorCall(ctx) {
		return registry.AskResult{}, errors.New(
			"sub-agent tidak bisa bertanya langsung ke user — laporkan pertanyaan ini " +
				"ke induk lewat hasil akhir, induk yang akan menanyakannya")
	}
	if r.emit == nil {
		return registry.AskResult{}, errors.New("ask_user tidak tersedia: emitter UI tidak terpasang")
	}

	id := "q_" + ulid.Make().String()
	p := &pendingAsk{
		prompt: AskUserPayload{
			ID: id, ConvID: req.ConvID, Question: req.Question, Header: req.Header,
			Options: req.Options, MultiSelect: req.MultiSelect,
		},
		respond: make(chan registry.AskResult, 1),
	}
	asks, mu := r.askRegistry()
	mu.Lock()
	asks[id] = p
	mu.Unlock()
	var reason string
	defer func() {
		// A snapshot taken after the close event must never restore this prompt.
		mu.Lock()
		delete(asks, id)
		mu.Unlock()
		r.emit.Emit("chat:ask_closed", askClosedPayload{ID: id, ConvID: req.ConvID, Reason: reason})
	}()
	r.emit.Emit("chat:ask", p.prompt)

	timer := time.NewTimer(askUserTimeout)
	defer timer.Stop()

	select {
	case res := <-p.respond:
		reason = "answered"
		return res, nil
	case <-timer.C:
		reason = "timeout"
		return registry.AskResult{TimedOut: true}, nil
	case <-ctx.Done():
		// Giliran dihentikan (Stop): kartu ditutup, jawaban tidak pernah
		// datang. Bukan error tool — giliran sendiri sudah dibatalkan.
		reason = "turn stopped"
		return registry.AskResult{}, errors.New("ask_user dibatalkan: giliran dihentikan")
	}
}

// PendingAsks returns only the questions still waiting for a decision.
// Answer contents never cross the snapshot boundary.
func (r *Runtime) PendingAsks() []AskUserPayload {
	r.askMu.Lock()
	defer r.askMu.Unlock()
	out := make([]AskUserPayload, 0, len(r.pendingAsks))
	for _, p := range r.pendingAsks {
		p.mu.Lock()
		if !p.answered {
			out = append(out, p.prompt)
		}
		p.mu.Unlock()
	}
	return out
}

// AskRespond menyampaikan jawaban user. Dipanggil binding UI; hanya
// jawaban PERTAMA yang berlaku.
func (r *Runtime) AskRespond(id string, answers []string, declined bool) error {
	asks, mu := r.askRegistry()
	mu.Lock()
	p, ok := asks[id]
	mu.Unlock()
	if !ok {
		return fmt.Errorf("pertanyaan %q tidak ditemukan (sudah dijawab atau giliran berakhir)", id)
	}
	p.mu.Lock()
	if p.answered {
		p.mu.Unlock()
		return fmt.Errorf("pertanyaan %q sudah dijawab", id)
	}
	p.answered = true
	p.mu.Unlock()
	p.respond <- registry.AskResult{Answers: answers, Declined: declined}
	return nil
}

// isOrchestratorCall melaporkan apakah pemanggil adalah orchestrator
// giliran (atau pemanggil langsung tanpa identitas, mis. dev mode).
func (r *Runtime) isOrchestratorCall(ctx context.Context) bool {
	c, ok := callerFromCtx(ctx)
	if !ok || c.AgentID == "" {
		return true
	}
	return c.Orchestrator
}

// todoContextBlock merakit bagian konteks untuk daftar kerja yang sudah
// ada. Dikirim tiap giliran supaya model tidak perlu memanggil todo_read
// hanya untuk mengingat rencananya sendiri — tapi tool-nya tetap ada
// untuk membaca ulang setelah kompaksi.
func todoContextBlock(ctx context.Context, db *store.DB, convID string) string {
	list, err := readTodoList(ctx, db, convID)
	if err != nil || len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("TASK LIST (this conversation; keep it current with todo_write — " +
		"mark the step you are working on as in_progress and completed only when verified):\n")
	for _, it := range list {
		fmt.Fprintf(&b, "  [%s] %s (%s)\n", it.Status, it.Content, it.Priority)
	}
	return b.String()
}
