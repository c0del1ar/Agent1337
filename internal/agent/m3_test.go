package agent

// Test M-3: parallel orchestrator — konteks giliran per worker (sub-spawn
// parenting ke worker, bukan orchestrator), agent_ask, broadcast, cap 10,
// cancel-tree. Skrip LLM memakai konvensi objective "M3:<tag>|..." untuk
// membedakan worker (system prompt adalah satu-satunya sinyal yang dimiliki
// mock server).
//
// Pola sinkronisasi: turn worker yang harus "menunggu sesuatu" di-block di
// handler server-nya lewat channel, dan test melepasnya setelah kondisi DB
// yang diinginkan terlihat. Tanpa ini, worker terlalu cepat — selesai
// sebelum orchestrator sempat bertanya/broadcast — dan test jadi flaky.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/gateway"
	"agent1337/internal/llm"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

// ---------------------------------------------------------------------------
// Harness M-3
// ---------------------------------------------------------------------------

var agIDRe = regexp.MustCompile(`ag_[0-9A-Za-z]+`)

// m3Serve membuat mock LLM yang membedakan pemanggil: orchestrator (tanpa
// system prompt worker) vs worker (di-tag lewat objective "M3:<tag>|").
// Counter per server — dua test tidak saling mencampur hitungan.
func m3Serve(
	t *testing.T,
	orch func(n int, req llm.Request, r *http.Request, w http.ResponseWriter, f http.Flusher),
	worker func(n int, req llm.Request, r *http.Request, tag string, w http.ResponseWriter, f http.Flusher),
) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	counts := map[string]int{}
	count := func(key string) int {
		mu.Lock()
		defer mu.Unlock()
		counts[key]++
		return counts[key]
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		defer func() {
			fmt.Fprint(w, "data: [DONE]\n\n")
			f.Flush()
		}()

		if !isWorkerSystem(req.Messages) {
			orch(count("orch"), req, r, w, f)
			return
		}
		worker(count("worker:"+workerTag(req.Messages)), req, r, workerTag(req.Messages), w, f)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// workerTag mengambil tag dari objective "M3:<tag>|..." di system prompt.
func workerTag(msgs []llm.Message) string {
	sys := ""
	for _, m := range msgs {
		if m.Role == llm.RoleSystem {
			sys = m.Content
			break
		}
	}
	i := strings.Index(sys, "M3:")
	if i < 0 {
		return "unknown"
	}
	rest := sys[i+3:]
	if j := strings.Index(rest, "|"); j >= 0 {
		return rest[:j]
	}
	return "unknown"
}

// streamTextWithFinish menulis jawaban final.
func streamTextWithFinish(w http.ResponseWriter, f http.Flusher, text string) {
	c, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{{
			"delta":         map[string]any{"content": text},
			"finish_reason": "stop",
		}},
	})
	fmt.Fprintf(w, "data: %s\n\n", c)
	f.Flush()
}

// blockUntilRelease memblock handler sampai test melepas atau request
// di-cancel — mensimulasikan worker yang sedang menunggu LLM tanpa batas.
func blockUntilRelease(r *http.Request, release chan struct{}) {
	select {
	case <-r.Context().Done():
	case <-release:
	}
}

// allAgentIDs mengumpulkan semua agent_id yang muncul di hasil tool (urut).
func allAgentIDs(msgs []llm.Message) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range msgs {
		if m.Role != llm.RoleTool {
			continue
		}
		for _, id := range agIDRe.FindAllString(m.Content, -1) {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out
}

func lastUser(req llm.Request) string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == llm.RoleUser {
			return req.Messages[i].Content
		}
	}
	return ""
}

func lastAgentIDIn(text string) string {
	all := agIDRe.FindAllString(text, -1)
	if len(all) == 0 {
		return ""
	}
	return all[len(all)-1]
}

