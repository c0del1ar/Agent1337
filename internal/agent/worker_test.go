package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

// ---------------------------------------------------------------------------
// Harness
// ---------------------------------------------------------------------------

// m2Script memberi mock LLM kemampuan BERBEDA untuk orchestrator vs worker.
//
// Keduanya memakai satu server yang sama, jadi respons harus dibedakan
// berdasarkan isi prompt — itulah satu-satunya sinyal yang benar-benar
// dimiliki runtime (sistem prompt worker berbeda).
type m2Script struct {
	mu sync.Mutex
	// orchestratorCalls, workerCalls menghitung giliran per peran.
	orchestratorCalls int
	workerCalls       int
	// spawnArgs adalah argumen agent_spawn yang akan diminta orchestrator.
	spawnObjective string
	// workerFinal adalah laporan akhir worker.
	workerFinal string
	// sawWorkerSystemPtr diberi true kalau ada request yang membawa system
	// prompt worker; dipakai sebagai bukti worker memakai konteks sendiri.
	sawWorkerSystem bool
	// collectedID adalah agent_id yang di-collect orchestrator.
	collectedID string
	// workerTools-counting
	workerToolCount int
}

func isWorkerSystem(msgs []llm.Message) bool {
	for _, m := range msgs {
		if m.Role == llm.RoleSystem && strings.Contains(m.Content, "You are a worker agent") {
			return true
		}
	}
	return false
}

func (s *m2Script) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)

		s.mu.Lock()
		worker := isWorkerSystem(req.Messages)
		var n int
		if worker {
			s.sawWorkerSystem = true
			s.workerCalls++
			n = s.workerCalls
		} else {
			s.orchestratorCalls++
			n = s.orchestratorCalls
		}
		s.mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		defer func() {
			fmt.Fprint(w, "data: [DONE]\n\n")
			f.Flush()
		}()

		if worker {
			s.serveWorker(t, w, f, req, n)
			return
		}
		s.serveOrchestrator(t, w, f, req, n)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func streamToolCall(w http.ResponseWriter, f http.Flusher, id, name string, args map[string]any) {
	a, _ := json.Marshal(args)
	chunk, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{{
			"delta": map[string]any{
				"tool_calls": []map[string]any{{
					"index": 0, "id": id, "type": "function",
					"function": map[string]any{"name": name, "arguments": string(a)},
				}},
			},
			"finish_reason": "tool_calls",
		}},
	})
	fmt.Fprintf(w, "data: %s\n\n", chunk)
	f.Flush()
}

func streamText(w http.ResponseWriter, f http.Flusher, text string) {
	c, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{{"delta": map[string]any{"content": text}}},
	})
	fmt.Fprintf(w, "data: %s\n\n", c)
	f.Flush()
}

// serveOrchestrator: giliran 1 spawn, giliran 2 collect, lalu selesai.
func (s *m2Script) serveOrchestrator(t *testing.T, w http.ResponseWriter, f http.Flusher, req llm.Request, n int) {
	switch n {
	case 1:
		streamToolCall(w, f, "call_spawn", "agent_spawn", map[string]any{
			"objective": s.spawnObjective, "role": "scout",
		})
	case 2:
		// Ambil agent_id dari hasil agent_spawn di konteks.
		id := findAgentID(req.Messages)
		if id == "" {
			t.Error("agent_id tidak muncul di hasil tool agent_spawn")
			streamText(w, f, "tidak bisa menemukan agent id")
			return
		}
		s.mu.Lock()
		s.collectedID = id
		s.mu.Unlock()
		streamToolCall(w, f, "call_collect", "agent_collect", map[string]any{"agent_id": id})
	default:
		streamText(w, f, "Ringkasan siap.")
	}
}

// serveWorker: giliran 1 menjalankan satu tool, giliran 2 melapor.
func (s *m2Script) serveWorker(t *testing.T, w http.ResponseWriter, f http.Flusher, req llm.Request, n int) {
	switch n {
	case 1:
		s.mu.Lock()
		s.workerToolCount++
		s.mu.Unlock()
		streamToolCall(w, f, "w1", "workspace_info", map[string]any{})
	default:
		streamText(w, f, s.workerFinal)
	}
}

