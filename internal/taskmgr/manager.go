package taskmgr

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/perf"
	"agent1337/internal/registry"
	"agent1337/internal/runstate"
	"agent1337/internal/store"
)

// EventSink menerima event hasil batching untuk dikirim ke frontend.
// Bridge mengimplementasikannya dengan Wails EventsEmit.
type EventSink interface {
	Emit(event string, payload any)
}

// smartAgentLimit adalah jumlah task yang boleh berjalan bersamaan saat
// mode Smart Agent aktif. Satu task sudah paralel di dalamnya (tiap tool
// punya goroutine per target), jadi satu task aktif adalah titik terendah
// yang masih membuat scan berjalan.
const smartAgentLimit = 1

// smartAgentRefresh adalah seberapa sering setting dibaca ulang. Toggle di
// Settings harus berlaku dalam hitungan detik tanpa restart, tapi membaca
// SQLite tiap tick batching juga tidak ada gunanya.
const smartAgentRefresh = time.Second

// Manager adalah pemilik tunggal eksekusi pekerjaan (PLAN/04 §1).
type Manager struct {
	db        *store.DB
	workspace string
	logger    *slog.Logger
	// workspaceFor me-resolve folder root workspace untuk percakapan
	// terikat proyek (multi-workspace, PLAN/08 post-MVP). Nil = semua
	// task menulis di workspace utama (perilaku lama).
	workspaceFor func(convID string) (string, bool)
	// workspaceForProject resolves project → folder root for Playbook Runs
	// that have no fake conversation (RunID → project_id).
	workspaceForProject func(projectID string) (string, bool)
	runs                *runstate.Service

	mu      sync.Mutex
	tasks   map[string]*Task
	queue   chan *Task
	workers int

	// limMu/limCond menahan task agar jumlah yang BENAR-BENAR berjalan
	// mengikuti limit saat ini. Goroutine worker sendiri boleh lebih
	// banyak: mereka murah (blocked di channel), sedangkan yang mahal
	// adalah task yang sedang menembak jaringan.
	limMu   sync.Mutex
	limCond *sync.Cond
	running int
	// limStopped membangunkan worker yang menunggu slot saat Stop; tanpa
	// ini wg.Wait() menggantung selamanya ketika semua slot terpakai.
	limStopped bool
	// smartAgent di-refresh berkala dari settings (lihat batchLoop), jadi
	// perubahan toggle berlaku tanpa restart.
	smartAgent atomic.Bool

	sink   atomicSink
	wg     sync.WaitGroup
	ctx    context.Context
	cancel context.CancelFunc

	batchStop chan struct{}
	stopOnce  sync.Once

	// gateNotify adalah callback ke runtime agent: setiap task ber-gate
	// yang SELESAI diputuskan (approve→selesai jalan, deny, cancel)
	// dilaporkan, supaya giliran lanjutan bisa disuntikkan ke
	// percakapan. Tanpa ini, "akan berjalan otomatis setelah disetujui"
	// berhenti setengah jalan — task selesai tapi percakapan tidak
	// pernah dilanjutkan. Dipasang sekali dari main sebelum Start; aura
	// mutex-nya sendiri karena callback dibaca dari goroutine worker.
	gateNotifyMu sync.Mutex
	gateNotify   func(GateResolution)

	// externalRunner menjalankan tool non-registry (MCP) setelah
	// disetujui user. Dipasang dari main setelah gateway punya provider
	// MCP; nil = perilaku lama (task MCP ber-gate mati "tool not found").
	externalRunnerMu sync.RWMutex
	externalRunner   ExternalRunner
}

// SetExternalRunner memasang runner untuk tool non-registry (MCP).
// Dipanggil sekali dari main setelah gateway dikonfigurasi.
func (m *Manager) SetExternalRunner(r ExternalRunner) {
	m.externalRunnerMu.Lock()
	m.externalRunner = r
	m.externalRunnerMu.Unlock()
}

// externalRunnerFor membaca runner terpasang (nil-safe).
func (m *Manager) externalRunnerFor() ExternalRunner {
	m.externalRunnerMu.RLock()
	defer m.externalRunnerMu.RUnlock()
	return m.externalRunner
}

// ExternalRunner mengeksekusi task yang tool-nya BUKAN milik fixed
// registry — saat ini hanya tool MCP (mcp_<server>__<tool>). Tanpa hook
// ini, task ber-gate yang disetujui user untuk tool MCP selalu mati di
// runTask dengan "tool not found": taskmgr hanya mengenal registry,
// sedangkan manifest MCP hidup di provider gateway.
//
// Pola dependensi yang sama dengan gateway.MCPProvider: consumer
// (taskmgr) mendeklarasikan interface, owner (gateway) mengimplementasi,
// wiring di main.go. taskmgr tidak pernah mengimpor gateway.
type ExternalRunner interface {
	// RunExternal menjalankan tool non-registry untuk satu task yang
	// sudah disetujui dan menunggu sampai terminal. ev meneruskan
	// log/counter/row ke pipeline task yang sama supaya UI, task.log,
	// dan summary.json tetap satu jalur. Mengembalikan false bila nama
	// tool tidak dikenali runner — pemanggil memakai pesan fallback.
	RunExternal(ctx context.Context, toolName string, in registry.Input, ev registry.Emitter) (registry.Output, bool, error)
}

// GateResolution kabar bahwa satu task ber-gate sudah diputuskan dan
// (bila approved) sudah selesai dijalankan sampai terminal. Diteruskan
// ke runtime agent untuk menyuntikkan giliran lanjutan ke percakapan.
type GateResolution struct {
	TaskID string `json:"taskId"`
	ConvID string `json:"convId"`
	Tool   string `json:"tool"`
	// Approved true = user menyetujui dan task sudah berjalan sampai
	// terminal. False = ditolak/dibatalkan — tidak pernah dieksekusi.
	Approved bool `json:"approved"`
	// Reason alasan penolakan/pembatalan (denied_by_user,
	// approval_timeout, canceled_by_user); kosong bila approved.
	Reason string `json:"reason,omitempty"`
}

