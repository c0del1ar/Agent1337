package taskmgr

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"agent1337/internal/store"
)

// Status lifecycle task (PLAN/04-TASK-MANAGER.md §2).
type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusCanceling Status = "canceling"
	// StatusPaused = task berjalan yang dijeda user pada checkpoint
	// emitter berikutnya (PLAN/04 §7 — melampaui keputusan M4 "no
	// resume"). Goroutine tool MASIH HIDUP dan memegang state-nya;
	// Resume melanjutkan persis dari titik jeda tanpa mengulang kerja.
	StatusPaused Status = "paused"
	// StatusPendingConfirmation = task ber-gate yang menunggu keputusan
	// user (PLAN/11 §2.2). TIDAK masuk queue dan TIDAK menjalankan
	// tool sampai Approve() dipanggil.
	StatusPendingConfirmation Status = "pending_confirmation"
	StatusCompleted           Status = "completed"
	StatusCompletedWithErrors Status = "completed_with_errors"
	StatusFailed              Status = "failed"
	StatusCanceled            Status = "canceled"
)

// Terminal melaporkan apakah status sudah final.
func (s Status) Terminal() bool {
	switch s {
	case StatusCompleted, StatusCompletedWithErrors, StatusFailed, StatusCanceled:
		return true
	}
	return false
}

// Batas memori per task (PLAN/04 §9).
const (
	RingCapacity   = 10_000
	RowBatchSize   = 500    // batch insert DB
	RowInFlightMax = 50_000 // backpressure di atas ini

	// LiveRowBatchMax membatasi baris yang ikut event task:results. DB
	// tetap menerima seluruh batch; event hanya membawa ekor terbaru
	// supaya satu flush besar (mis. 50k baris in-flight) tidak mengirim
	// payload raksasa ke UI dan membekukan render.
	LiveRowBatchMax = 100
)

// Task adalah satu eksekusi tool yang sedang/ telah dikelola manager.
type Task struct {
	ID          string
	Tool        string
	ToolVersion string
	ConvID      string
	RunID       string
	// ProjectID is the effective project association (derived from the
	// conversation workspace or Run project at creation; additive metadata
	// only — no schema change).
	ProjectID string
	Workdir   string
	CreatedAt int64

	params map[string]any
	// extra data-only dari gateway (issue #28: header sesi) — TIDAK
	// pernah dipersist; task yang di-recovery setelah restart kehilangan
	// ini, dan tool menolak jalan setengah-otentik (lihat
	// tools.requireAuthResolved).
	extra map[string]any

	// lifecycleMu serializes every status transition together with its
	// persistence and task:status publication. It is per-task so cancelling or
	// finalizing one task never blocks unrelated tasks. Lock order:
	// lifecycleMu -> {mu, gateMu, pauseMu, cancelMu, manager.mu}. Gate
	// notifications and cancelFunc are invoked only after releasing
	// lifecycleMu; pause/resume toggle the pause gate under it so pause state
	// and status move together.
	lifecycleMu sync.Mutex

	mu         sync.Mutex // melindungi status, failReason, started
	status     Status
	failReason string
	started    time.Time

	canceling atomic.Bool
	cancelMu  sync.Mutex
	cancelFn  contextCancelFunc

	// Pause gate (PLAN/04 §7): emitter memblokir di checkpoint selama
	// paused; resume menutup resumeCh dan tool berjalan lagi dari titik
	// yang sama. pauseMu melindungi keduanya.
	pauseMu  sync.Mutex
	paused   bool
	resumeCh chan struct{}

	countersMu sync.Mutex
	counters   map[string]*atomic.Int64

	done  atomic.Int64
	total atomic.Int64

	logSeq atomic.Int64
	rowSeq atomic.Int64
	em     *taskEmitter
	ring   *RingBuffer

	// Gate = data confirmation gate. gateMu melindungi seluruhnya.
	gateMu       sync.Mutex
	gateLevel    string
	gateReason   string
	gateSubject  string
	gateDecision string
	gateTimer    *time.Timer
}

// GateSnapshot mengembalikan level/reason/subject/decision task ("" bila
// task tidak ber-gate).
func (t *Task) GateSnapshot() (level, reason, subject, decision string) {
	t.gateMu.Lock()
	defer t.gateMu.Unlock()
	return t.gateLevel, t.gateReason, t.gateSubject, t.gateDecision
}