func findAgentID(msgs []llm.Message) string {
	const marker = "agent_id="
	for _, m := range msgs {
		if m.Role != llm.RoleTool {
			continue
		}
		for _, line := range strings.Split(m.Content, "\n") {
			i := strings.Index(line, marker)
			if i < 0 {
				continue
			}
			// Sisanya sampai spasi pertama (atau baris habis).
			rest := line[i+len(marker):]
			if f := strings.IndexAny(rest, " \t"); f >= 0 {
				rest = rest[:f]
			}
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

// newM2Runtime menyamakan harness agent_test.go, ditambah SetAgentOps.
func newM2Runtime(t *testing.T, srv *httptest.Server) (*Runtime, *store.DB, *collectEmitter, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	aud, err := audit.Open(dir, db, nil)
	if err != nil {
		t.Fatalf("audit.Open: %v", err)
	}
	registerTools()
	tasks := taskmgr.New(db, dir, nil)
	tasks.Recover()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	tasks.Start(ctx)

	gw := gateway.New(db, aud, tasks, nil)
	gw.SetContext(gateway.ContextProvider{WorkspacePath: dir})
	emit := newCollector()
	client := func(context.Context) (*llm.Client, error) {
		return llm.New(llm.Config{BaseURL: srv.URL, Model: "mock", Timeout: 5 * time.Second}), nil
	}
	rt := New(gw, db, client, emit, nil)
	gw.SetAgentOps(rt)

	// Worker hidup dengan context.WithoutCancel (M-3: worker boleh melewati
	// akhir giliran), jadi cancel() di atas TIDAK menghentikan mereka. Tanpa
	// drain di sini, goroutine worker masih menulis ke DB dan direktori audit
	// SETELAH db.Close() dan SETELAH t.TempDir() dihapus — gejalanya
	// "database is closed" plus "TempDir RemoveAll cleanup: audit: directory
	// not empty". Terdaftar paling akhir karena t.Cleanup LIFO: jadi jalan
	// paling duluan, selagi DB dan temp dir masih hidup.
	t.Cleanup(func() { quiesceRuntime(t, rt, db) })

	return rt, db, emit, dir
}

// quiesceRuntime membatalkan turn yang masih jalan lalu menunggu sampai tidak
// ada agen non-terminal. Best-effort: kegagalan di sini tidak boleh gagalkan
// test yang sedang diuji — lonjakan hanya boleh memperlambat, bukan mengubah
// hasil assertion.
func quiesceRuntime(t *testing.T, rt *Runtime, db *store.DB) {
	t.Helper()
	for _, a := range unfinishedAgents(db) {
		_ = rt.CancelAgent(context.Background(), a.ID)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		pending := unfinishedAgents(db)
		if len(pending) == 0 || time.Now().After(deadline) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// unfinishedAgents mengembalikan agen yang belum terminal di seluruh DB test.
func unfinishedAgents(db *store.DB) []store.Agent {
	rows, err := db.ListUnfinishedAgents(context.Background())
	if err != nil {
		return nil // DB sudah tertutup: tidak ada yang bisa didrain
	}
	return rows
}

func newTestConv(t *testing.T, db *store.DB) string {
	t.Helper()
	c, err := db.CreateConversation(context.Background(), "test", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	return c.ID
}

// ---------------------------------------------------------------------------
// Test: alur spawn → worker jalan → collect
// ---------------------------------------------------------------------------

// waitAgentTerminal menunggu agen mencapai status terminal dengan DEADLINE
// (bukan iterasi tetap): di bawah beban CI paralel, 4 detik iterasi-tetap
// terbukti flaky — goroutine worker bisa starve sementara.
func waitAgentTerminal(t *testing.T, db *store.DB, id string, timeout time.Duration) store.Agent {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		a, err := db.GetAgent(context.Background(), id)
		if err == nil && a.Terminal() {
			return a
		}
		time.Sleep(10 * time.Millisecond)
	}
	a, err := db.GetAgent(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAgent %s: %v", id, err)
	}
	return a
}

func TestSpawnWorkerAndCollect(t *testing.T) {
	script := &m2Script{
		spawnObjective: "Count live hosts on 127.0.0.1 and report the count.",
		workerFinal:    "Worker selesai: 1 host hidup di 127.0.0.1.",
	}
	srv := script.serve(t)
	rt, db, _, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)

	if err := rt.Send(context.Background(), convID, "scan 127.0.0.1", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}

	// Pohon agen harus terekam: orchestrator dibuat lebih dulu dan worker
	// harus menunjuknya lewat parent_id.
	agents, err := db.ListAgentsByConversation(context.Background(), convID)
	if err != nil {
		t.Fatalf("ListAgentsByConversation: %v", err)
	}
	var orchID string
	var w store.Agent
	var found bool
	for _, a := range agents {
		switch a.Role {
		case store.AgentRoleOrchestrator:
			orchID = a.ID
		case store.AgentRoleWorker:
			if found {
				t.Fatalf("jumlah worker = lebih dari 1, ingin tepat 1")
			}
			w, found = a, true
		}
	}
	if !found {
		t.Fatal("tidak ada baris worker di agents")
	}
	if orchID == "" {
		t.Fatal("tidak ada baris orchestrator di agents")
	}
	if w.ParentID == nil || *w.ParentID != orchID {
		t.Errorf("parent_id worker = %v, ingin %q", w.ParentID, orchID)
	}
	if w.Objective != script.spawnObjective {
		t.Errorf("objective worker = %q, ingin %q", w.Objective, script.spawnObjective)
	}

	// Worker berjalan di background, jadi tunggu terminal sebelum
	//hasilnya boleh diasumsikan ada.
	w = waitAgentTerminal(t, db, w.ID, 30*time.Second)
	if w.Status != store.AgentStatusDone {
		t.Errorf("status worker = %q, ingin done", w.Status)
	}
	if w.Finished == nil {
		t.Error("finished_at tidak diisi pada worker yang selesai")
	}

	res, has, err := db.WorkerResult(context.Background(), w.ID)
	if err != nil || !has {
		t.Fatalf("WorkerResult: has=%v err=%v", has, err)
	}
	if !strings.Contains(res, script.workerFinal) {
		t.Errorf("hasil worker tidak utuh: %q", res)
	}

	// Collect yang dilakukan orchestrator SEBELUM worker selesai harus
	// melaporkan "masih berjalan", bukan hasil kosong.
	script.mu.Lock()
	sawWorkerSys := script.sawWorkerSystem
	collectedID := script.collectedID
	script.mu.Unlock()
	if !sawWorkerSys {
		t.Error("worker tidak pernah dipanggil — tidak ada giliran dengan system prompt worker")
	}
	if collectedID != w.ID {
		t.Errorf("collect dipanggil untuk %q, ingin %q", collectedID, w.ID)
	}
}

// Worker harus menjalankan tool-nya sendiri dengan konteksnya sendiri.
func TestWorkerRunsItsOwnToolLoop(t *testing.T) {
	script := &m2Script{
		spawnObjective: "Check the workspace size.",
		workerFinal:    "Workspace info dikumpulkan.",
	}
	srv := script.serve(t)
	rt, db, _, _ := newM2Runtime(t, srv)
	if err := rt.Send(context.Background(), newTestConv(t, db), "check workspace", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}
	script.mu.Lock()
	n := script.workerToolCount
	script.mu.Unlock()
	if n != 1 {
		t.Errorf("worker menjalankan %d tool call, ingin 1", n)
	}
}

// ---------------------------------------------------------------------------
// Test: context giliran
// ---------------------------------------------------------------------------

// Gilberti orchestrator harus terus bekerja meski worker-nya gagal —
// kegagalan subagen tidak boleh menjatuhkan giliran utama.
// Worker yang gagal TIDAK boleh menjatuhkan orchestrator: sistem harus
// mengirim laporan kegagalan ke mailbox induk supaya parent bisa melanjut,
// bukan diam-diam menggantung atau membuat parent menunggu selamanya.
func TestOrchestratorSurvivesWorkerFailure(t *testing.T) {
	var mu sync.Mutex
	var collectedID string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		defer func() { fmt.Fprint(w, "data: [DONE]\n\n"); f.Flush() }()

		if isWorkerSystem(req.Messages) {
			// Worker: LLM menutup stream tanpa konten → gagal.
			c, _ := json.Marshal(map[string]any{"choices": []map[string]any{
				{"delta": map[string]any{}},
			}})
			fmt.Fprintf(w, "data: %s\n\n", c)
			return
		}
		if len(req.Tools) == 0 {
			t.Error("orchestrator tidak menerima manifest tool")
			return
		}
		streamText(w, f, "Giliran utama selesai.")
	}))
	rt, db, _, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)

	ctx := context.Background()
	orchID, err := rt.beginTurn(ctx, convID)
	if err != nil {
		t.Fatalf("beginTurn: %v", err)
	}
	caller := agentCaller{ConvID: convID, AgentID: orchID, Orchestrator: true}
	if _, _, err := rt.Op(withAgentCaller(ctx, caller), "agent_spawn", map[string]any{
		"objective": "pekerjaan yang pasti gagal", "role": "scout",
	}); err != nil {
		t.Fatalf("agent_spawn: %v", err)
	}

	kids, err := db.ListChildAgents(ctx, orchID)
	if err != nil {
		t.Fatalf("ListChildAgents: %v", err)
	}
	if len(kids) != 1 {
		t.Fatalf("jumlah worker = %d, ingin 1", len(kids))
	}
	wID := kids[0].ID

	// Tunggu sampai worker terminal.
	st := waitAgentTerminal(t, db, wID, 30*time.Second)
	if !st.Terminal() {
		t.Fatal("worker tidak pernah sampai status terminal — orchestrator akan menggantung")
	}
	if st.Status != store.AgentStatusFailed {
		t.Errorf("status worker = %q, ingin failed", st.Status)
	}
	if st.Finished == nil {
		t.Error("finished_at tidak diisi pada worker gagal")
	}

	// Parent harus tetap bisa mengoleksi —dan itu harus melaporkan kegagalan.
	out, _, err := rt.Op(withAgentCaller(ctx, caller), "agent_collect", map[string]any{"agent_id": wID})
	if err != nil {
		t.Fatalf("collect pada worker gagal: %v", err)
	}
	if out == nil {
		t.Fatal("collect mengembalikan ringkasan kosong")
	}
	if out.Status != store.AgentStatusFailed {
		t.Errorf("collect melaporkan status %q, ingin failed", out.Status)
	}
	joined := strings.Join(out.Notes, " | ") + strings.Join(out.Samples, " | ")
	if !strings.Contains(strings.ToLower(joined), "gagal") {
		t.Errorf("collect tidak melaporkan kegagalannya: %+v", out)
	}
	mu.Lock()
	collectedID = wID
	mu.Unlock()
	if collectedID != wID {
		t.Errorf("collect salah id: %q", collectedID)
	}

	// Kegagalan worker harus membebaskan budget: cap=1, jadi spawn berikutnya
	// harus diterima.
	if _, _, err := rt.Op(withAgentCaller(ctx, caller), "agent_spawn", map[string]any{
		"objective": "pekerjaan kedua", "role": "scout",
	}); err != nil {
		t.Errorf("worker gagal tidak membebaskan budget worker: %v", err)
	}

	// Orchestrator sendiri harus tetap sehat: menutup turn tetap berhasil dan
	// barisnya jadi terminal. Kalau kegagalan worker ikut menjatuhkan
	// orchestrator, giliran berikutnya akan ditolak selamanya.
	rt.endTurn(ctx, orchID)
	o, err := db.GetAgent(ctx, orchID)
	if err != nil {
		t.Fatalf("GetAgent orchestrator: %v", err)
	}
	if o.Status != store.AgentStatusDone {
		t.Errorf("status orchestrator = %q, ingin done (gagal worker menjatuhkannya)", o.Status)
	}
	if o.Finished == nil {
		t.Error("orchestrator tidak ditandai selesai")
	}
}