// SetGateNotifier memasang callback resolusi gate. Dipanggil sekali
// dari main setelah runtime agent dibuat; nil menonaktifkan notifikasi.
func (m *Manager) SetGateNotifier(fn func(GateResolution)) {
	m.gateNotifyMu.Lock()
	m.gateNotify = fn
	m.gateNotifyMu.Unlock()
}

// notifyGate meneruskan resolusi gate ke callback terpasang. Callback
// dipanggil dari goroutine pemanggil (worker/timer/binding) — kontraknya
// cepat kembali; pekerjaan berat milik penerima.
func (m *Manager) notifyGate(gr GateResolution) {
	m.gateNotifyMu.Lock()
	fn := m.gateNotify
	m.gateNotifyMu.Unlock()
	if fn == nil {
		return
	}
	fn(gr)
}

type atomicSink struct {
	mu   sync.Mutex
	sink EventSink
}

func (a *atomicSink) Set(s EventSink) {
	a.mu.Lock()
	a.sink = s
	a.mu.Unlock()
}

func (a *atomicSink) Get() EventSink {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sink
}

func (m *Manager) emit(event string, payload any) {
	if s := m.sink.Get(); s != nil {
		s.Emit(event, payload)
	}
}

// New membuat manager. Panggil Recover() lalu Start().
func New(db *store.DB, workspace string, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	workers := runtime.NumCPU() / 4
	if workers < 2 {
		workers = 2
	}
	m := &Manager{
		db:        db,
		workspace: workspace,
		logger:    logger,
		tasks:     make(map[string]*Task),
		queue:     make(chan *Task, 128),
		workers:   workers,
		batchStop: make(chan struct{}),
	}
	m.limCond = sync.NewCond(&m.limMu)
	m.runs = runstate.New(db, logger)
	m.runs.SetEmitter(m.emit)
	return m
}

// taskLimit adalah jumlah task yang boleh berjalan bersamaan sekarang.
func (m *Manager) taskLimit() int {
	if m.smartAgent.Load() {
		return smartAgentLimit
	}
	return m.workers
}

// acquire menunggu sampai ada slot eksekusi. Limit dibaca setiap kali
// menunggu, jadi menurunkan limit (mode Smart Agent dinyalakan) langsung
// menahan task berikutnya tanpa memotong task yang sedang jalan.
//
// false berarti manager sedang berhenti: pemanggil tidak boleh menjalankan
// task dan tidak boleh melepas slot (tidak ada yang dipegang).
func (m *Manager) acquire() bool {
	m.limMu.Lock()
	defer m.limMu.Unlock()
	for m.running >= m.taskLimit() {
		if m.limStopped {
			return false
		}
		m.limCond.Wait()
	}
	if m.limStopped {
		return false
	}
	m.running++
	return true
}

func (m *Manager) release() {
	m.limMu.Lock()
	m.running--
	m.limMu.Unlock()
	m.limCond.Broadcast()
}

// refreshSmartAgent membaca ulang setting dan membangunkan worker bila
// limitnya berubah. Task yang sudah berjalan tidak dihentikan — hanya
// gelombang berikutnya yang mengikuti angka baru.
//
// Store dilakukan DI BAWAH limMu: worker mengevaluasi predicate dan
// memanggil Wait di bawah lock yang sama, jadi tanpa ini ada jendela di
// mana perubahan nilai dan Broadcast jatuh sebelum worker sempat tidur —
// wakeup-nya hilang.
func (m *Manager) refreshSmartAgent() {
	next := perf.Enabled(context.Background(), m.db)
	m.limMu.Lock()
	prev := m.smartAgent.Load()
	m.smartAgent.Store(next)
	m.limMu.Unlock()
	if prev != next {
		m.limCond.Broadcast()
	}
}

// SetSink memasang sink event (dipanggil bridge saat Wails startup).
func (m *Manager) SetSink(s EventSink) { m.sink.Set(s) }

// SetWorkspaceResolver memasang resolver conversation → folder root
// workspace proyek (multi-workspace). Aman dipasang sebelum Start;
// dipanggil sekali dari startup app.
func (m *Manager) SetWorkspaceResolver(fn func(convID string) (string, bool)) {
	m.workspaceFor = fn
}

// SetProjectWorkspaceResolver memasang resolver projectID → folder root
// proyek. Dipakai task dari Playbook Run tanpa percakapan (Run → project).
func (m *Manager) SetProjectWorkspaceResolver(fn func(projectID string) (string, bool)) {
	m.workspaceForProject = fn
}

// Start menjalankan worker pool + aggregator batching 200ms. Manager
// membuat cancel turunannya sendiri supaya Stop() selalu bisa
// menghentikan worker tanpa bergantung pada pemanggil men-cancel ctx.
func (m *Manager) Start(ctx context.Context) {
	m.ctx, m.cancel = context.WithCancel(ctx)
	// Baca sekali di awal: tanpa ini, mode yang sudah tersimpan baru
	// berlaku setelah tick refresh pertama, dan task pertama startup
	// berjalan dengan limit penuh.
	m.smartAgent.Store(perf.Enabled(context.Background(), m.db))
	for i := 0; i < m.workers; i++ {
		m.wg.Add(1)
		go m.workerLoop()
	}
	m.wg.Add(1)
	go m.batchLoop()
}

// Stop mematikan worker pool (shutdown aplikasi). Idempotent: aman
// Stop mematikan worker pool (shutdown aplikasi). Idempotent: aman
// dipanggil lebih dari sekali.
//
// Kontrak shutdown: setelah Stop kembali, SEMUA task di memori berstatus
// terminal. Task yang sedang berjalan dibatalkan lewat cancelFn-nya
// (worker sendiri yang menutup statusnya sebelum wg lepas); task yang
// MASIH DI ANTREAN saat consumer mati tidak punya siapa pun — sweep di
// akhir menutupnya sebagai canceled_by_shutdown, supaya DB tidak
// menyimpan baris "queued" yatim yang hanya bisa dibersihkan recovery.
func (m *Manager) Stop() {
	m.stopWithStatus(StatusCanceled, "canceled_by_shutdown")
}