// setGate menyimpan data gate saat task diparkir.
func (t *Task) setGate(level, reason, subject string) {
	t.gateMu.Lock()
	t.gateLevel, t.gateReason, t.gateSubject = level, reason, subject
	t.gateMu.Unlock()
}

// decideGate mencatat keputusan user; mengembalikan false bila task sudah
// punya keputusan (mencegah approve setelah deny, dan timer-vs-user).
func (t *Task) decideGate(decision string) bool {
	t.gateMu.Lock()
	defer t.gateMu.Unlock()
	if t.gateDecision != "" {
		return false
	}
	t.gateDecision = decision
	return true
}

// contextCancelFunc alias agar tidak import context dua tempat.
type contextCancelFunc = func()

func newTask(id, toolName, toolVersion, convID, runID, projectID string, params map[string]any, workdir string, now int64, extra map[string]any) *Task {
	return &Task{
		ID: id, Tool: toolName, ToolVersion: toolVersion, ConvID: convID, RunID: runID,
		ProjectID: projectID,
		Workdir:   workdir, CreatedAt: now, params: params, extra: extra,
		status: StatusQueued, counters: map[string]*atomic.Int64{},
		ring: NewRingBuffer(RingCapacity),
	}
}

// GetStatus mengembalikan status saat ini.
func (t *Task) GetStatus() Status {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.status
}

func (t *Task) setStatus(s Status, failReason string) Status {
	t.mu.Lock()
	prev := t.status
	t.status = s
	t.failReason = failReason
	t.mu.Unlock()
	return prev
}

// setStatusAndStarted records status and start time under the same lock so
// SnapshotDTO never observes running without its started timestamp.
func (t *Task) setStatusAndStarted(s Status, failReason string, started time.Time) {
	t.mu.Lock()
	t.status = s
	t.failReason = failReason
	t.started = started
	t.mu.Unlock()
}

// Counter menaikkan counter dan mengembalikan nilai baru.
func (t *Task) Counter(key string, delta int64) int64 {
	t.countersMu.Lock()
	c, ok := t.counters[key]
	if !ok {
		c = &atomic.Int64{}
		t.counters[key] = c
	}
	t.countersMu.Unlock()
	return c.Add(delta)
}

// CountersSnapshot mengembalikan salinan counter saat ini.
func (t *Task) CountersSnapshot() map[string]int64 {
	t.countersMu.Lock()
	defer t.countersMu.Unlock()
	out := make(map[string]int64, len(t.counters))
	for k, v := range t.counters {
		out[k] = v.Load()
	}
	return out
}

// ParamsSnapshot mengembalikan parameter tervalidasi.
func (t *Task) ParamsSnapshot() map[string]any { return t.params }

// LastLogSeq untuk re-attach log stream.
func (t *Task) LastLogSeq() int64 { return t.logSeq.Load() }

// Ring mengembalikan ring buffer log (dipakai binding TaskLogs).
func (t *Task) Ring() *RingBuffer { return t.ring }

// DoneTotal mengembalikan progres saat ini.
func (t *Task) DoneTotal() (int64, int64) { return t.done.Load(), t.total.Load() }

// SetCancel memasang cancel function task (dipanggil worker saat mulai).
func (t *Task) SetCancel(fn contextCancelFunc) {
	t.cancelMu.Lock()
	t.cancelFn = fn
	t.cancelMu.Unlock()
}

func (t *Task) currentCancelFunc() contextCancelFunc {
	t.cancelMu.Lock()
	defer t.cancelMu.Unlock()
	return t.cancelFn
}

// Cancel meminta pembatalan task; mengembalikan status sebelum request.
// Manager.Cancel performs the lifecycle transition itself; this low-level
// helper still refuses to touch a terminal task so a late cancellation can
// never mutate a finished result.
func (t *Task) Cancel() Status {
	t.lifecycleMu.Lock()
	prev := t.GetStatus()
	if prev.Terminal() {
		t.lifecycleMu.Unlock()
		return prev
	}
	t.canceling.Store(true)
	fn := t.currentCancelFunc()
	t.lifecycleMu.Unlock()
	if fn != nil {
		fn()
	}
	return prev
}