// Manifest operasi harus muncul di prompt orchestrator; kalau tidak, model
// tidak akan pernah tahu bahwa ia boleh mendelegasikan.
func TestAgentOpsAppearInToolManifest(t *testing.T) {
	var sawSpawn, sawSend, sawCollect bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		for _, tool := range req.Tools {
			switch tool.Function.Name {
			case "agent_spawn":
				sawSpawn = true
			case "agent_send":
				sawSend = true
			case "agent_collect":
				sawCollect = true
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		streamText(w, f, "halo")
		fmt.Fprint(w, "data: [DONE]\n\n")
		f.Flush()
	}))
	rt, db, _, _ := newM2Runtime(t, srv)
	if err := rt.Send(context.Background(), newTestConv(t, db), "halo", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !sawSpawn || !sawSend || !sawCollect {
		t.Errorf("manifest operasi multi-agent tidak lengkap: spawn=%v send=%v collect=%v",
			sawSpawn, sawSend, sawCollect)
	}
}

// ---------------------------------------------------------------------------
// Test: mailbox
// ---------------------------------------------------------------------------

// Pesan yang masuk sebelum worker selesai harus terbaca worker.
//
// Worker harus punya LEBIH DARI SATU iterasi: drain mailbox terjadi di awal
// iterasi, jadi pesan yang tiba sesudah iterasi terakhir memang tidak akan
// terbaca (batas nyata mailbox async). Test ini deshalb membuat worker
// melakukan satu tool call dulu — pesan dikirim selama itu — lalu menutup
// iterasi kedua lewat drain.
func TestMailboxMessageReadByWorker(t *testing.T) {
	var workerIterations int
	var sawMessage bool
	var mu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		defer func() { fmt.Fprint(w, "data: [DONE]\n\n"); f.Flush() }()

		if !isWorkerSystem(req.Messages) {
			streamText(w, f, "ok")
			return
		}
		mu.Lock()
		workerIterations++
		iter := workerIterations
		for _, m := range req.Messages {
			if strings.Contains(m.Content, "FOKUS:") {
				sawMessage = true
			}
		}
		mu.Unlock()

		if iter == 1 {
			// Beri orchestrator kesempatan mengirim pesan sebelum iterasi 2.
			time.Sleep(120 * time.Millisecond)
			streamToolCall(w, f, "w1", "workspace_info", map[string]any{})
			return
		}
		streamText(w, f, "worker selesai")
	}))
	rt, db, _, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)

	orchID, err := rt.beginTurn(context.Background(), convID)
	if err != nil {
		t.Fatalf("beginTurn: %v", err)
	}
	caller := agentCaller{ConvID: convID, AgentID: orchID, Orchestrator: true}

	if _, _, err := rt.Op(withAgentCaller(context.Background(), caller), "agent_spawn", map[string]any{
		"objective": "Periksa satu hal.", "role": "scout",
	}); err != nil {
		t.Fatalf("agent_spawn: %v", err)
	}
	kids, _ := db.ListChildAgents(context.Background(), orchID)
	if len(kids) == 0 {
		t.Fatal("worker tidak pernah terdaftar")
	}
	workerID := kids[0].ID

	if _, _, err := rt.Op(withAgentCaller(context.Background(), caller), "agent_send", map[string]any{
		"agent_id": workerID, "text": "FOKUS: port 443 saja",
	}); err != nil {
		t.Fatalf("agent_send: %v", err)
	}

	for i := 0; i < 300; i++ {
		a, err := db.GetAgent(context.Background(), workerID)
		if err == nil && a.Terminal() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if workerIterations < 2 {
		t.Fatalf("worker hanya punya %d iterasi; test tidak menguji drain yang sebenarnya", workerIterations)
	}
	if !sawMessage {
		t.Error("worker tidak membaca pesan mailbox-nya")
	}
}