// StopInterrupted dipakai hanya untuk quit paksa oleh user. Statusnya
// failed/interrupted — jujur bahwa pekerjaan tidak selesai, bukan dibatalkan.
func (m *Manager) StopInterrupted() {
	m.stopWithStatus(StatusFailed, "interrupted")
}

func (m *Manager) stopWithStatus(final Status, fail string) {
	m.stopOnce.Do(func() {
		close(m.batchStop)
		if m.cancel != nil {
			m.cancel()
		}
		m.mu.Lock()
		tasks := make([]*Task, 0, len(m.tasks))
		for _, t := range m.tasks {
			tasks = append(tasks, t)
		}
		m.mu.Unlock()
		for _, t := range tasks {
			t.lifecycleMu.Lock()
			if t.GetStatus().Terminal() {
				t.lifecycleMu.Unlock()
				continue
			}
			t.canceling.Store(true)
			fn := t.currentCancelFunc()
			t.lifecycleMu.Unlock()
			if fn != nil {
				fn()
			}
		}
		m.limMu.Lock()
		m.limStopped = true
		m.limMu.Unlock()
		m.limCond.Broadcast()
		m.wg.Wait()
		now := time.Now().Unix()
		for _, t := range tasks {
			t.lifecycleMu.Lock()
			if t.GetStatus().Terminal() {
				t.lifecycleMu.Unlock()
				continue
			}
			if !m.setStatusLocked(t, final, fail, nil, &now) {
				t.lifecycleMu.Unlock()
				continue
			}
			m.finalizeDir(t)
			m.recordTaskFinishedLocked(t, final, fail)
			m.emitStatusLocked(t, final, fail)
			t.lifecycleMu.Unlock()
		}
		// Shutdown ends bounded execution attempts; no Run stays active in
		// a closed process. Startup recovery remains idempotent for crashes.
		_, _ = m.runs.Recover(context.Background())
	})
}

// Submit membuat task baru untuk scanner tool dan memasukkannya ke queue.
// params harus sudah tervalidasi gateway (hostlist ter-expand).
func (m *Manager) Submit(tool *registry.Tool, params map[string]any, convID string) (*Task, error) {
	return m.SubmitExtra(tool, params, convID, nil)
}

// SubmitExtra varian Submit dengan Input.Extra data-only (issue #28) —
// dipakai gateway untuk header sesi; extra tidak pernah dipersist.
func (m *Manager) SubmitExtra(tool *registry.Tool, params map[string]any, convID string, extra map[string]any) (*Task, error) {
	return m.SubmitExtraWithRun(tool, params, convID, "", extra)
}

// SubmitExtraWithRun is SubmitExtra with an explicit Run association.
func (m *Manager) SubmitExtraWithRun(tool *registry.Tool, params map[string]any, convID, runID string, extra map[string]any) (*Task, error) {
	t, err := m.create(tool, params, convID, runID, nil, extra)
	if err != nil {
		return nil, err
	}
	m.emit("task:created", t.SnapshotDTO())
	m.queue <- t
	return t, nil
}

// create membuat task + folder kerja + baris DB tanpa mengantrekan,
// lalu mendaftarkannya di memori. Dipakai Submit (langsung jalan) dan
// SubmitPending (parkir menunggu persetujuan). gate non-nil ditulis ke
// kolom gate_* pada baris INSERT yang sama, supaya tidak ada celah
// "task terlihat di UI tapi gate-nya kosong di DB".
// create membuat task + folder kerja + baris DB tanpa mengantrekan,
// lalu mendaftarkannya di memori. Dipakai Submit (langsung jalan) dan
// SubmitPending (parkir menunggu persetujuan). gate non-nil ditulis ke
func (m *Manager) create(tool *registry.Tool, params map[string]any, convID, runID string, gate *registry.GateVerdict, extra map[string]any) (*Task, error) {
	id := "t_" + ulid.Make().String()
	now := time.Now().Unix()
	date := time.Now().Format("2006-01-02")
	// Multi-workspace (PLAN/08 post-MVP): task milik percakapan yang
	// terikat proyek menulis Results di folder proyeknya — bukti file
	// per klien terpisah total. Playbook Runs without a conversation resolve
	// the project through the Run, still writing inside the project root.
	root := m.workspace
	ctxB := context.Background()
	if m.workspaceFor != nil && convID != "" {
		if ws, ok := m.workspaceFor(convID); ok && ws != "" {
			root = ws
		}
	} else if runID != "" && m.workspaceForProject != nil {
		if run, err := m.db.GetRun(ctxB, runID); err == nil && run.ProjectID != "" {
			if ws, ok := m.workspaceForProject(run.ProjectID); ok && ws != "" {
				root = ws
			}
		}
	}
	workdir := filepath.Join(root, "Results", date, id+".tmp")
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		return nil, fmt.Errorf("taskmgr: create workdir: %w", err)
	}

	projectID := ""
	if runID != "" {
		if run, err := m.db.GetRun(ctxB, runID); err == nil && run.ProjectID != "" {
			projectID = run.ProjectID
		}
	}
	if projectID == "" && convID != "" {
		if conv, err := m.db.GetConversation(ctxB, convID); err == nil {
			projectID = conv.WorkspaceID
		}
	}
	t := newTask(id, tool.Name, tool.Version, convID, runID, projectID, params, workdir, now, extra)
	if gate != nil {
		t.setGate(gate.Level, gate.Reason, gate.Subject)
	}

	row := m.storeTask(t)
	row.ConversationID = convIDPtr(convID)
	if gate != nil {
		row.GateLevel, row.GateReason, row.GateSubject = gate.Level, gate.Reason, gate.Subject
	}
	if err := m.db.CreateTask(ctxB, row); err != nil {
		return nil, err
	}
	if runID != "" {
		m.runs.TaskCreated(ctxB, runID, id, tool.Name)
	}

	m.mu.Lock()
	m.tasks[id] = t
	m.mu.Unlock()
	return t, nil
}