// pause mengaktifkan gate; false bila sudah paused. Urutan aman: gate
// dulu, status "paused" sesudahnya — tool paling lambat berhenti di
// checkpoint emitter berikutnya.
func (t *Task) pause() bool {
	t.pauseMu.Lock()
	defer t.pauseMu.Unlock()
	if t.paused {
		return false
	}
	t.paused = true
	t.resumeCh = make(chan struct{})
	return true
}

// resume menutup gate; false bila tidak sedang paused.
func (t *Task) resume() bool {
	t.pauseMu.Lock()
	defer t.pauseMu.Unlock()
	if !t.paused {
		return false
	}
	t.paused = false
	close(t.resumeCh)
	t.resumeCh = nil
	return true
}

// resumeChan mengembalikan channel resume yang sedang aktif, atau nil
// bila task tidak paused. Dipakai emitter sebelum tiap checkpoint.
func (t *Task) resumeChan() <-chan struct{} {
	t.pauseMu.Lock()
	defer t.pauseMu.Unlock()
	if !t.paused {
		return nil
	}
	return t.resumeCh
}

// DTO membangun snapshot task untuk event & binding frontend.
type DTO struct {
	ID            string           `json:"id"`
	Tool          string           `json:"tool"`
	ToolVersion   string           `json:"toolVersion"`
	Status        string           `json:"status"`
	FailReason    string           `json:"failReason,omitempty"`
	ConvID        string           `json:"conversationId,omitempty"`
	RunID         string           `json:"runId,omitempty"`
	ProjectID     string           `json:"projectId,omitempty"`
	Params        map[string]any   `json:"params"`
	Workdir       string           `json:"workdir"`
	CreatedAt     int64            `json:"createdAt"`
	StartedAt     int64            `json:"startedAt,omitempty"`
	FinishedAt    int64            `json:"finishedAt,omitempty"`
	Counters      map[string]int64 `json:"counters"`
	Done          int64            `json:"done,omitempty"`
	Total         int64            `json:"total,omitempty"`
	Detection     string           `json:"detection,omitempty"`
	DetectionNote string           `json:"detectionNote,omitempty"`
	DetectionRule string           `json:"detectionRule,omitempty"`
	GateLevel     string           `json:"gateLevel,omitempty"`
	GateReason    string           `json:"gateReason,omitempty"`
	GateSubject   string           `json:"gateSubject,omitempty"`
	GateDecision  string           `json:"gateDecision,omitempty"`
}

// SnapshotDTO membangun DTO dari task (counters + progres live bila ada).
func (t *Task) SnapshotDTO() DTO {
	t.mu.Lock()
	status := string(t.status)
	failReason := t.failReason
	startedAt := int64(0)
	if !t.started.IsZero() {
		startedAt = t.started.Unix()
	}
	t.mu.Unlock()
	level, reason, subject, decision := t.GateSnapshot()
	done, total := t.DoneTotal()
	return DTO{
		ID: t.ID, Tool: t.Tool, ToolVersion: t.ToolVersion,
		Status: status, FailReason: failReason, ConvID: t.ConvID, RunID: t.RunID,
		ProjectID: t.ProjectID,
		Params:    t.params, Workdir: t.Workdir,
		CreatedAt: t.CreatedAt, StartedAt: startedAt,
		Counters: t.CountersSnapshot(), Done: done, Total: total,
		GateLevel: level, GateReason: reason, GateSubject: subject, GateDecision: decision,
	}
}

// errTaskNotFound untuk cancel/get task yang tak ada di memori.
type errTaskNotFound struct{ id string }

func (e errTaskNotFound) Error() string { return fmt.Sprintf("task %s tidak ditemukan", e.id) }

// storeTask mengonversi Task → store.Task untuk DB row (non-terminal flow).
func (m *Manager) storeTask(t *Task) store.Task {
	status := string(t.GetStatus())
	return store.Task{
		ID: t.ID, Tool: t.Tool, ToolVersion: t.ToolVersion,
		Status: status, Params: marshalParams(t.params), Workdir: t.Workdir,
		CreatedAt: t.CreatedAt, RunID: t.RunID,
	}
}