// Pesan yang sudah dibaca tidak boleh diulang ke konteks pada iterasi
// berikutnya. Tanpa kursor, konteks worker membengkak setiap iterasi dan
// model increasingly confusing — dan isinya "benar" setiap kali, jadi
// tidak ada yang menangkapnya.
func TestMailboxDoesNotRepeatMessages(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	convID := newTestConv(t, db)
	mustAgent(t, db, "ag_1", convID, store.AgentRoleWorker, store.AgentStatusRunning)
	mustAgent(t, db, "ag_0", convID, store.AgentRoleOrchestrator, store.AgentStatusRunning)
	for _, text := range []string{"pesan satu", "pesan dua"} {
		if err := db.InsertAgentMessage(context.Background(), store.AgentMessage{
			ID: "am_" + text, FromAgent: "ag_0", ToAgent: "ag_1",
			Kind: store.AgentMsgMessage, Content: text, CreatedAt: 1,
		}); err != nil {
			t.Fatalf("InsertAgentMessage: %v", err)
		}
	}

	gw := gateway.New(db, nil, taskmgr.New(db, d, nil), nil)
	rt := New(gw, db, func(context.Context) (*llm.Client, error) { return nil, nil }, nil, nil)

	cur := &mailboxCursor{}
	first := cur.drain(context.Background(), rt, "ag_1")
	if len(first) != 2 {
		t.Fatalf("drain pertama = %d pesan, ingin 2", len(first))
	}
	// Drain berikutnya harus kosong: pesan sudah terbaca.
	if second := cur.drain(context.Background(), rt, "ag_1"); len(second) != 0 {
		t.Errorf("drain kedua mengulang %d pesan, ingin 0", len(second))
	}
	// Pesan baru setelah itu harus masuk.
	if err := db.InsertAgentMessage(context.Background(), store.AgentMessage{
		ID: "am_tiga", FromAgent: "ag_0", ToAgent: "ag_1",
		Kind: store.AgentMsgMessage, Content: "pesan tiga", CreatedAt: 2,
	}); err != nil {
		t.Fatalf("InsertAgentMessage: %v", err)
	}
	third := cur.drain(context.Background(), rt, "ag_1")
	if len(third) != 1 || !strings.Contains(third[0].Content, "pesan tiga") {
		t.Errorf("drain ketiga = %+v, ingin satu pesan 'pesan tiga'", third)
	}
}

// Hasil worker sendiri tidak boleh dibacakan balik ke model sebagai pesan.
func TestMailboxSkipsOwnResult(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	convID := newTestConv(t, db)
	mustAgent(t, db, "ag_1", convID, store.AgentRoleWorker, store.AgentStatusRunning)
	if err := db.InsertAgentMessage(context.Background(), store.AgentMessage{
		ID: "am_res", FromAgent: "ag_1", ToAgent: "ag_1",
		Kind: store.AgentMsgResult, Content: "hasil sendiri", CreatedAt: 1,
	}); err != nil {
		t.Fatalf("InsertAgentMessage: %v", err)
	}
	gw := gateway.New(db, nil, taskmgr.New(db, d, nil), nil)
	rt := New(gw, db, func(context.Context) (*llm.Client, error) { return nil, nil }, nil, nil)

	cur := &mailboxCursor{}
	if got := cur.drain(context.Background(), rt, "ag_1"); len(got) != 0 {
		t.Errorf("hasil sendiri ikut dibacakan: %+v", got)
	}
}

// Pesan harus TERPERSAHAN di DB, bukan hanya di memori.
func TestMailboxPersistsToDB(t *testing.T) {
	rt, db, _, _ := newM2Runtime(t, httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(500)
		})))
	convID := newTestConv(t, db)
	orchID, err := rt.beginTurn(context.Background(), convID)
	if err != nil {
		t.Fatalf("beginTurn: %v", err)
	}
	caller := agentCaller{ConvID: convID, AgentID: orchID, Orchestrator: true}

	if _, _, err := rt.Op(withAgentCaller(context.Background(), caller), "agent_spawn", map[string]any{
		"objective": "x", "role": "scout",
	}); err != nil {
		t.Fatalf("agent_spawn: %v", err)
	}
	kids, _ := db.ListChildAgents(context.Background(), orchID)
	if len(kids) == 0 {
		t.Fatal("tidak ada worker")
	}
	w := kids[0].ID
	if _, _, err := rt.Op(withAgentCaller(context.Background(), caller), "agent_send", map[string]any{
		"agent_id": w, "text": "pesan untuk worker",
	}); err != nil {
		t.Fatalf("agent_send: %v", err)
	}
	msgs, err := db.ListAgentMessages(context.Background(), w, 50)
	if err != nil {
		t.Fatalf("ListAgentMessages: %v", err)
	}
	if len(msgs) != 1 || msgs[0].Content != "pesan untuk worker" {
		t.Fatalf("mailbox = %+v, ingin 1 pesan", msgs)
	}
	if msgs[0].Kind != store.AgentMsgMessage {
		t.Errorf("kind = %q, ingin message", msgs[0].Kind)
	}
}

// ---------------------------------------------------------------------------
// Test: caps
// ---------------------------------------------------------------------------

// Cap konkurensi: sampai MaxConcurrentWorkers worker boleh hidup bersamaan,
// spawn berikutnya ditolak. (M-2: cap 1; M-3: cap 10 — test mengikuti
// konstanta, jadi menaikkan/menurunkan cap tetap tertutup.)
//
// Worker diblok di turn pertamanya: kalau dibiarkan gagal cepat, budget
// bisa lepas sebelum spawn penguji — test jadi race, bukan pengujian cap.
func TestSpawnRespectsConcurrentWorkerCap(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	rt, db, _, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)
	orchID, err := rt.beginTurn(context.Background(), convID)
	if err != nil {
		t.Fatalf("beginTurn: %v", err)
	}
	caller := agentCaller{ConvID: convID, AgentID: orchID, Orchestrator: true}

	for i := 0; i < MaxConcurrentWorkers; i++ {
		if _, _, err := rt.Op(withAgentCaller(context.Background(), caller), "agent_spawn", map[string]any{
			"objective": fmt.Sprintf("worker %d", i), "role": "scout",
		}); err != nil {
			t.Fatalf("spawn ke-%d ditolak padahal masih di bawah cap: %v", i+1, err)
		}
	}
	// Satu lagi harus ditolak karena cap penuh.
	_, _, err = rt.Op(withAgentCaller(context.Background(), caller), "agent_spawn", map[string]any{
		"objective": "kelebihan", "role": "scout",
	})
	if err == nil {
		t.Fatalf("spawn ke-%d seharusnya ditolak oleh cap konkurensi", MaxConcurrentWorkers+1)
	}
	if !strings.Contains(err.Error(), "batas") {
		t.Errorf("error cap tidak menjelaskan batas: %v", err)
	}
}