// ApprovalTimeout adalah batas menunggu keputusan user untuk task
// ber-gate. Setelah lewat, task otomatis DITOLAK (bukan dijalankan) —
// default yang aman: tidak ada keputusan = tidak ada persetujuan.
// Var, bukan const, supaya test dapat(memendekkan) batasnya alih-alih
// menunggu lima menit sungguhan. Pola yang sama dengan askTimeout di
// internal/agent/worker.go.
var ApprovalTimeout = 5 * time.Minute

// SubmitPending membuat task ber-gate: task tercatat dan tampil di UI
// dengan status pending_confirmation, tetapi TIDAK masuk queue dan TIDAK
// menjalankan tool sampai Approve() dipanggil (PLAN/11 §2.2).
//
// Params tetap tervalidasi gateway; yang ditahan hanya keputusan user.
func (m *Manager) SubmitPending(tool *registry.Tool, params map[string]any, convID string, req registry.GateVerdict) (*Task, error) {
	return m.SubmitPendingExtra(tool, params, convID, req, nil)
}

// SubmitPendingExtra varian SubmitPending dengan Input.Extra data-only
// (issue #28) — task ber-gate yang membawa header sesi tetap
// menyimpannya di memori saat menunggu persetujuan user.
func (m *Manager) SubmitPendingExtra(tool *registry.Tool, params map[string]any, convID string, req registry.GateVerdict, extra map[string]any) (*Task, error) {
	return m.SubmitPendingExtraWithRun(tool, params, convID, "", req, extra)
}

// SubmitPendingExtraWithRun is SubmitPendingExtra with an explicit Run
// association; pending_gate_count is incremented on the Run.
func (m *Manager) SubmitPendingExtraWithRun(tool *registry.Tool, params map[string]any, convID, runID string, req registry.GateVerdict, extra map[string]any) (*Task, error) {
	t, err := m.create(tool, params, convID, runID, &req, extra)
	if err != nil {
		return nil, err
	}

	// Status diparkir di memori DAN di DB supaya restart tidak
	// resurrected menjadi running.
	ctxB := context.Background()
	t.lifecycleMu.Lock()
	if !m.setStatusLocked(t, StatusPendingConfirmation, "", nil, nil) {
		t.lifecycleMu.Unlock()
		return nil, fmt.Errorf("taskmgr: task %s status %s tidak bisa diparkir", t.ID, t.GetStatus())
	}
	if runID != "" {
		m.runs.PendingGateAdded(ctxB, runID, t.ID, tool.Name)
	}

	m.emit("task:created", t.SnapshotDTO())
	m.emit("task:approval_required", approvalPayload{
		TaskID:  t.ID,
		Tool:    tool.Name,
		Level:   req.Level,
		Reason:  req.Reason,
		Subject: req.Subject,
	})

	// Auto-deny kalau user tidak menjawab (juga menyalakan timer setelah
	// app restart untuk task yang menggantung).
	t.gateMu.Lock()
	t.gateTimer = time.AfterFunc(ApprovalTimeout, func() {
		if err := m.autoDeny(t.ID); err != nil {
			m.logger.Warn("taskmgr: auto-deny approval", "task", t.ID, "err", err)
		}
	})
	t.gateMu.Unlock()
	t.lifecycleMu.Unlock()
	return t, nil
}

// Approve melepas task ber-gate ke antrean eksekusi.
func (m *Manager) Approve(id string) error {
	m.mu.Lock()
	t, ok := m.tasks[id]
	m.mu.Unlock()
	if !ok {
		return errTaskNotFound{id}
	}

	ctxB := context.Background()
	now := time.Now().Unix()

	t.lifecycleMu.Lock()
	if t.GetStatus() != StatusPendingConfirmation || !t.decideGate("approved") {
		// Sudah diputuskan (deny/timeout/cancel) atau bukan task ber-gate.
		t.lifecycleMu.Unlock()
		return fmt.Errorf("taskmgr: task %s sudah diputuskan atau tidak ber-gate", id)
	}
	m.stopGateTimer(t)
	if err := m.db.SetGateDecision(ctxB, id, "approved", now); err != nil {
		m.logger.Error("taskmgr: record approval", "err", err)
	}
	if !m.setStatusLocked(t, StatusQueued, "", nil, nil) {
		t.lifecycleMu.Unlock()
		return fmt.Errorf("taskmgr: task %s sudah diputuskan atau tidak ber-gate", id)
	}
	if t.RunID != "" {
		m.runs.PendingGateResolved(ctxB, t.RunID, id, t.Tool, "approved", "")
	}
	m.emit("task:gate_decision", gateDecisionPayload{TaskID: id, Decision: "approved"})
	m.emitStatusLocked(t, StatusQueued, "")
	t.lifecycleMu.Unlock()
	m.queue <- t
	return nil
}

// Deny menolak task ber-gate. Tidak ada yang dieksekusi; task berakhir
// canceled dengan alasan "denied_by_user" supaya agent tahu jawabannya
// dan bisa menjelaskannya ke user.
func (m *Manager) Deny(id, reason string) error {
	applied, err := m.resolveDenial(id, reason)
	if err != nil {
		return err
	}
	if !applied {
		return fmt.Errorf("taskmgr: task %s sudah diputuskan atau tidak ber-gate", id)
	}
	return nil
}

// autoDeny menolak task yang menunggu persetujuan terlalu lama.
func (m *Manager) autoDeny(id string) error {
	_, err := m.resolveDenial(id, "approval_timeout")
	return err
}

