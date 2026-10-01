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
	"time"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// EventSink menerima event hasil batching untuk dikirim ke frontend.
// Bridge mengimplementasikannya dengan Wails EventsEmit.
type EventSink interface {
	Emit(event string, payload any)
}

// Manager adalah pemilik tunggal eksekusi pekerjaan (PLAN/04 §1).
type Manager struct {
	db        *store.DB
	workspace string
	logger    *slog.Logger

	mu      sync.Mutex
	tasks   map[string]*Task
	queue   chan *Task
	workers int

	sink   atomicSink
	wg     sync.WaitGroup
	ctx    context.Context
	cancel context.CancelFunc

	batchStop chan struct{}
	stopOnce  sync.Once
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
	return &Manager{
		db:        db,
		workspace: workspace,
		logger:    logger,
		tasks:     make(map[string]*Task),
		queue:     make(chan *Task, 128),
		workers:   workers,
		batchStop: make(chan struct{}),
	}
}

// SetSink memasang sink event (dipanggil bridge saat Wails startup).
func (m *Manager) SetSink(s EventSink) { m.sink.Set(s) }

// Start menjalankan worker pool + aggregator batching 200ms. Manager
// membuat cancel turunannya sendiri supaya Stop() selalu bisa
// menghentikan worker tanpa bergantung pada pemanggil men-cancel ctx.
func (m *Manager) Start(ctx context.Context) {
	m.ctx, m.cancel = context.WithCancel(ctx)
	for i := 0; i < m.workers; i++ {
		m.wg.Add(1)
		go m.workerLoop()
	}
	m.wg.Add(1)
	go m.batchLoop()
}

// Stop mematikan worker pool (shutdown aplikasi). Idempotent: aman
// dipanggil lebih dari sekali.
func (m *Manager) Stop() {
	m.stopOnce.Do(func() {
		close(m.batchStop)
		if m.cancel != nil {
			m.cancel()
		}
		// Cancel task aktif agar supervisor berhenti (ctx turunan ikut).
		m.mu.Lock()
		for _, t := range m.tasks {
			if !t.GetStatus().Terminal() {
				t.Cancel()
			}
		}
		m.mu.Unlock()
		m.wg.Wait()
	})
}

// Submit membuat task baru untuk scanner tool dan memasukkannya ke queue.
// params harus sudah tervalidasi gateway (hostlist ter-expand).
func (m *Manager) Submit(tool *registry.Tool, params map[string]any, convID string) (*Task, error) {
	id := "t_" + ulid.Make().String()
	now := time.Now().Unix()
	date := time.Now().Format("2006-01-02")
	workdir := filepath.Join(m.workspace, "Results", date, id+".tmp")
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		return nil, fmt.Errorf("taskmgr: create workdir: %w", err)
	}

	t := newTask(id, tool.Name, tool.Version, convID, params, workdir, now)

	row := m.storeTask(t)
	row.ConversationID = convIDPtr(convID)
	if err := m.db.CreateTask(context.Background(), row); err != nil {
		return nil, err
	}

	m.mu.Lock()
	m.tasks[id] = t
	m.mu.Unlock()

	m.emit("task:created", t.SnapshotDTO())
	m.queue <- t
	return t, nil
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
	prev := t.Cancel()
	switch {
	case prev == StatusQueued:
		// Belum pernah jalan → langsung canceled tanpa masuk worker.
		t.setStatus(StatusCanceled, "")
		ctx := context.Background()
		fin := time.Now().Unix()
		_ = m.db.UpdateTaskStatus(ctx, id, string(StatusCanceled), nil, nil, &fin)
		m.finalizeDir(t)
		m.emit("task:status", statusPayload{t.ID, string(StatusCanceled), ""})
		return nil
	case prev == StatusRunning:
		t.setStatus(StatusCanceling, "")
		ctx := context.Background()
		_ = m.db.UpdateTaskStatus(ctx, id, string(StatusCanceling), nil, nil, nil)
		m.emit("task:status", statusPayload{t.ID, string(StatusCanceling), ""})
		return nil
	default:
		return fmt.Errorf("taskmgr: task %s status %s tidak bisa dibatalkan", id, prev)
	}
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
			m.runTask(t)
		}
	}
}

func (m *Manager) runTask(t *Task) {
	// Task yang di-cancel saat queued sudah terminal — skip.
	if t.GetStatus().Terminal() {
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	defer cancel()
	t.SetCancel(cancel)

	started := time.Now()
	t.started = started
	t.setStatus(StatusRunning, "")
	ctxB := context.Background()
	startTS := started.Unix()
	_ = m.db.UpdateTaskStatus(ctxB, t.ID, string(StatusRunning), nil, &startTS, nil)
	m.emit("task:status", statusPayload{t.ID, string(StatusRunning), ""})

	em := newTaskEmitter(m, t)
	// t.em dibaca batchLoop di bawah m.mu — tulis dengan lock yang sama.
	m.mu.Lock()
	t.em = em
	m.mu.Unlock()

	tool, ok := registry.Get(t.Tool)
	if !ok {
		em.logErr("tool " + t.Tool + " tidak ada di registry")
		m.finalize(t, registry.Output{}, fmt.Errorf("tool not found"), em)
		return
	}

	out, runErr := tool.Run(ctx, registry.Input{
		TaskID:  t.ID,
		Params:  t.params,
		Workdir: t.Workdir,
	}, em)

	m.finalize(t, out, runErr, em)
}

// finalize menulis artifact akhir, mengunci status terminal, dan mem-
// beri tahu UI (PLAN/04 §6). Temuan ≠ failed (M6): error fatal saja.
func (m *Manager) finalize(t *Task, out registry.Output, runErr error, em *taskEmitter) {
	em.flush()

	status := StatusCompleted
	failReason := ""
	switch {
	case runErr == context.Canceled || t.canceling.Load():
		status = StatusCanceled
	case runErr != nil:
		status = StatusFailed
		failReason = "tool"
	default:
		if t.Counter("errors", 0) > 0 {
			status = StatusCompletedWithErrors
		}
	}
	// Sinkronkan status in-memory sebelum DB/event agar TaskGet yang
	// membaca memori melihat terminal state yang sama.
	t.setStatus(status, failReason)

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
		em.logErr("gagal menulis summary.json: " + err.Error())
	}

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
	var fail *string
	if failReason != "" {
		fail = &failReason
	}
	_ = m.db.UpdateTaskStatus(ctxB, t.ID, string(status), fail, nil, &fin)

	em.close()
	m.emit("task:counters", countersPayload{t.ID, out.Summary.Counters})
	m.emit("task:status", statusPayload{t.ID, string(status), failReason})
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
// 150–250ms; ≤5 event/s per task).
func (m *Manager) batchLoop() {
	defer m.wg.Done()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-m.batchStop:
			return
		case <-ticker.C:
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

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func writeJSONFile(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