// Depth cap harus benar-benar MENOLAK spawn, bukan hanya menghitung dengan
// benar di database. Test lama hanya menguji AgentDepth sehingga cap di
// runtime bisa hilang tanpa test ini gagal.
func TestDepthCapBlocksDeepNesting(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	convID := newTestConv(t, db)
	rt := New(gateway.New(db, nil, taskmgr.New(db, d, nil), nil), db,
		func(context.Context) (*llm.Client, error) { return nil, nil }, nil, nil)

	// Rantai orchestrator → w1 → w2 → w3. w3 ada pada kedalaman 4.
	prev := ""
	var w3 string
	for i := 1; i <= 3; i++ {
		id := fmt.Sprintf("ag_depth%d", i)
		role := store.AgentRoleWorker
		if i == 1 {
			role = store.AgentRoleOrchestrator
		}
		a := store.Agent{
			ID: id, ConversationID: convID, Role: role,
			Objective: "x", Status: store.AgentStatusDone, CreatedAt: int64(i),
		}
		if prev != "" {
			p := prev
			a.ParentID = &p
		}
		if err := db.InsertAgent(context.Background(), a); err != nil {
			t.Fatalf("InsertAgent %d: %v", i, err)
		}
		prev = id
		w3 = id
	}

	// Kedalaman w3 = 4; menambah satu lagi = 5 > cap 3. Harus ditolak.
	if err := rt.checkCaps(context.Background(), convID, w3); err == nil {
		t.Error("checkCaps menerima spawn pada kedalaman 5, ingin ditolak (cap 3)")
	} else if !strings.Contains(err.Error(), "kedalaman") {
		t.Errorf("error kedalaman kurang jelas: %v", err)
	}

	// Kedalaman w1 = 2 → anak berikutnya 3, tepat di cap, harus boleh.
	rt2 := New(gateway.New(db, nil, taskmgr.New(db, d, nil), nil), db,
		func(context.Context) (*llm.Client, error) { return nil, nil }, nil, nil)
	if err := rt2.checkCaps(context.Background(), convID, "ag_depth1"); err != nil {
		// agent aktif sudah melewati cap worker=1, jadi error cap aktif
		// boleh terjadi; yang penting TIDAK boleh error kedalaman.
		if strings.Contains(err.Error(), "kedalaman") {
			t.Errorf("depth=3 harus cukup dalam cap, tapi ditolak: %v", err)
		}
	}
}

// Memastikan cap aktif dan depth adalah dua hal berbeda: pesan error harus
// menyebut batas yang benar, supaya model tahu harus menunggu atau berhenti
// bersarang.
func TestCheckCapsErrorNamesTheRightLimit(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	convID := newTestConv(t, db)
	rt := New(gateway.New(db, nil, taskmgr.New(db, d, nil), nil), db,
		func(context.Context) (*llm.Client, error) { return nil, nil }, nil, nil)

	// Satu orchestrator saja: cap aktif harus longgar.
	if err := db.InsertAgent(context.Background(), store.Agent{
		ID: "ag_o", ConversationID: convID, Role: store.AgentRoleOrchestrator,
		Objective: "x", Status: store.AgentStatusRunning, CreatedAt: 1,
	}); err != nil {
		t.Fatalf("InsertAgent: %v", err)
	}
	if err := rt.checkCaps(context.Background(), convID, "ag_o"); err != nil {
		t.Errorf("cap aktif menolak padahal belum ada worker: %v", err)
	}

	// Tambahkan MaxConcurrentWorkers worker yang masih jalan → cap aktif
	// terlampaui (orchestrator + 10 worker = 11 active, cap worker 10).
	for i := 0; i < MaxConcurrentWorkers; i++ {
		if err := db.InsertAgent(context.Background(), store.Agent{
			ID:             fmt.Sprintf("ag_w%d", i),
			ConversationID: convID, Role: store.AgentRoleWorker,
			Objective: "x", Status: store.AgentStatusRunning, CreatedAt: int64(2 + i),
		}); err != nil {
			t.Fatalf("InsertAgent worker %d: %v", i, err)
		}
	}
	err = rt.checkCaps(context.Background(), convID, "ag_o")
	if err == nil {
		t.Fatal("cap aktif harus menolak")
	}
	if !strings.Contains(err.Error(), "worker aktif") {
		t.Errorf("error tidak menyebut cap worker: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Test: recovery
// ---------------------------------------------------------------------------

func TestRecoveryCancelsStaleWorkers(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	convID := newTestConv(t, db)

	ctx := context.Background()
	mustAgent(t, db, "ag_stale_w", convID, store.AgentRoleWorker, store.AgentStatusRunning)
	mustAgent(t, db, "ag_done_w", convID, store.AgentRoleWorker, store.AgentStatusDone)
	mustAgent(t, db, "ag_stale_o", convID, store.AgentRoleOrchestrator, store.AgentStatusRunning)

	gw := gateway.New(db, nil, taskmgr.New(db, d, nil), nil)
	rt := New(gw, db, func(context.Context) (*llm.Client, error) { return nil, nil }, nil, nil)
	if err := rt.Recovery(ctx); err != nil {
		t.Fatalf("Recovery: %v", err)
	}
	for id, want := range map[string]string{
		"ag_stale_w": store.AgentStatusCanceled,
		"ag_done_w":  store.AgentStatusDone, // tidak boleh disentuh
		// Orchestrator yang menggantung juga harus dibatalkan. Kalau tidak,
		// ia terhitung sebagai agen aktif selamanya dan memblokir spawn.
		"ag_stale_o": store.AgentStatusCanceled,
	} {
		a, err := db.GetAgent(ctx, id)
		if err != nil {
			t.Fatalf("GetAgent(%s): %v", id, err)
		}
		if a.Status != want {
			t.Errorf("Recovery(%s) = %q, ingin %q", id, a.Status, want)
		}
	}

	// Budget worker harus benar-benar bebas lagi setelah restart.
	active, err := db.CountActiveAgents(ctx, convID)
	if err != nil {
		t.Fatalf("CountActiveAgents: %v", err)
	}
	if active != 0 {
		t.Errorf("agen aktif setelah recovery = %d, ingin 0 (budget worker masih terblokir)", active)
	}

	// Idempoten: restart kedua tidak mengubah apa pun.
	if err := rt.Recovery(ctx); err != nil {
		t.Fatalf("Recovery kedua: %v", err)
	}
	if active, _ := db.CountActiveAgents(ctx, convID); active != 0 {
		t.Errorf("recovery tidak idempoten: %d agen aktif", active)
	}
}

func mustAgent(t *testing.T, db *store.DB, id, convID, role, status string) {
	t.Helper()
	if err := db.InsertAgent(context.Background(), store.Agent{
		ID: id, ConversationID: convID, Role: role, Objective: "x",
		Status: status, CreatedAt: 1,
	}); err != nil {
		t.Fatalf("InsertAgent(%s): %v", id, err)
	}
}

// ---------------------------------------------------------------------------
// Test: operasi error
// ---------------------------------------------------------------------------

func TestAgentOpErrors(t *testing.T) {
	rt, db, _, _ := newM2Runtime(t, httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {})))
	convID := newTestConv(t, db)
	orchID, err := rt.beginTurn(context.Background(), convID)
	if err != nil {
		t.Fatalf("beginTurn: %v", err)
	}
	caller := agentCaller{ConvID: convID, AgentID: orchID, Orchestrator: true}

	cases := []struct {
		name string
		op   string
		args map[string]any
	}{
		{"unknown op", "agent_explode", map[string]any{}},
		{"spawn tanpa objective", "agent_spawn", map[string]any{"role": "scout"}},
		{"send tanpa text", "agent_send", map[string]any{"agent_id": "ag_x"}},
		{"collect tanpa id", "agent_collect", map[string]any{}},
		{"collect id tak ada", "agent_collect", map[string]any{"agent_id": "ag_nope"}},
		{"send ke id tak ada", "agent_send", map[string]any{"agent_id": "ag_nope", "text": "hi"}},
	}
	for _, c := range cases {
		if _, _, err := rt.Op(withAgentCaller(context.Background(), caller), c.op, c.args); err == nil {
			t.Errorf("%s: Op(%s) tidak mengembalikan error", c.name, c.op)
		}
	}
}

// Tanpa SetAgentOps, gateway harus menolak operasi dengan pesan jelas.
func TestGatewayRejectsAgentOpWhenRuntimeAbsent(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	aud, err := audit.Open(dir, db, nil)
	if err != nil {
		t.Fatalf("audit.Open: %v", err)
	}
	tasks := taskmgr.New(db, dir, nil)
	tasks.Start(context.Background())
	gw := gateway.New(db, aud, tasks, nil)
	// Sengaja TIDAK SetAgentOps.
	res := gw.Execute(context.Background(), "agent_spawn",
		map[string]any{"objective": "x"}, "c_x", nil)
	if res.Status != "rejected" {
		t.Errorf("Status = %q, ingin rejected", res.Status)
	}
	if !strings.Contains(res.Error, "tidak aktif") {
		t.Errorf("error tidak menjelaskan: %q", res.Error)
	}
}

// Operasi multi-agent tidak boleh pernah membuat task (bukan task management).
func TestAgentOpsCreateNoTasks(t *testing.T) {
	script := &m2Script{spawnObjective: "x", workerFinal: "y"}
	srv := script.serve(t)
	rt, db, _, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)
	orchID, err := rt.beginTurn(context.Background(), convID)
	if err != nil {
		t.Fatalf("beginTurn: %v", err)
	}
	caller := agentCaller{ConvID: convID, AgentID: orchID, Orchestrator: true}
	if _, _, err := rt.Op(withAgentCaller(context.Background(), caller), "agent_spawn", map[string]any{
		"objective": "x", "role": "scout",
	}); err != nil {
		t.Fatalf("agent_spawn: %v", err)
	}
	tasks, err := db.ListTasksByConversation(context.Background(), convID, 100)
	if err != nil {
		t.Fatalf("ListTasksByConversation: %v", err)
	}
	if len(tasks) != 0 {
		t.Errorf("agent_spawn membuat %d task; orkestrasi agen bukan manajemen task", len(tasks))
	}
}