// resolveDenial menutup task ber-gate yang belum diputuskan sebagai canceled.
// Keputusan gate, transisi status, persistence, dan notifikasi diserialisasi
// per task; pengembalian applied=false berarti sudah diputuskan/terminal.
func (m *Manager) resolveDenial(id, reason string) (bool, error) {
	m.mu.Lock()
	t, ok := m.tasks[id]
	m.mu.Unlock()
	if !ok {
		return false, errTaskNotFound{id}
	}
	ctxB := context.Background()
	now := time.Now().Unix()

	t.lifecycleMu.Lock()
	if t.GetStatus() != StatusPendingConfirmation || !t.decideGate("denied") {
		t.lifecycleMu.Unlock()
		return false, nil
	}
	m.stopGateTimer(t)
	if err := m.db.SetGateDecision(ctxB, t.ID, "denied", now); err != nil {
		m.logger.Error("taskmgr: record denial", "err", err)
	}
	if !m.setStatusLocked(t, StatusCanceled, reason, nil, &now) {
		t.lifecycleMu.Unlock()
		return false, nil
	}
	if t.RunID != "" {
		m.runs.PendingGateResolved(ctxB, t.RunID, t.ID, t.Tool, "denied", reason)
	}
	m.recordTaskFinishedLocked(t, StatusCanceled, reason)
	m.finalizeDir(t)
	m.emit("task:gate_decision", gateDecisionPayload{TaskID: t.ID, Decision: "denied", Reason: reason})
	m.emitStatusLocked(t, StatusCanceled, reason)
	t.lifecycleMu.Unlock()
	// Penolakan juga wajib sampai ke model — tanpa ini agent menutup
	// giliran sebagai "menunggu" dan tidak pernah tahu jawabannya.
	m.notifyGate(GateResolution{TaskID: t.ID, ConvID: t.ConvID, Tool: t.Tool, Reason: reason})
	return true, nil
}

func (m *Manager) stopGateTimer(t *Task) {
	t.gateMu.Lock()
	if t.gateTimer != nil {
		t.gateTimer.Stop()
		t.gateTimer = nil
	}
	t.gateMu.Unlock()
}

// updateStatusDBLocked persists one status transition while t.lifecycleMu is
// held. The conditional SQL guard refuses to overwrite a persisted terminal
// row; on refusal memory is reconciled to the persisted terminal state and
// false is returned so the caller does not publish a stale transition.
func (m *Manager) updateStatusDBLocked(t *Task, status Status, fail *string, startedAt, finishedAt *int64) bool {
	ctxB := context.Background()
	updated, err := m.db.UpdateTaskStatusIfNonTerminal(ctxB, t.ID, string(status), fail, startedAt, finishedAt)
	if err != nil {
		m.logger.Error("taskmgr: update task status", "task", t.ID, "status", status, "err", err)
		return true
	}
	if updated {
		return true
	}
	m.logger.Warn("taskmgr: refused stale task status transition", "task", t.ID, "status", status)
	if row, gerr := m.db.GetTask(ctxB, t.ID); gerr == nil && Status(row.Status).Terminal() {
		reason := ""
		if row.FailReason != nil {
			reason = *row.FailReason
		}
		t.setStatus(Status(row.Status), reason)
	}
	return false
}

// setStatusLocked updates SQLite and memory in one lifecycle step. Caller
// holds t.lifecycleMu.
func (m *Manager) setStatusLocked(t *Task, status Status, failReason string, startedAt, finishedAt *int64) bool {
	var fail *string
	if status.Terminal() && failReason != "" {
		fail = &failReason
	}
	if !m.updateStatusDBLocked(t, status, fail, startedAt, finishedAt) {
		return false
	}
	t.setStatus(status, failReason)
	return true
}

// setStatusAndStartedLocked starts a task atomically with its persisted start
// timestamp. Caller holds t.lifecycleMu.
func (m *Manager) setStatusAndStartedLocked(t *Task, status Status, failReason string, started time.Time) bool {
	startTS := started.Unix()
	if !m.updateStatusDBLocked(t, status, nil, &startTS, nil) {
		return false
	}
	t.setStatusAndStarted(status, failReason, started)
	return true
}

// emitStatusLocked publishes a status event while the caller still holds
// t.lifecycleMu so status events for one task are observed in transition
// order and never reorder past a terminal event.
func (m *Manager) emitStatusLocked(t *Task, status Status, failReason string) {
	m.emit("task:status", statusPayload{t.ID, string(status), failReason})
}

func (m *Manager) recordTaskFinishedLocked(t *Task, status Status, failReason string) {
	if t.RunID == "" {
		return
	}
	m.runs.TaskFinished(context.Background(), t.RunID, t.ID, t.Tool, string(status), failReason)
}

// Get mengembalikan task aktif/tercatat di memori.
func (m *Manager) Get(id string) (*Task, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[id]
	return t, ok
}