// waitAgentsTerminal menunggu semua agen ber-id ini mencapai status terminal.
// (Berbeda dari testutil.WaitTerminal yang menunggu baris task di SQLite.)
func waitAgentsTerminal(t *testing.T, db *store.DB, ids ...string) []store.Agent {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		rows := make([]store.Agent, 0, len(ids))
		allDone := true
		for _, id := range ids {
			a, err := db.GetAgent(context.Background(), id)
			if err != nil {
				t.Fatalf("GetAgent %s: %v", id, err)
			}
			rows = append(rows, a)
			allDone = allDone && a.Terminal()
		}
		if allDone {
			return rows
		}
		if time.Now().After(deadline) {
			t.Fatalf("agent tidak terminal dalam 10s: %v", ids)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitWorkersByTag adalah findWorkersByTag yang MENUNGGU sampai `want` worker
// dengan tag muncul, dengan deadline.
//
// Why: baris worker tidak lahir bersamaan dengan kembalinya rt.Send.
// Orchestrator me-spawn root saat turn-nya, tapi leaf baru lahir setelah root
// worker menyelesaikan putaran LLM pertama — satu round-trip HTTP penuh ke mock
// server. Query sekali langsung setelah Send karena itu berlomba dengan
// goroutine tersebut, dan di bawah beban CI paralel SERING kalah
// ("pohon tidak lengkap: root=1 leaf=0"). Jadi polling, jangan asumsikan.
func waitWorkersByTag(t *testing.T, db *store.DB, convID, tag string, want int) []store.Agent {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		rows := findWorkersByTag(t, db, convID, tag)
		if len(rows) == want {
			return rows
		}
		if time.Now().After(deadline) {
			t.Fatalf("worker ber-tag %q: %d baris dalam 30s, ingin %d", tag, len(rows), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// findWorkersByTag mengambil baris worker yang objective-nya mengandung tag.
func findWorkersByTag(t *testing.T, db *store.DB, convID, tag string) []store.Agent {
	t.Helper()
	agents, err := db.ListAgentsByConversation(context.Background(), convID)
	if err != nil {
		t.Fatalf("ListAgentsByConversation: %v", err)
	}
	var out []store.Agent
	for _, a := range agents {
		if a.Role == store.AgentRoleWorker && strings.Contains(a.Objective, tag) {
			out = append(out, a)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// 1. Drift test: setiap operasi multi-agent harus dikenali gateway
// ---------------------------------------------------------------------------

// TestAgentOpNamesAreRecognised mencegah loop §2b versi multi-agent: kalau
// operasi baru ditambahkan ke AgentOpTools tapi lupa didaftarkan di
// gateway.isAgentOp, Execute menolaknya sebagai "unknown tool" meski
// runtime hidup — dan model tidak punya jalan keluar dari situ.
func TestAgentOpNamesAreRecognised(t *testing.T) {
	for _, tool := range AgentOpTools() {
		if !gateway.IsAgentOp(tool.Name) {
			t.Errorf("operasi %q ada di AgentOpTools tapi tidak dikenali gateway.IsAgentOp", tool.Name)
		}
	}
	for _, name := range []string{"agent_spawn", "agent_send", "agent_collect"} {
		if !gateway.IsAgentOp(name) {
			t.Errorf("operasi inti M-2 %q tidak dikenali — daftar gateway rusak", name)
		}
	}
}

// ---------------------------------------------------------------------------
// 2. Konteks giliran per worker: sub-spawn parenting ke worker
// ---------------------------------------------------------------------------

// TestWorkerSpawnParentsToWorker adalah test inti M-3: worker yang memanggil
// agent_spawn harus menjadi parent anaknya — bukan orchestrator. Di M-2,
// identitas pemanggil dibaca dari variabel global turnCtx sehingga sub-spawn
// salah parent, dan sub-orkestrasi tidak berfungsi.
//
// Urutan dibuat deterministik: root worker memblock di turn keduanya sampai
// leaf terminal — kalau tidak, root bisa selesai lebih dulu dan (sesuai
// invarian cancel-tree) membunuh leaf yang masih jalan.
func TestWorkerSpawnParentsToWorker(t *testing.T) {
	release := make(chan struct{})
	var releaseOnce sync.Once
	closeRelease := func() { releaseOnce.Do(func() { close(release) }) }
	defer closeRelease()

	srv := m3Serve(t,
		func(n int, req llm.Request, _ *http.Request, w http.ResponseWriter, f http.Flusher) {
			switch n {
			case 1:
				streamToolCall(w, f, "c1", "agent_spawn", map[string]any{
					"objective": "M3:root|Do part A, including any sub-work you need.",
					"role":      "scout",
				})
			default:
				streamTextWithFinish(w, f, "orchestrator selesai.")
			}
		},
		func(n int, req llm.Request, _ *http.Request, tag string, w http.ResponseWriter, f http.Flusher) {
			switch tag {
			case "root":
				switch n {
				case 1:
					streamToolCall(w, f, "w1c1", "agent_spawn", map[string]any{
						"objective": "M3:leaf|Do part B as the sub-task.",
						"role":      "scout",
					})
				default:
					// Tunggu leaf selesai — mensimulasikan worker yang
					// benar: collect anak dulu, baru menyelesaikan loop.
					<-release
					streamTextWithFinish(w, f, "root worker selesai.")
				}
			case "leaf":
				switch n {
				case 1:
					streamToolCall(w, f, "w2c1", "workspace_info", map[string]any{})
				default:
					streamTextWithFinish(w, f, "leaf worker selesai.")
				}
			default:
				streamTextWithFinish(w, f, "worker tak dikenal.")
			}
		})

	rt, db, _, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)
	if err := rt.Send(context.Background(), convID, "delegate", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}

	// Orchestrator sudah selesai; worker hidup melewati giliran (Without-
	// Cancel). Tunggu leaf terminal di DB, lalu lepas root.
	leafDeadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(leafDeadline) {
		leaf := findWorkersByTag(t, db, convID, "M3:leaf|")
		if len(leaf) == 1 && leaf[0].Terminal() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	leaf := findWorkersByTag(t, db, convID, "M3:leaf|")
	if len(leaf) != 1 || !leaf[0].Terminal() {
		t.Fatalf("leaf tidak terminal: %d baris", len(leaf))
	}
	closeRelease()

	agents, err := db.ListAgentsByConversation(context.Background(), convID)
	if err != nil {
		t.Fatalf("ListAgentsByConversation: %v", err)
	}
	var orchID string
	for _, a := range agents {
		if a.Role == store.AgentRoleOrchestrator && orchID == "" {
			orchID = a.ID
		}
	}
	root := findWorkersByTag(t, db, convID, "M3:root|")
	if len(root) == 0 {
		root = waitWorkersByTag(t, db, convID, "M3:root|", 1)
	}
	if orchID == "" || len(root) != 1 {
		t.Fatalf("pohon tidak lengkap: orch=%q root=%d", orchID, len(root))
	}

	rows := waitAgentsTerminal(t, db, root[0].ID, leaf[0].ID)
	for _, a := range rows {
		if a.Status != store.AgentStatusDone {
			t.Errorf("agent %s status = %s, ingin done", a.ID, a.Status)
		}
	}
	if rows[0].ParentID == nil || *rows[0].ParentID != orchID {
		t.Errorf("root worker parent = %v, ingin orchestrator %q", rows[0].ParentID, orchID)
	}
	if rows[1].ParentID == nil || *rows[1].ParentID != root[0].ID {
		t.Errorf("leaf worker parent = %v, ingin root worker %q — sub-spawn salah parent (M-3 gagal)", rows[1].ParentID, root[0].ID)
	}
}

// TestWorkerFinishCancelsRunningChildren menegakkan separuh lain dari
// invarian cancel-tree: worker yang menyelesaikan loop-nya (selesai normal,
// bukan di-cancel) ikut mengakhiri anak yang masih jalan — laporan parent
// tidak bisa memuat hasil anak yang belum terkumpul, jadi membiarkan anak
// jalan hanya memboroskan token tanpa pengoleksi.
func TestWorkerFinishCancelsRunningChildren(t *testing.T) {
	release := make(chan struct{})
	defer close(release)

	srv := m3Serve(t,
		func(n int, req llm.Request, _ *http.Request, w http.ResponseWriter, f http.Flusher) {
			switch n {
			case 1:
				streamToolCall(w, f, "c1", "agent_spawn", map[string]any{
					"objective": "M3:kroot|Spawn child, then finish without collecting.",
					"role":      "scout",
				})
			default:
				streamTextWithFinish(w, f, "root selesai begitu saja.")
			}
		},
		func(n int, req llm.Request, r *http.Request, tag string, w http.ResponseWriter, f http.Flusher) {
			switch tag {
			case "kroot":
				switch n {
				case 1:
					streamToolCall(w, f, "w1c1", "agent_spawn", map[string]any{
						"objective": "M3:kleaf|Long sub-task.",
						"role":      "scout",
					})
				default:
					streamTextWithFinish(w, f, "root selesai.")
				}
			case "kleaf":
				blockUntilRelease(r, release)
			}
		})

	rt, db, _, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)
	if err := rt.Send(context.Background(), convID, "go", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}

	root := waitWorkersByTag(t, db, convID, "M3:kroot|", 1)
	leaf := waitWorkersByTag(t, db, convID, "M3:kleaf|", 1)

	// Root selesai normal → leaf yang masih memblock harus terbawa
	// canceled oleh cancel ctx root.
	rows := waitAgentsTerminal(t, db, root[0].ID, leaf[0].ID)
	if rows[0].Status != store.AgentStatusDone {
		t.Errorf("root status = %s, ingin done", rows[0].Status)
	}
	if rows[1].Status != store.AgentStatusCanceled {
		t.Errorf("leaf status = %s, ingin canceled (anak tidak boleh melampaui parent-nya)", rows[1].Status)
	}
}

// ---------------------------------------------------------------------------
// 3. Spawn paralel: cap 10, worker berjalan bersamaan
// ---------------------------------------------------------------------------

// TestParallelSpawnsRunConcurrently membuktikan dua hal sekaligus: (a) cap
// M-3 membolehkan >1 worker hidup bersamaan (di M-2, spawn kedua pasti
// ditolak dan test ini gagal di asersi jumlah worker), dan (b) worker yang
// di-spawn benar-benar berjalan BERSAMAAN — turn pertama ketiganya di-barrier
// sampai ketiganya tiba, jadi kalau salah satu tidak pernah start, test
// timeout.
func TestParallelSpawnsRunConcurrently(t *testing.T) {
	const workers = 3

	var mu sync.Mutex
	arrived := 0
	allArrived := make(chan struct{})

	srv := m3Serve(t,
		func(n int, req llm.Request, _ *http.Request, w http.ResponseWriter, f http.Flusher) {
			switch {
			case n >= 1 && n <= workers:
				streamToolCall(w, f, fmt.Sprintf("spawn%d", n), "agent_spawn", map[string]any{
					"objective": fmt.Sprintf("M3:par%d|Scan subnet %d.", n, n),
					"role":      "scout",
				})
			case n <= 2*workers:
				ids := allAgentIDs(req.Messages)
				if len(ids) < n-workers {
					t.Errorf("collect ke-%d: hanya %d agent_id terlihat", n, len(ids))
					streamTextWithFinish(w, f, "gagal")
					return
				}
				streamToolCall(w, f, fmt.Sprintf("collect%d", n), "agent_collect",
					map[string]any{"agent_id": ids[n-workers-1]})
			default:
				streamTextWithFinish(w, f, "semua hasil terkumpul.")
			}
		},
		func(n int, req llm.Request, _ *http.Request, tag string, w http.ResponseWriter, f http.Flusher) {
			switch n {
			case 1:
				// Barrier: ketiga worker harus tiba di sini BERSAMAAN.
				mu.Lock()
				arrived++
				if arrived == workers {
					close(allArrived)
				}
				mu.Unlock()
				select {
				case <-allArrived:
				case <-time.After(30 * time.Second):
					// 30s: barrier, bukan gate — hanya timeout benchmark
					// CI yang lambat.
					t.Error("worker tidak semua tiba — tidak benar-benar paralel")
				}
				streamToolCall(w, f, tag+"-tool", "workspace_info", map[string]any{})
			default:
				streamTextWithFinish(w, f, "worker "+tag+" selesai.")
			}
		})

	rt, db, _, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)
	if err := rt.Send(context.Background(), convID, "scan all subnets", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}

	agents, err := db.ListAgentsByConversation(context.Background(), convID)
	if err != nil {
		t.Fatalf("ListAgentsByConversation: %v", err)
	}
	var orchID string
	var workerRows []store.Agent
	for _, a := range agents {
		if a.Role == store.AgentRoleOrchestrator && orchID == "" {
			orchID = a.ID
			continue
		}
		if a.Role == store.AgentRoleWorker {
			workerRows = append(workerRows, a)
		}
	}
	if len(workerRows) != workers {
		t.Fatalf("worker rows = %d, ingin %d — spawn ditolak cap? (M-2 cap=1 pasti gagal di sini)", len(workerRows), workers)
	}
	ids := make([]string, 0, workers)
	for _, w := range workerRows {
		ids = append(ids, w.ID)
		if w.ParentID == nil || *w.ParentID != orchID {
			t.Errorf("worker %s parent = %v, ingin %q", w.ID, w.ParentID, orchID)
		}
	}
	rows := waitAgentsTerminal(t, db, ids...)
	for _, a := range rows {
		if a.Status != store.AgentStatusDone {
			t.Errorf("worker %s status = %s, ingin done", a.ID, a.Status)
		}
	}
}

// TestConcurrentSpawnsRespectCap menegakkan cap di bawah race: 20 spawn
// bersamaan pada cap 10 harus menghasilkan TEPAT 10 baris worker — bukan
// 11, bukan 12. Tanpa spawnMu, dua goroutine yang sama-sama membaca
// "active = 9" membuat baris ke-11 lolos.
func TestConcurrentSpawnsRespectCap(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	convID := newTestConv(t, db)
	rt := New(gateway.New(db, nil, taskmgr.New(db, d, nil), nil), db,
		func(context.Context) (*llm.Client, error) {
			// Client menunjuk port mati. Catatan penting: connection-refused
			// adalah error TRANSIENT bagi lapisan retry — worker TIDAK mati
			// seketika, ia mencoba ulang ~35 detik. Test ini menutup worker
			// eksplisit di akhir (StopTurn + waitTerminal), bukan
			// mengandalkan "gagal cepat"; test fokus pada cap, bukan isi LLM.
			return llm.New(llm.Config{BaseURL: "http://127.0.0.1:1", Model: "mock"}), nil
		}, nil, nil)

	orchID, err := rt.beginTurn(context.Background(), convID)
	if err != nil {
		t.Fatalf("beginTurn: %v", err)
	}
	caller := agentCaller{ConvID: convID, AgentID: orchID, Orchestrator: true}

	const attempts = 20
	var wg sync.WaitGroup
	errs := make(chan error, attempts)
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _, err := rt.Op(withAgentCaller(context.Background(), caller), "agent_spawn", map[string]any{
				"objective": fmt.Sprintf("race worker %d", i), "role": "scout",
			})
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)

	rejected := 0
	for err := range errs {
		rejected++
		if !strings.Contains(err.Error(), "batas") {
			t.Errorf("penolakan bukan karena cap: %v", err)
		}
	}
	if rejected != attempts-MaxConcurrentWorkers {
		t.Errorf("ditolak %d, ingin %d (attempts - cap)", rejected, attempts-MaxConcurrentWorkers)
	}

	// Baris worker yang TERBENTUK harus tepat cap — baris ke-11 yang lolos
	// race tidak bisa ditarik balik setelah goroutine jalan.
	agents, err := db.ListAgentsByConversation(context.Background(), convID)
	if err != nil {
		t.Fatalf("ListAgentsByConversation: %v", err)
	}
	spawned := 0
	workerIDs := make([]string, 0, len(agents))
	for _, a := range agents {
		if a.Role == store.AgentRoleWorker {
			spawned++
			workerIDs = append(workerIDs, a.ID)
		}
	}
	if spawned != MaxConcurrentWorkers {
		t.Errorf("worker rows = %d, ingin tepat %d — cap dilanggar oleh race", spawned, MaxConcurrentWorkers)
	}

	// WAJIB: worker ini masih hidup (retry transient ~35 dtk ke port mati).
	// Tanpa join di sini goroutine-nya bocor ke test berikutnya dan berlomba
	// dengan test yang menulis global backoff (streamOuterBackoff /
	// llm.InnerRetryBackoff) — persis race yang tertangkap CI. StopTurn
	// membatalkan ctx worker (rantai cancel giliran sengaja diputus di
	// opSpawn), waitTerminal memastikan barisnya sudah terminal — titik di
	// mana goroutine runWorker selesai.
	if err := rt.StopTurn(context.Background(), convID); err != nil {
		t.Fatalf("StopTurn: %v", err)
	}
	waitAgentsTerminal(t, db, workerIDs...)
}

// ---------------------------------------------------------------------------
// 4. Cancel tree
// ---------------------------------------------------------------------------

// TestCancelTreeKillsDescendants: membatalkan worker juga membatalkan
// seluruh sub-pohonnya. Mekanismenya: ctx anak diturunkan dari ctx worker
// (jalur sub-spawn TIDAK memakai WithoutCancel), berbeda dari jalur
// orchestrator yang memang diputus agar worker hidup melewati akhir giliran.
func TestCancelTreeKillsDescendants(t *testing.T) {
	release := make(chan struct{})
	defer close(release) // harus jalan SEBELUM srv.Close dari t.Cleanup

	rootSeen := make(chan struct{}, 1)
	leafSeen := make(chan struct{}, 1)

	srv := m3Serve(t,
		func(n int, req llm.Request, r *http.Request, w http.ResponseWriter, f http.Flusher) {
			switch n {
			case 1:
				streamToolCall(w, f, "c1", "agent_spawn", map[string]any{
					"objective": "M3:croot|Spawn sub-work then keep going.",
					"role":      "scout",
				})
			default:
				streamTextWithFinish(w, f, "orchestrator selesai.")
			}
		},
		func(n int, req llm.Request, r *http.Request, tag string, w http.ResponseWriter, f http.Flusher) {
			switch tag {
			case "croot":
				switch n {
				case 1:
					streamToolCall(w, f, "w1c1", "agent_spawn", map[string]any{
						"objective": "M3:cleaf|Sub-task.",
						"role":      "scout",
					})
				default:
					select {
					case rootSeen <- struct{}{}:
					default:
					}
					blockUntilRelease(r, release)
				}
			case "cleaf":
				select {
				case leafSeen <- struct{}{}:
				default:
				}
				blockUntilRelease(r, release)
			}
		})

	rt, db, _, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)
	if err := rt.Send(context.Background(), convID, "go", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}

	// Leaf dibuat oleh ROOT WORKER (bukan orchestrator) — barisnya bisa
	// muncul belakangan; POLL, jangan asumsikan sudah ada saat Send kembali.
	var root, leaf []store.Agent
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		root = findWorkersByTag(t, db, convID, "M3:croot|")
		leaf = findWorkersByTag(t, db, convID, "M3:cleaf|")
		if len(root) == 1 && len(leaf) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(root) != 1 || len(leaf) != 1 {
		t.Fatalf("pohon tidak lengkap: root=%d leaf=%d", len(root), len(leaf))
	}

	// Tunggu kedua worker benar-benar sedang memblock di turn LLM-nya,
	// supaya cancel yang kita kirim pasti mengenai goroutine yang hidup.
	for _, ch := range []chan struct{}{rootSeen, leafSeen} {
		select {
		case <-ch:
		case <-time.After(10 * time.Second):
			t.Fatal("worker tidak pernah sampai turn blocking")
		}
	}

	if err := rt.CancelAgent(context.Background(), root[0].ID); err != nil {
		t.Fatalf("CancelAgent: %v", err)
	}

	rows := waitAgentsTerminal(t, db, root[0].ID, leaf[0].ID)
	if rows[0].Status != store.AgentStatusCanceled {
		t.Errorf("root status = %s, ingin canceled", rows[0].Status)
	}
	if rows[1].Status != store.AgentStatusCanceled {
		t.Errorf("leaf status = %s, ingin canceled — sub-pohon tidak ikut mati (cancel tree bocor)", rows[1].Status)
	}

	// Cancel ulang pada agen terminal harus ditolak, bukan noop diam.
	if err := rt.CancelAgent(context.Background(), root[0].ID); err == nil {
		t.Error("CancelAgent pada agen terminal seharusnya error")
	}
}

// TestStopTurnCancelsWorkers: tombol Stop membatalkan giliran DAN semua
// worker yang masih hidup — meski rantai cancel giliran→worker sengaja
// diputus (worker hidup melewati akhir giliran).
func TestStopTurnCancelsWorkers(t *testing.T) {
	release := make(chan struct{})
	defer close(release)

	workerSeen := make(chan struct{}, 1)

	srv := m3Serve(t,
		func(n int, req llm.Request, r *http.Request, w http.ResponseWriter, f http.Flusher) {
			switch n {
			case 1:
				streamToolCall(w, f, "c1", "agent_spawn", map[string]any{
					"objective": "M3:stopp|Long work.", "role": "scout",
				})
			default:
				blockUntilRelease(r, release)
			}
		},
		func(n int, req llm.Request, r *http.Request, tag string, w http.ResponseWriter, f http.Flusher) {
			select {
			case workerSeen <- struct{}{}:
			default:
			}
			blockUntilRelease(r, release)
		})

	rt, db, emit, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)

	done := make(chan error, 1)
	go func() { done <- rt.Send(context.Background(), convID, "go", nil) }()

	workers := findWorkersByTag(t, db, convID, "M3:stopp|")
	deadline := time.Now().Add(10 * time.Second)
	for len(workers) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		workers = findWorkersByTag(t, db, convID, "M3:stopp|")
	}
	if len(workers) != 1 {
		t.Fatalf("worker rows = %d, ingin 1", len(workers))
	}
	select {
	case <-workerSeen:
	case <-time.After(10 * time.Second):
		t.Fatal("worker tidak pernah sampai turn blocking")
	}

	if err := rt.StopTurn(context.Background(), convID); err != nil {
		t.Fatalf("StopTurn: %v", err)
	}

	select {
	case <-done:
		// Send kembali (turn dihentikan).
	case <-time.After(10 * time.Second):
		t.Fatal("Send tidak kembali setelah StopTurn")
	}

	// Cancel itu async: worker goroutine butuh sejenak untuk mengamati ctx
	// yang cancel lalu menulis statusnya — jadi POLL, bukan cek sekali.
	rows := waitAgentsTerminal(t, db, workers[0].ID)
	if rows[0].Status != store.AgentStatusCanceled {
		t.Errorf("worker status = %s, ingin canceled setelah StopTurn", rows[0].Status)
	}
	if emit.count("chat:done") == 0 {
		t.Error("chat:done tidak dipancarkan setelah Stop")
	}
	// Riwayat parsial turn harus tetap tersimpan meski ctx turn sudah
	// dibatalkan — Stop tidak boleh menghapus apa yang sudah mengalir.
	msgs, err := db.ListMessages(context.Background(), convID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	hasPartial := false
	for _, m := range msgs {
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			hasPartial = true
		}
	}
	if !hasPartial {
		t.Error("parsial tool call turn tidak tersimpan setelah Stop")
	}
}

// TestCancelAgentWithoutRuntime: baris aktif tanpa goroutine hidup (sisa
// restart) harus bisa dibatalkan lewat jalur fallback — statusnya ditulis
// terminal supaya budget aktifnya lepas.
func TestCancelAgentWithoutRuntime(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	convID := newTestConv(t, db)
	mustAgent(t, db, "ag_orphan", convID, store.AgentRoleWorker, store.AgentStatusRunning)
	rt := New(gateway.New(db, nil, taskmgr.New(db, d, nil), nil), db,
		func(context.Context) (*llm.Client, error) { return nil, nil }, nil, nil)

	if err := rt.CancelAgent(context.Background(), "ag_orphan"); err != nil {
		t.Fatalf("CancelAgent: %v", err)
	}
	a, err := db.GetAgent(context.Background(), "ag_orphan")
	if err != nil {
		t.Fatalf("GetAgent: %v", err)
	}
	if a.Status != store.AgentStatusCanceled {
		t.Errorf("status = %s, ingin canceled", a.Status)
	}
}

// ---------------------------------------------------------------------------
// 5. agent_ask
// ---------------------------------------------------------------------------

// TestAgentAskRoundTrip: orchestrator bertanya, worker menjawab lewat
// agent_send, ask BLOK sampai jawabannya tiba dan menyodorkannya sebagai
// hasil tool — sinkron, beda dengan agent_send.
//
// Urutan yang diuji: worker memblock di turn pertamanya sampai pertanyaan
// BENAR-BENAR ada di mailbox-nya (di-DB), lalu menjawab — jadi jawaban tidak
// mungkin menyusul lebih dulu karena timing.
func TestAgentAskRoundTrip(t *testing.T) {
	proceed := make(chan struct{})

	srv := m3Serve(t,
		func(n int, req llm.Request, _ *http.Request, w http.ResponseWriter, f http.Flusher) {
			switch n {
			case 1:
				streamToolCall(w, f, "c1", "agent_spawn", map[string]any{
					"objective": "M3:askw|Hold the data, answer questions.", "role": "analyst",
				})
			case 2:
				ids := allAgentIDs(req.Messages)
				if len(ids) == 0 {
					t.Error("ask: tidak ada agent_id di konteks")
					streamTextWithFinish(w, f, "gagal")
					return
				}
				streamToolCall(w, f, "c2", "agent_ask", map[string]any{
					"agent_id": ids[0], "question": "What is the answer?",
				})
			default:
				// Jawaban harus sampai ke orchestrator via hasil agent_ask.
				saw := false
				for _, m := range req.Messages {
					if m.Role == llm.RoleTool && strings.Contains(m.Content, "42") {
						saw = true
					}
				}
				if !saw {
					t.Error("jawaban agent_ask tidak sampai di konteks orchestrator")
				}
				streamTextWithFinish(w, f, "jawabannya 42, sesuai ask.")
			}
		},
		func(n int, req llm.Request, _ *http.Request, tag string, w http.ResponseWriter, f http.Flusher) {
			switch n {
			case 1:
				// Tunggu test melepas — pertanyaan sudah di mailbox.
				<-proceed
				streamToolCall(w, f, "w1c1", "workspace_info", map[string]any{})
			case 2:
				// QUESTION sudah di-drain di awal iterasi (muncul sebagai
				// pesan user terakhir). Jawab ke orchestrator.
				q := lastUser(req)
				if !strings.Contains(q, "QUESTION FROM") {
					t.Errorf("iterasi 2 tanpa QUESTION di konteks: %q", q)
					streamTextWithFinish(w, f, "tanpa pertanyaan")
					return
				}
				streamToolCall(w, f, "w1c2", "agent_send", map[string]any{
					"agent_id": lastAgentIDIn(q), "text": "The answer is 42.",
				})
			default:
				streamTextWithFinish(w, f, "worker selesai.")
			}
		})

	rt, db, _, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)

	done := make(chan error, 1)
	go func() { done <- rt.Send(context.Background(), convID, "tanya worker", nil) }()

	// Tunggu worker ada, lalu tunggu pertanyaan benar-benar masuk
	// mailbox-nya (opAsk di orchestrator sedang berjalan saat itu).
	workers := findWorkersByTag(t, db, convID, "M3:askw|")
	deadline := time.Now().Add(10 * time.Second)
	for len(workers) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		workers = findWorkersByTag(t, db, convID, "M3:askw|")
	}
	if len(workers) != 1 {
		t.Fatalf("worker rows = %d, ingin 1", len(workers))
	}
	deadline = time.Now().Add(10 * time.Second)
	questionIn := false
	for time.Now().Before(deadline) {
		msgs, err := db.ListAgentMessages(context.Background(), workers[0].ID, 50)
		if err == nil {
			for _, m := range msgs {
				if m.Kind == store.AgentMsgQuestion {
					questionIn = true
				}
			}
		}
		if questionIn {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !questionIn {
		t.Fatal("pertanyaan tidak pernah masuk mailbox worker")
	}
	close(proceed)

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Send timeout — agent_ask tidak kembali")
	}

	// Join worker: ia mengirim jawaban di iterasi 2 tapi loop-nya belum
	// berakhir. Kalau test kembali sekarang, cleanup menutup mock server
	// saat worker masih di iterasi 3 — koneksi putus → retry transient →
	// goroutine bocor ke test berikutnya (kelas race yang sama dengan
	// TestConcurrentSpawnsRespectCap).
	waitAgentsTerminal(t, db, workers[0].ID)
}

// TestAgentAskToTerminalTargetFails: bertanya ke worker yang sudah selesai
// harus error yang mengarahkan ke agent_collect — bukan menunggu 90 detik
// untuk agen yang sudah mati.
func TestAgentAskToTerminalTargetFails(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	convID := newTestConv(t, db)
	mustAgent(t, db, "ag_orch", convID, store.AgentRoleOrchestrator, store.AgentStatusRunning)
	mustAgent(t, db, "ag_dead", convID, store.AgentRoleWorker, store.AgentStatusDone)
	rt := New(gateway.New(db, nil, taskmgr.New(db, d, nil), nil), db,
		func(context.Context) (*llm.Client, error) { return nil, nil }, nil, nil)
	caller := agentCaller{ConvID: convID, AgentID: "ag_orch", Orchestrator: true}

	start := time.Now()
	_, _, err = rt.Op(withAgentCaller(context.Background(), caller), "agent_ask", map[string]any{
		"agent_id": "ag_dead", "question": "halo?",
	})
	if err == nil {
		t.Fatal("ask ke agen terminal harus error")
	}
	if !strings.Contains(err.Error(), "agent_collect") {
		t.Errorf("error tidak mengarahkan ke agent_collect: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("ask ke agen terminal terlalu lama: %v", time.Since(start))
	}
}

// TestAgentAskSelfFails: tidak bisa bertanya ke diri sendiri (deadlock
// pasti kalau dibiarkan).
func TestAgentAskSelfFails(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	convID := newTestConv(t, db)
	mustAgent(t, db, "ag_orch", convID, store.AgentRoleOrchestrator, store.AgentStatusRunning)
	rt := New(gateway.New(db, nil, taskmgr.New(db, d, nil), nil), db,
		func(context.Context) (*llm.Client, error) { return nil, nil }, nil, nil)
	caller := agentCaller{ConvID: convID, AgentID: "ag_orch", Orchestrator: true}

	_, _, err = rt.Op(withAgentCaller(context.Background(), caller), "agent_ask", map[string]any{
		"agent_id": "ag_orch", "question": "hello me?",
	})
	if err == nil {
		t.Fatal("ask ke diri sendiri harus ditolak")
	}
}

// ---------------------------------------------------------------------------
// 6. broadcast
// ---------------------------------------------------------------------------

// TestBroadcastReachesActiveWorkers: broadcast orchestrator sampai ke semua
// worker aktif — masing-masing membacanya di iterasi berikutnya. Worker
// diblok di turn pertamanya sampai broadcast tercatat di mailbox, supaya
// urutannya deterministik (worker cepat bisa selesai sebelum broadcast dan
// jadi tidak menerima apa pun).
func TestBroadcastReachesActiveWorkers(t *testing.T) {
	proceed := make(chan struct{})
	var seenMu sync.Mutex
	seenBy := map[string]bool{}

	srv := m3Serve(t,
		func(n int, req llm.Request, _ *http.Request, w http.ResponseWriter, f http.Flusher) {
			switch {
			case n <= 2:
				streamToolCall(w, f, fmt.Sprintf("spawn%d", n), "agent_spawn", map[string]any{
					"objective": fmt.Sprintf("M3:bc%d|Work on item %d.", n, n),
					"role":      "scout",
				})
			case n == 3:
				streamToolCall(w, f, "bc", "broadcast", map[string]any{
					"text": "NEW CONSTRAINT: only report findings from the last hour.",
				})
			default:
				streamTextWithFinish(w, f, "selesai.")
			}
		},
		func(n int, req llm.Request, _ *http.Request, tag string, w http.ResponseWriter, f http.Flusher) {
			switch n {
			case 1:
				<-proceed // broadcast sudah di mailbox sebelum lanjut
				streamToolCall(w, f, tag+"-tool", "workspace_info", map[string]any{})
			default:
				if strings.Contains(lastUser(req), "NEW CONSTRAINT") {
					seenMu.Lock()
					seenBy[tag] = true
					seenMu.Unlock()
				}
				streamTextWithFinish(w, f, "worker "+tag+" selesai.")
			}
		})

	rt, db, _, _ := newM2Runtime(t, srv)
	convID := newTestConv(t, db)
	if err := rt.Send(context.Background(), convID, "go", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}

	// Broadcast sudah terjadi (Send selesai melewatinya); tunggu dua pesan
	// tercatat, lalu lepas kedua worker.
	deadline := time.Now().Add(10 * time.Second)
	count := func() int {
		n := 0
		for _, tag := range []string{"M3:bc1|", "M3:bc2|"} {
			for _, w := range findWorkersByTag(t, db, convID, tag) {
				msgs, _ := db.ListAgentMessages(context.Background(), w.ID, 50)
				for _, m := range msgs {
					if strings.Contains(m.Content, "NEW CONSTRAINT") {
						n++
					}
				}
			}
		}
		return n
	}
	for time.Now().Before(deadline) {
		if count() == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := count(); got != 2 {
		t.Fatalf("pesan broadcast di mailbox worker = %d, ingin 2", got)
	}
	close(proceed)

	rows := waitAgentsTerminal(t, db,
		waitWorkersByTag(t, db, convID, "M3:bc1|", 1)[0].ID,
		waitWorkersByTag(t, db, convID, "M3:bc2|", 1)[0].ID,
	)
	for _, a := range rows {
		if a.Status != store.AgentStatusDone {
			t.Errorf("worker %s status = %s, ingin done", a.ID, a.Status)
		}
	}
	seenMu.Lock()
	defer seenMu.Unlock()
	for _, tag := range []string{"bc1", "bc2"} {
		if !seenBy[tag] {
			t.Errorf("worker %s tidak melihat broadcast di konteksnya", tag)
		}
	}
}

// TestBroadcastSkipsSelfAndTerminal: broadcast dari worker tidak dikirim ke
// dirinya sendiri dan tidak ke agen yang sudah terminal (mailboxnya tidak
// akan dibaca lagi).
func TestBroadcastSkipsSelfAndTerminal(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	convID := newTestConv(t, db)
	mustAgent(t, db, "ag_orch", convID, store.AgentRoleOrchestrator, store.AgentStatusRunning)
	mustAgent(t, db, "ag_me", convID, store.AgentRoleWorker, store.AgentStatusRunning)
	mustAgent(t, db, "ag_dead", convID, store.AgentRoleWorker, store.AgentStatusDone)
	rt := New(gateway.New(db, nil, taskmgr.New(db, d, nil), nil), db,
		func(context.Context) (*llm.Client, error) { return nil, nil }, nil, nil)

	ctx := withAgentCaller(context.Background(), agentCaller{AgentID: "ag_me", ConvID: convID})
	sum, _, err := rt.Op(ctx, "broadcast", map[string]any{"text": "halo semua"})
	if err != nil {
		t.Fatalf("broadcast: %v", err)
	}
	if sum.Counters["recipients"] != 1 {
		t.Fatalf("recipients = %d, ingin 1 (hanya orchestrator)", sum.Counters["recipients"])
	}
	msgs, _ := db.ListAgentMessages(context.Background(), "ag_orch", 50)
	if len(msgs) != 1 || msgs[0].Content != "halo semua" {
		t.Errorf("mailbox orchestrator = %+v, ingin 1 pesan", msgs)
	}
	if msgs2, _ := db.ListAgentMessages(context.Background(), "ag_me", 50); len(msgs2) != 0 {
		t.Errorf("broadcast balik ke pengirim: %+v", msgs2)
	}
}

// ---------------------------------------------------------------------------
// 7. resolveCaller
// ---------------------------------------------------------------------------

func TestResolveCallerPrecedence(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	rt := New(gateway.New(db, nil, taskmgr.New(db, d, nil), nil), db,
		func(context.Context) (*llm.Client, error) { return nil, nil }, nil, nil)
	conv, ag := rt.resolveCaller(context.Background())
	if conv != "" || ag != "" {
		t.Errorf("unscoped caller = (%q,%q), want empty identity", conv, ag)
	}

	// Dengan caller identity (worker): identity MENANG — inilah yang
	// mencegah dua worker paralel saling menimpa parent.
	ctx := withAgentCaller(context.Background(), agentCaller{AgentID: "ag_w1", ConvID: "conv_root"})
	conv, ag = rt.resolveCaller(ctx)
	if conv != "conv_root" || ag != "ag_w1" {
		t.Errorf("caller identity = (%q,%q), ingin (conv_root,ag_w1)", conv, ag)
	}
}

// ---------------------------------------------------------------------------
// 8. Gateway: operasi baru lewat jalur dispatch yang sama
// ---------------------------------------------------------------------------

func TestGatewayDispatchesNewAgentOps(t *testing.T) {
	d := t.TempDir()
	db, err := store.Open(filepath.Join(d, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()
	gw := gateway.New(db, nil, taskmgr.New(db, d, nil), nil)

	// Runtime belum terpasang → penolakan harus spesifik (bukan "unknown
	// tool"), untuk KEDUA operasi baru.
	for _, op := range []string{"agent_ask", "broadcast"} {
		args := map[string]any{"agent_id": "ag_x", "question": "q", "text": "t"}
		res := gw.Execute(context.Background(), op, args, "conv", nil)
		if res.Status != "rejected" {
			t.Errorf("%s status = %s, ingin rejected", op, res.Status)
		}
		if !strings.Contains(res.Error, "runtime tidak aktif") {
			t.Errorf("%s error = %q, ingin menyebut runtime tidak aktif", op, res.Error)
		}
	}
}