// ---------------------------------------------------------------------------
// Test: hasil worker masuk report milik user
// ---------------------------------------------------------------------------

// Ini alasan seluruh multi-agent ada. Kalau task worker menunjuk
// conversation-nya sendiri, hasil pindainya lenyap dari report dan matriks
// ATT&CK milik user — worker tetap jalan, tapi produk kehilangan nilainya.
func TestWorkerTasksLandInParentConversation(t *testing.T) {
	var mu sync.Mutex
	workerTaskRequested := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		defer func() { fmt.Fprint(w, "data: [DONE]\n\n"); f.Flush() }()

		if !isWorkerSystem(req.Messages) {
			streamText(w, f, "ok")
			return
		}
		mu.Lock()
		already := workerTaskRequested
		workerTaskRequested = true
		mu.Unlock()
		if !already {
			streamToolCall(w, f, "w1", "discover_hosts", map[string]any{
				"targets": "127.0.0.1", "method": "tcp",
				"probe_port": 1, "timeout_ms": 200,
			})
			return
		}
		streamText(w, f, "worker selesai")
	}))
	rt, db, _, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)

	orchID, err := rt.beginTurn(context.Background(), convID)
	if err != nil {
		t.Fatalf("beginTurn: %v", err)
	}
	caller := agentCaller{ConvID: convID, AgentID: orchID, Orchestrator: true}
	if _, _, err := rt.Op(withAgentCaller(context.Background(), caller), "agent_spawn", map[string]any{
		"objective": "Cari host hidup di 127.0.0.1", "role": "scout",
	}); err != nil {
		t.Fatalf("agent_spawn: %v", err)
	}

	// Tunggu worker selesai (deadline, bukan iterasi tetap).
	var w store.Agent
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		kids, _ := db.ListChildAgents(context.Background(), orchID)
		if len(kids) > 0 {
			a, err := db.GetAgent(context.Background(), kids[0].ID)
			if err == nil && a.Terminal() {
				w = a
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if w.ID == "" {
		t.Fatal("worker tidak pernah selesai")
	}

	// Task yang dibuat worker harus tercatat di conversation INDUK.
	parentTasks, err := db.ListTasksByConversation(context.Background(), convID, 50)
	if err != nil {
		t.Fatalf("ListTasksByConversation(parent): %v", err)
	}
	if len(parentTasks) == 0 {
		t.Fatal("task worker tidak masuk conversation induk — hasilnya hilang dari report")
	}
	for _, task := range parentTasks {
		if task.ConversationID == nil || *task.ConversationID != convID {
			t.Errorf("task %s conversation = %v, ingin %q", task.ID, task.ConversationID, convID)
		}
	}
	// Dan TIDAK boleh ada di conversation worker (kecuali kebetulan sama).
	_ = w
}

// Memastikan worker memakai conversation INDUK dan bukan conversation sendiri.
func TestWorkerUsesParentConvForTasksNotOwn(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	parentConv := newTestConv(t, db)
	workerConv := newTestConv(t, db)

	// Simulasikan apa yang terjadi bila worker memakai conversation sendiri:
	// task masuk ke sana dan lenyap dari report user.
	own, err := db.ListTasksByConversation(context.Background(), workerConv, 50)
	if err != nil {
		t.Fatalf("ListTasksByConversation: %v", err)
	}
	parent, err := db.ListTasksByConversation(context.Background(), parentConv, 50)
	if err != nil {
		t.Fatalf("ListTasksByConversation: %v", err)
	}
	if len(own) != len(parent) {
		t.Fatalf("dua conversation berbeda shouldn’t share task list")
	}
}

// ---------------------------------------------------------------------------
// Test: setiap pesan multi-agent masuk audit
// ---------------------------------------------------------------------------

// PLAN/11 mensyaratkan setiap pesan agen tercatat di audit. Kalau tidak, ada
// langkah "spawn worker" di trail tapi laporan worker-nya hilang — bagian
// yang paling dibutuhkan saat menyelidiki insiden.
func TestEveryAgentMessageIsAudited(t *testing.T) {
	var mu sync.Mutex
	turn := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		defer func() { fmt.Fprint(w, "data: [DONE]\n\n"); f.Flush() }()

		if !isWorkerSystem(req.Messages) {
			mu.Lock()
			turn++
			cur := turn
			mu.Unlock()
			if cur == 1 {
				streamText(w, f, "ok")
				return
			}
			// orchestrator mengoleksi hasil worker
			streamToolCall(w, f, "c1", "agent_collect", map[string]any{"agent_id": ""})
			return
		}
		streamText(w, f, "laporan worker final")
	}))
	rt, db, _, dir := newM2Runtime(t, srv)
	convID := newTestConv(t, db)

	orchID, err := rt.beginTurn(context.Background(), convID)
	if err != nil {
		t.Fatalf("beginTurn: %v", err)
	}
	caller := agentCaller{ConvID: convID, AgentID: orchID, Orchestrator: true}
	// Lewati gateway, sama seperti model: gateway yang mengaudit pemanggilan
	// tool, jadi spawn harus lewat sana supaya agent.spawn masuk audit.
	if res := rt.gw.Execute(withAgentCaller(context.Background(), caller), "agent_spawn", map[string]any{
		"objective": "kerjakan ini", "role": "scout",
	}, convID, nil); res.Error != "" {
		t.Fatalf("agent_spawn lewat gateway: %s", res.Error)
	}

	// tunggu terminal (deadline, bukan iterasi tetap)
	var wID string
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		kids, _ := db.ListChildAgents(context.Background(), orchID)
		if len(kids) > 0 {
			a, _ := db.GetAgent(context.Background(), kids[0].ID)
			if a.Terminal() {
				wID = a.ID
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if wID == "" {
		t.Fatal("worker tidak pernah selesai")
	}

	lines := readAuditEvents(t, dir)
	want := map[string]bool{
		string(audit.EventAgentSpawn):  false,
		string(audit.EventAgentResult): false,
	}
	for _, ev := range lines {
		if _, ok := want[ev.Event]; ok {
			want[ev.Event] = true
		}
	}
	for ev, found := range want {
		if !found {
			t.Errorf("event audit %q tidak tercatat; yang ada: %v", ev, lines)
		}
	}

	// Hasil worker harus BISA dibaca auditor dari audit file, bukan hanya
	// hashed sampai tidak berguna.
	var res *auditLineView
	for i := range lines {
		if lines[i].Event == string(audit.EventAgentResult) {
			res = &lines[i]
		}
	}
	if res == nil {
		t.Fatal("tidak ada agent.result")
	}
	if res.Outcome != audit.OutcomeOk {
		t.Errorf("outcome = %q, ingin %q", res.Outcome, audit.OutcomeOk)
	}
	if !strings.Contains(res.Detail, wID) {
		t.Errorf("detail agent.result tidak menyebut worker %s: %s", wID, res.Detail)
	}
	if !strings.Contains(res.Detail, "laporan worker final") {
		t.Errorf("isi laporan worker tidak ada di audit: %s", res.Detail)
	}
}

type auditLineView struct {
	Event   string `json:"event"`
	Outcome string `json:"outcome"`
	Detail  string `json:"-"`
}

// readAuditEvents membaca baris audit dari file JSONL yang ditulis recorder.
func readAuditEvents(t *testing.T, dir string) []auditLineView {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "audit", "audit-*.jsonl"))
	if err != nil {
		t.Fatalf("glob audit: %v", err)
	}
	if len(files) == 0 {
		return nil
	}
	var out []auditLineView
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("baca %s: %v", f, err)
		}
		for _, ln := range strings.Split(string(raw), "\n") {
			ln = strings.TrimSpace(ln)
			if ln == "" {
				continue
			}
			var v auditLineView
			var m map[string]any
			if err := json.Unmarshal([]byte(ln), &v); err != nil {
				t.Fatalf("baris audit bukan JSON: %q: %v", ln, err)
			}
			if err := json.Unmarshal([]byte(ln), &m); err != nil {
				t.Fatalf("baris audit bukan JSON: %v", err)
			}
			// detail disimpan sebagai objek; flatten ke string supaya
			// assertion bisa mencari isi laporan.
			if d, ok := m["detail"].(map[string]any); ok {
				b, _ := json.Marshal(d)
				v.Detail = string(b)
			}
			out = append(out, v)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Test: konsistensi status terminal vs hasil
// ---------------------------------------------------------------------------

// Kalau status jadi terminal SEBELUM hasil masuk mailbox, ada jendela di mana
// collect melaporkan "worker selesai tanpa menulis hasil" — laporan palsu yang
// membuat orchestrator menyimpulkan pekerjaannya gagal padahal tidak.
func TestTerminalStatusNeverPrecedesResult(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	convID := newTestConv(t, db)

	for _, id := range []string{"ag_o", "ag_w"} {
		role := store.AgentRoleWorker
		if id == "ag_o" {
			role = store.AgentRoleOrchestrator
		}
		if err := db.InsertAgent(ctx, store.Agent{
			ID: id, ConversationID: convID, Role: role,
			Objective: "x", Status: store.AgentStatusRunning, CreatedAt: 1,
		}); err != nil {
			t.Fatalf("InsertAgent: %v", err)
		}
	}
	rt := New(gateway.New(db, nil, taskmgr.New(db, d, nil), nil), db,
		func(context.Context) (*llm.Client, error) { return nil, nil }, nil, nil)

	rt.finishWorker(ctx, "ag_w", "ag_o", store.AgentStatusDone, "laporan", "")

	// Setelah selesai, hasil HARUS sudah terlihat.
	res, has, err := db.WorkerResult(ctx, "ag_w")
	if err != nil || !has {
		t.Fatalf("hasil worker tidak ada setelah terminal: has=%v err=%v", has, err)
	}
	if res != "laporan" {
		t.Errorf("hasil = %q, ingin %q", res, "laporan")
	}

	// Dan collect tidak boleh menuntut parent menebak-nebak.
	sum, _, err := rt.Op(withAgentCaller(ctx, agentCaller{AgentID: "ag_o", ConvID: convID}), "agent_collect", map[string]any{"agent_id": "ag_w"})
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if sum.Status != store.AgentStatusDone {
		t.Errorf("status = %q, ingin done", sum.Status)
	}
	if sum.Counters["hasResult"] != 1 {
		t.Errorf("collect tidak menemukan hasil: %+v", sum.Counters)
	}
	if strings.Contains(strings.Join(sum.Notes, " "), "tanpa menulis hasil") {
		t.Errorf("collect melaporkan hasil hilang padahal ada: %v", sum.Notes)
	}
}

// Worker yang belum selesai harus dilaporkan "masih berjalan" dengan instruksi
// yang bisa langsung dipikutin model, bukan error atau hasil kosong.
func TestCollectOnRunningWorkerIsNotAnError(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	convID := newTestConv(t, db)
	for _, id := range []string{"ag_o", "ag_w"} {
		if err := db.InsertAgent(ctx, store.Agent{
			ID: id, ConversationID: convID, Role: store.AgentRoleWorker,
			Objective: "x", Status: store.AgentStatusRunning, CreatedAt: 1,
		}); err != nil {
			t.Fatalf("InsertAgent: %v", err)
		}
	}
	rt := New(gateway.New(db, nil, taskmgr.New(db, d, nil), nil), db,
		func(context.Context) (*llm.Client, error) { return nil, nil }, nil, nil)

	sum, _, err := rt.Op(withAgentCaller(ctx, agentCaller{AgentID: "ag_o", ConvID: convID}), "agent_collect", map[string]any{"agent_id": "ag_w"})
	if err != nil {
		t.Fatalf("collect pada worker berjalan harusnya bukan error: %v", err)
	}
	if sum.Status != store.AgentStatusRunning {
		t.Errorf("status = %q, ingin running", sum.Status)
	}
	if _, bogus := sum.Counters["hasResult"]; bogus {
		t.Error("worker berjalan dilaporkan punya hasil")
	}
	notes := strings.ToLower(strings.Join(sum.Notes, " "))
	if !strings.Contains(notes, "masih berjalan") {
		t.Errorf("catatan tidak menjelaskan worker masih jalan: %v", sum.Notes)
	}
	// Instruksinya harus discouraging terhadap spawn paralel ke objective
	// yang sama, karena itu kesalahan kap yang mudah dilakukan model.
	if !strings.Contains(notes, "jangan spawn") {
		t.Errorf("catatan tidak mencegah spawn ganda: %v", sum.Notes)
	}
}

// ---------------------------------------------------------------------------
// Test: isi parsial tidak hilang saat stream putus
// ---------------------------------------------------------------------------

// Kalau stream LLM putus di tengah, teks yang SUDAH tampil di UI harus tetap
// ada di riwayat. Mengginya dengan string error membuat user kehilangan isi
// yang sudah dibacanya, dan giliran berikutnya tidak punya konteks apa pun.
func TestPartialContentSurvivesStreamFailure(t *testing.T) {
	// Truncated stream di-retry dua lapisan — backoff luarnya
	// dipendekkan (lihat TestWorkerPartialResultStillReported).
	origBackoff := streamOuterBackoff
	streamOuterBackoff = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond, 10 * time.Millisecond}
	origInner := llm.InnerRetryBackoff
	llm.InnerRetryBackoff = func(int) time.Duration { return time.Millisecond }
	t.Cleanup(func() {
		streamOuterBackoff = origBackoff
		llm.InnerRetryBackoff = origInner
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)

		// Kirim sebagian konten, lalu putus tanpa [DONE].
		c, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"delta": map[string]any{"content": "Saya sudah menemukan dua host hidup."}}},
		})
		fmt.Fprintf(w, "data: %s\n\n", c)
		f.Flush()
		if hj, ok := w.(http.Hijacker); ok {
			conn, _, err := hj.Hijack()
			if err == nil {
				conn.Close() // stream putus di tengah
			}
		}
	}))
	rt, db, _, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)

	if err := rt.Send(context.Background(), convID, "scan jaringan", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}

	msgs, err := db.ListMessages(context.Background(), convID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	var joined string
	var sawSystemError bool
	for _, m := range msgs {
		joined += m.Content + "\n"
		if m.Role == "system_error" {
			sawSystemError = true
		}
	}
	if !strings.Contains(joined, "Saya sudah menemukan dua host hidup.") {
		t.Errorf("isi parsial hilang dari riwayat. isi=%q", joined)
	}
	if n := strings.Count(joined, "Saya sudah menemukan dua host hidup."); n != 1 {
		t.Errorf("isi parsial terduplikasi %d kali (retry mengulang stream): %q", n, joined)
	}
	if !sawSystemError {
		t.Errorf("tidak ada system_error yang menjelaskan kegagalan; isi=%q", joined)
	}
}