// Cancel meminta pembatalan task (dipanggil binding UI, bukan LLM — M5).
func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	t, ok := m.tasks[id]
	m.mu.Unlock()
	if !ok {
		return errTaskNotFound{id}
	}

	ctxB := context.Background()
	now := time.Now().Unix()

	t.lifecycleMu.Lock()
	prev := t.GetStatus()
	switch {
	case prev == StatusPendingConfirmation:
		// Belum ada yang berjalan; cukup batalkan tanpa sentuhan worker.
		// CAS gate pertama-menang: cancel mengunci keputusan sehingga
		// approve/deny yang datang belakangan (UI basi/timer) ditolak.
		if !t.decideGate("denied") {
			t.lifecycleMu.Unlock()
			return fmt.Errorf("taskmgr: task %s sudah diputuskan", id)
		}
		m.stopGateTimer(t)
		_ = m.db.SetGateDecision(ctxB, id, "denied", now)
		reason := "canceled_by_user"
		if !m.setStatusLocked(t, StatusCanceled, reason, nil, &now) {
			t.lifecycleMu.Unlock()
			return fmt.Errorf("taskmgr: task %s status %s tidak bisa dibatalkan", id, prev)
		}
		t.canceling.Store(true)
		m.finalizeDir(t)
		if t.RunID != "" {
			m.runs.PendingGateResolved(ctxB, t.RunID, t.ID, t.Tool, "canceled", reason)
		}
		m.recordTaskFinishedLocked(t, StatusCanceled, reason)
		m.emit("task:gate_decision", gateDecisionPayload{TaskID: id, Decision: "denied", Reason: reason})
		m.emitStatusLocked(t, StatusCanceled, reason)
		level, _, _, _ := t.GateSnapshot()
		t.lifecycleMu.Unlock()
		// Task ber-gate dibatalkan sebelum diputuskan: model tetap harus
		// diberi tahu, kalau tidak giliran lanjutannya tidak pernah tahu.
		if level != "" {
			m.notifyGate(GateResolution{TaskID: t.ID, ConvID: t.ConvID, Tool: t.Tool, Reason: reason})
		}
		return nil
	case prev == StatusQueued:
		// Belum pernah jalan → langsung canceled tanpa masuk worker.
		if !m.setStatusLocked(t, StatusCanceled, "", nil, &now) {
			t.lifecycleMu.Unlock()
			return fmt.Errorf("taskmgr: task %s status %s tidak bisa dibatalkan", id, prev)
		}
		t.canceling.Store(true)
		m.finalizeDir(t)
		m.recordTaskFinishedLocked(t, StatusCanceled, "")
		m.emitStatusLocked(t, StatusCanceled, "")
		notifyGate := false
		if _, _, _, decision := t.GateSnapshot(); decision == "approved" {
			notifyGate = true
		}
		t.lifecycleMu.Unlock()
		// Task ber-gate yang SUDAH diapprove tapi dibatalkan sebelum
		// sempat jalan tidak pernah melewati finalize — kabari di sini.
		if notifyGate {
			m.notifyGate(GateResolution{TaskID: t.ID, ConvID: t.ConvID, Tool: t.Tool, Reason: "canceled_by_user"})
		}
		return nil
	case prev == StatusPaused:
		// Tool sedang tidur di gate — publikasikan intent cancel lebih dulu,
		// lalu bangunkan supaya finalize di worker mengunci status canceled.
		if !m.setStatusLocked(t, StatusCanceling, "", nil, nil) {
			t.lifecycleMu.Unlock()
			return fmt.Errorf("taskmgr: task %s status %s tidak bisa dibatalkan", id, prev)
		}
		t.canceling.Store(true)
		m.emitStatusLocked(t, StatusCanceling, "")
		fn := t.currentCancelFunc()
		t.lifecycleMu.Unlock()
		if fn != nil {
			fn()
		}
		t.resume()
		return nil
	case prev == StatusRunning:
		// Transition first, notify worker second: finalize can only publish
		// the terminal state after "canceling" is already persisted/emitted.
		if !m.setStatusLocked(t, StatusCanceling, "", nil, nil) {
			t.lifecycleMu.Unlock()
			return fmt.Errorf("taskmgr: task %s status %s tidak bisa dibatalkan", id, prev)
		}
		t.canceling.Store(true)
		m.emitStatusLocked(t, StatusCanceling, "")
		fn := t.currentCancelFunc()
		t.lifecycleMu.Unlock()
		if fn != nil {
			fn()
		}
		return nil
	default:
		t.lifecycleMu.Unlock()
		return fmt.Errorf("taskmgr: task %s status %s tidak bisa dibatalkan", id, prev)
	}
}

// Pause menjeda task yang sedang berjalan: goroutine tool TIDAK dimatikan,
// ia tidur di checkpoint emitter berikutnya (Log/Counter/Progress/Row)
// sampai Resume (PLAN/04 §7; melampaui keputusan M4). Pekerjaan yang
// sudah selesai (baris hasil, artifact parsial) tersimpan apa adanya.
//
// Catatan kapasitas: goroutine yang paused tetap memegang slot worker.
// Pool berukuran ≥2, jadi satu task paused tidak pernah membekukan
// antrean; bila SEMUA slot paused, task lain menunggu di queue —
// keterbatasan yang disengaja agar state tool tidak perlu dibangun ulang.

// runHasActiveUnpausedTask reports whether another task for the same Run is
// still live and not paused. The Run only becomes paused once every live
// task in it is paused; independent running work keeps the Run executing.
func (m *Manager) runHasActiveUnpausedTask(runID, excludeID string) bool {
	if runID == "" {
		return false
	}
	m.mu.Lock()
	var others []*Task
	for id, t := range m.tasks {
		if id == excludeID || t.RunID != runID {
			continue
		}
		others = append(others, t)
	}
	m.mu.Unlock()
	for _, t := range others {
		st := t.GetStatus()
		if !st.Terminal() && st != StatusPaused {
			return true
		}
	}
	return false
}

func (m *Manager) Pause(id string) error {
	m.mu.Lock()
	t, ok := m.tasks[id]
	m.mu.Unlock()
	if !ok {
		return errTaskNotFound{id}
	}
	ctxB := context.Background()
	t.lifecycleMu.Lock()
	prev := t.GetStatus()
	if prev != StatusRunning {
		t.lifecycleMu.Unlock()
		return fmt.Errorf("taskmgr: task %s status %s tidak bisa dijeda", id, prev)
	}
	if !t.pause() {
		t.lifecycleMu.Unlock()
		return fmt.Errorf("taskmgr: task %s sudah paused", id)
	}
	if !m.setStatusLocked(t, StatusPaused, "", nil, nil) {
		t.resume()
		t.lifecycleMu.Unlock()
		return fmt.Errorf("taskmgr: task %s status %s tidak bisa dijeda", id, prev)
	}
	if t.RunID != "" && !m.runHasActiveUnpausedTask(t.RunID, t.ID) {
		m.runs.PauseForRun(ctxB, t.RunID)
	}
	m.emitStatusLocked(t, StatusPaused, "")
	t.lifecycleMu.Unlock()
	return nil
}