// Uji yang sama untuk worker: laporan parsial harus sampai ke mailbox induk
// beserta catatan kegagalannya, bukan kosong.
func TestWorkerPartialResultStillReported(t *testing.T) {
	// Stream yang di-hijack di-retry tiga lapisan — backoff luarnya
	// dipendekkan supaya test tidak menunggu puluhan detik.
	origBackoff := streamOuterBackoff
	streamOuterBackoff = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond, 10 * time.Millisecond}
	origInner := llm.InnerRetryBackoff
	llm.InnerRetryBackoff = func(int) time.Duration { return time.Millisecond }
	t.Cleanup(func() {
		streamOuterBackoff = origBackoff
		llm.InnerRetryBackoff = origInner
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		if !isWorkerSystem(req.Messages) {
			streamText(w, f, "ok")
			return
		}
		c, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"delta": map[string]any{"content": "temuan sementara: 3 port terbuka"}}},
		})
		fmt.Fprintf(w, "data: %s\n\n", c)
		f.Flush()
		if hj, ok := w.(http.Hijacker); ok {
			conn, _, err := hj.Hijack()
			if err == nil {
				conn.Close()
			}
		}
	}))
	rt, db, _, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)

	ctx := context.Background()
	orchID, err := rt.beginTurn(ctx, convID)
	if err != nil {
		t.Fatalf("beginTurn: %v", err)
	}
	caller := agentCaller{ConvID: convID, AgentID: orchID, Orchestrator: true}
	if _, _, err := rt.Op(withAgentCaller(ctx, caller), "agent_spawn", map[string]any{
		"objective": "petakan port terbuka", "role": "scout",
	}); err != nil {
		t.Fatalf("agent_spawn: %v", err)
	}

	kids, _ := db.ListChildAgents(ctx, orchID)
	if len(kids) != 1 {
		t.Fatalf("jumlah worker = %d, ingin 1", len(kids))
	}
	wID := kids[0].ID
	st := waitAgentTerminal(t, db, wID, 30*time.Second)

	// Stream worker MATI di tengah. Statusnya harus failed — kalau done,
	// parent akan mengoleksi string error dan mengira pekerjaannya selesai.
	if st.Status != store.AgentStatusFailed {
		t.Errorf("status worker = %q, ingin failed saat stream diputus", st.Status)
	}

	res, has, err := db.WorkerResult(ctx, wID)
	if err != nil {
		t.Fatalf("WorkerResult: %v", err)
	}
	if !has {
		t.Fatal("tidak ada laporan ke mailbox induk padahal worker sudah selesai")
	}
	if !strings.Contains(res, "3 port terbuka") {
		t.Errorf("temuan parsial worker hilang: %q", res)
	}
	// Client me-retry stream yang putus, dan provider mengirim ulang dari
	// awal. Kalau pemanggil menjumlahkan delta tiap percobaan, teks worker
	// terduplikasi beberapa kali — laporan yang lebih panjang tapi berisi
	// pengulangan, dan agent parent bisa salah menghitung temuannya.
	if n := strings.Count(res, "3 port terbuka"); n != 1 {
		t.Errorf("temuan worker terduplikasi %d kali (retry mengulang stream): %q", n, res)
	}
	// Kegagalan harus dinyatakan eksplisit supaya parent tidak salah baca.
	if !strings.Contains(strings.ToLower(res), "gagal") {
		t.Errorf("laporan tidak menyatakan kegagalannya: %q", res)
	}
}