// Resume melanjutkan task yang paused persis dari titik jeda.
func (m *Manager) Resume(id string) error {
	m.mu.Lock()
	t, ok := m.tasks[id]
	m.mu.Unlock()
	if !ok {
		return errTaskNotFound{id}
	}
	ctxB := context.Background()
	t.lifecycleMu.Lock()
	prev := t.GetStatus()
	if prev != StatusPaused {
		t.lifecycleMu.Unlock()
		return fmt.Errorf("taskmgr: task %s status %s tidak bisa di-resume", id, prev)
	}
	if !t.resume() {
		t.lifecycleMu.Unlock()
		return fmt.Errorf("taskmgr: task %s tidak dalam keadaan paused", id)
	}
	if !m.setStatusLocked(t, StatusRunning, "", nil, nil) {
		t.lifecycleMu.Unlock()
		return fmt.Errorf("taskmgr: task %s status %s tidak bisa di-resume", id, prev)
	}
	// started_at tidak dioverwrite: ini kelanjutan, bukan mulai baru.
	if t.RunID != "" {
		m.runs.ResumeForRun(ctxB, t.RunID)
	}
	m.emitStatusLocked(t, StatusRunning, "")
	t.lifecycleMu.Unlock()
	return nil
}

func (m *Manager) workerLoop() {
	defer m.wg.Done()
	for {
		select {
		case <-m.ctx.Done():
			return
		case t, ok := <-m.queue:
			if !ok {
				return
			}
			// Task yang di-cancel saat menunggu slot tidak boleh menahan
			// slot setelah didapat: cek lagi setelah acquire.
			if !m.acquire() {
				return
			}
			func() {
				// release di defer: panic di runTask tidak boleh menahan
				// slot selamanya.
				defer m.release()
				m.runTask(t)
			}()
		}
	}
}

func (m *Manager) runTask(t *Task) {
	ctx, cancel := context.WithCancel(m.ctx)
	defer cancel()

	started := time.Now()
	t.lifecycleMu.Lock()
	if t.GetStatus() != StatusQueued {
		t.lifecycleMu.Unlock()
		return
	}
	t.SetCancel(cancel)
	if !m.setStatusAndStartedLocked(t, StatusRunning, "", started) {
		t.lifecycleMu.Unlock()
		return
	}
	if t.RunID != "" {
		m.runs.TaskStarted(context.Background(), t.RunID, t.ID, t.Tool)
	}
	m.emitStatusLocked(t, StatusRunning, "")
	t.lifecycleMu.Unlock()

	em := newTaskEmitter(m, t)
	// t.em dibaca batchLoop di bawah m.mu — tulis dengan lock yang sama.
	m.mu.Lock()
	t.em = em
	m.mu.Unlock()

	tool, ok := registry.Get(t.Tool)
	if !ok {
		// Bukan tool fixed registry: satu-satunya sumber sah adalah
		// runner eksternal (MCP). Jalur ini hanya bisa dicapai task
		// ber-gate yang SUDAH disetujui user — task MCP non-gate
		// dieksekusi inline di gateway dan tidak pernah masuk queue.
		if ext := m.externalRunnerFor(); ext != nil {
			out, handled, extErr := ext.RunExternal(ctx, t.Tool, registry.Input{
				TaskID:  t.ID,
				Params:  t.params,
				Workdir: t.Workdir,
				ConvID:  t.ConvID,
			}, em)
			if handled {
				m.finalize(t, out, extErr, em)
				return
			}
		}
		em.logErr("tool " + t.Tool + " tidak ada di registry")
		m.finalize(t, registry.Output{}, fmt.Errorf("tool not found"), em)
		return
	}

	out, runErr := tool.Run(ctx, registry.Input{
		TaskID:  t.ID,
		Params:  t.params,
		Workdir: t.Workdir,
		Extra:   t.extra,
		// ConvID dibawa juga untuk task fixed-registry yang ber-gate
		// (browser_click/type parkir dulu — ADR 0004): tool sesi browser
		// butuh identitas percakapan untuk menemukan sesinya.
		ConvID: t.ConvID,
	}, em)

	m.finalize(t, out, runErr, em)
}

// errMsgNoteMax batas panjang pesan error yang ikut ke summary —
// stack dari rod/cdp bisa panjang; model butuh pesan inti saja.
const errMsgNoteMax = 500

// finalize menulis artifact akhir, mengunci status terminal, dan mem-
// beri tahu UI (PLAN/04 §6). Temuan ≠ failed (M6): error fatal saja.
func (m *Manager) finalize(t *Task, out registry.Output, runErr error, em *taskEmitter) {
	em.flush()

	// Serialize terminal decision/publication with every other lifecycle
	// transition. Cancellation and pause/resume cannot interleave here, and a
	// terminal commit can never be overwritten by a later stale transition.
	t.lifecycleMu.Lock()
	if t.GetStatus().Terminal() {
		t.lifecycleMu.Unlock()
		return
	}

	status := StatusCompleted
	failReason := ""
	switch {
	case runErr == context.Canceled || t.canceling.Load():
		status = StatusCanceled
	case runErr != nil:
		status = StatusFailed
		failReason = "tool"
		// Detail error selama ini hilang begitu saja (fail_reason hanya
		// "tool") — model tidak tahu KENAPA task gagal, padahal pesan itu
		// yang ia butuhkan untuk memperbaiki langkah (mis. "ref stale —
		// snapshot ulang", browser ADR 0004). Ikutkan ter-bound ke summary
		// (summary.json → TaskSummary → konteks model) + log task.
		errMsg := runErr.Error()
		if len(errMsg) > errMsgNoteMax {
			errMsg = errMsg[:errMsgNoteMax] + "…"
		}
		out.Summary.Notes = append(out.Summary.Notes, "error: "+errMsg)
		em.logFinal("error", "tool gagal: "+errMsg)
	default:
		if t.Counter("errors", 0) > 0 {
			status = StatusCompletedWithErrors
		}
	}

	out.Summary.Tool = t.Tool
	out.Summary.Status = string(status)
	out.Summary.Counters = t.CountersSnapshot()

	ctxB := context.Background()
	fin := time.Now().Unix()

	// summary.json — referensi tunggal untuk LLM & UI.
	summaryPath := filepath.Join(t.Workdir, "summary.json")
	if err := writeJSONFile(summaryPath, out.Summary); err != nil {
		status = StatusFailed
		failReason = "disk"
		out.Summary.Status = string(status)
		em.logFinal("error", "gagal menulis summary.json: "+err.Error())
	}

	// Flush terakhir + tutup file log SEBELUM rename folder. Di Windows,
	// rename <id>.tmp → <id> gagal "Access is denied" selama handle
	// task.log masih terbuka — jadi tidak boleh ada handle tersisa.
	em.flush()
	em.close()

	// Task final: rename <id>.tmp → <id> (atomik-ish, M1).
	finalDir := m.finalizeDir(t)

	// Referensi artifact ke SQLite.
	refs := out.Artifacts
	refs = append(refs, registry.ArtifactRef{Name: "summary.json", Kind: "summary"})
	refs = append(refs, registry.ArtifactRef{Name: "task.log", Kind: "log"})
	for _, ref := range refs {
		a := store.Artifact{
			ID: "f_" + ulid.Make().String(), TaskID: t.ID,
			Name: ref.Name, Path: filepath.Join(finalDir, ref.Name),
			Kind: ref.Kind, Entries: ref.Entries, SizeBytes: ref.SizeBytes,
			CreatedAt: fin,
		}
		if err := m.db.InsertArtifact(ctxB, a); err != nil {
			m.logger.Error("taskmgr: insert artifact", "err", err)
		}
	}

	if err := m.db.UpsertCounters(ctxB, t.ID, out.Summary.Counters); err != nil {
		m.logger.Error("taskmgr: upsert counters", "err", err)
	}

	if !m.setStatusLocked(t, status, failReason, nil, &fin) {
		t.lifecycleMu.Unlock()
		return
	}
	m.recordTaskFinishedLocked(t, status, failReason)

	m.emit("task:counters", countersPayload{t.ID, out.Summary.Counters})
	m.emitStatusLocked(t, status, failReason)

	// Task ber-gate yang disetujui dan sudah selesai dijalankan wajib
	// dilaporkan ke runtime agent — inilah pemicu giliran lanjutan.
	notifyApproved := false
	if _, _, _, decision := t.GateSnapshot(); decision == "approved" {
		notifyApproved = true
	}
	t.lifecycleMu.Unlock()

	if notifyApproved {
		m.notifyGate(GateResolution{TaskID: t.ID, ConvID: t.ConvID, Tool: t.Tool, Approved: true})
	}
}

// finalizeDir me-rename folder .tmp ke final (idempotent); mengembalikan
// path final.
func (m *Manager) finalizeDir(t *Task) string {
	base := filepath.Dir(t.Workdir)
	final := filepath.Join(base, t.ID)
	if _, err := os.Stat(t.Workdir); err == nil {
		if err := os.Rename(t.Workdir, final); err != nil {
			m.logger.Error("taskmgr: rename workdir", "err", err)
			return t.Workdir
		}
	}
	return final
}

// batchLoop meng-flush buffer emitter tiap 200ms (PLAN/01 §7: batching
// 150–250ms; ≤5 event/s per task). Mode Smart Agent memperpanjang jedanya
// dan menurunkan jumlah task yang berjalan — keduanya di-refresh dari
// settings di tick yang sama supaya toggle berlaku tanpa restart.
func (m *Manager) batchLoop() {
	defer m.wg.Done()
	const tick = 200 * time.Millisecond
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	var (
		sinceRefresh time.Duration
		sinceFlush   time.Duration
	)
	for {
		select {
		case <-m.batchStop:
			return
		case <-ticker.C:
			sinceRefresh += tick
			sinceFlush += tick
			if sinceRefresh >= smartAgentRefresh {
				sinceRefresh = 0
				m.refreshSmartAgent()
			}
			flushEvery := 200 * time.Millisecond
			if m.smartAgent.Load() {
				flushEvery = perf.TaskBatchIntervalMS * time.Millisecond
			}
			if sinceFlush < flushEvery {
				continue
			}
			sinceFlush = 0
			m.mu.Lock()
			tasks := make([]*Task, 0, len(m.tasks))
			for _, t := range m.tasks {
				if t.em != nil {
					tasks = append(tasks, t)
				}
			}
			m.mu.Unlock()
			for _, t := range tasks {
				t.em.flush()
			}
		}
	}
}

type statusPayload struct {
	TaskID     string `json:"taskId"`
	Status     string `json:"status"`
	FailReason string `json:"failReason,omitempty"`
}

type countersPayload struct {
	TaskID   string           `json:"taskId"`
	Counters map[string]int64 `json:"counters"`
}

// approvalPayload → event task:approval_required (minta keputusan user).
type approvalPayload struct {
	TaskID  string `json:"taskId"`
	Tool    string `json:"tool"`
	Level   string `json:"level"`
	Reason  string `json:"reason"`
	Subject string `json:"subject"`
}

// gateDecisionPayload → event task:gate_decision (keputusan tercatat).
type gateDecisionPayload struct {
	TaskID   string `json:"taskId"`
	Decision string `json:"decision"` // approved | denied
	Reason   string `json:"reason,omitempty"`
}

// marshalParams untuk snapshot DB.
func marshalParams(params map[string]any) string {
	b, err := json.Marshal(params)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func convIDPtr(convID string) *string {
	if convID == "" {
		return nil
	}
	return &convID
}

func writeJSONFile(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
