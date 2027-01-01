package taskmgr

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// taskEmitter menghubungkan tool → pipeline (ring buffer, DB batch,
// task.log file, event batch ke UI). Buffer di-flush oleh batchLoop
// 200ms dan saat finalize. Implement registry.Emitter.
type taskEmitter struct {
	m   *Manager
	t   *Task
	ctx context.Context

	mu       sync.Mutex
	logBuf   []store.LogRow
	rowBuf   []store.ResultRow
	logFile  *os.File
	progress bool // pending progress event
	closed   bool
}

func newTaskEmitter(m *Manager, t *Task) *taskEmitter {
	return &taskEmitter{m: m, t: t, ctx: context.Background()}
}

// waitResume memblokir di checkpoint selama task paused (PLAN/04 §7).
// Dipanggil DI LUAR semua lock em, jadi flush batchLoop tetap jalan dan
// progres/log yang tersisa tetap terkirim. Manager stop juga membangunkan
// goroutine; ctx tool (turunan m.ctx) yang akan memutus loop tool.
func (e *taskEmitter) waitResume() {
	for {
		ch := e.t.resumeChan()
		if ch == nil {
			return
		}
		select {
		case <-ch:
			return // di-resume — lanjutkan
		case <-e.m.ctx.Done():
			return // app shutdown; tool melihat ctx cancel sendiri
		}
	}
}

func (e *taskEmitter) Log(level, msg string) {
	e.waitResume()
	e.logNoWait(level, msg)
}

func (e *taskEmitter) logNoWait(level, msg string) {
	seq := e.t.logSeq.Add(1)
	row := store.LogRow{Seq: seq, TS: time.Now().Unix(), Level: level, Msg: truncate(msg, 2048)}
	e.t.ring.Add(row)
	e.mu.Lock()
	if !e.closed {
		e.logBuf = append(e.logBuf, row)
	}
	e.mu.Unlock()
}

func (e *taskEmitter) logErr(msg string) { e.Log("error", msg) }

// logFinal menulis error finalisasi tanpa menunggu pause gate: worker yang
// sudah kembali tidak boleh tertahan di gate pause saat status terminal akan
// dikunci (Pause/Resume memerlukan lifecycle lock task yang sama).
func (e *taskEmitter) logFinal(level, msg string) { e.logNoWait(level, msg) }

func (e *taskEmitter) Counter(key string, delta int64) {
	e.waitResume()
	e.t.Counter(key, delta)
	// counter event digabung dengan progress flush agar ≤5 event/s.
	e.mu.Lock()
	e.progress = true
	e.mu.Unlock()
}

func (e *taskEmitter) Progress(done, total int64) {
	e.waitResume()
	e.t.done.Store(done)
	e.t.total.Store(total)
	e.mu.Lock()
	e.progress = true
	e.mu.Unlock()
}

func (e *taskEmitter) Row(r registry.Row) {
	e.waitResume()
	// Backpressure (PLAN/04 §9): lebih dari 50k baris in-flight → jeda
	// sampai drain; task tetap jalan, progres tetap update.
	for {
		e.mu.Lock()
		pending := len(e.rowBuf)
		e.mu.Unlock()
		if pending < RowInFlightMax || e.ctx.Err() != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	seq := e.t.rowSeq.Add(1)
	row := store.ResultRow{
		Seq: seq, Target: truncate(r.Target, 512), Port: r.Port,
		State: truncate(r.State, 64), Detail: truncate(r.Detail, 2048),
		Extra: truncate(r.Extra, 8192), DurMS: r.DurMS,
	}
	e.mu.Lock()
	if !e.closed {
		e.rowBuf = append(e.rowBuf, row)
	}
	e.mu.Unlock()
}

// flush menulis buffer ke DB + file + mengirim event batch. Aman dipanggil
// konkuren (batchLoop + finalize); idempotent.
func (e *taskEmitter) flush() {
	e.flushTo(e.m.emit)
}

func (e *taskEmitter) flushTo(emit func(string, any)) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	logs := e.logBuf
	e.logBuf = nil
	rows := e.rowBuf
	e.rowBuf = nil
	sendProgress := e.progress
	e.progress = false
	if e.logFile == nil {
		if f, err := os.OpenFile(filepath.Join(e.t.Workdir, "task.log"),
			os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			e.logFile = f
		}
	}
	logFile := e.logFile
	e.mu.Unlock()

	ctx := context.Background()
	if len(logs) > 0 {
		if err := e.m.db.InsertLogs(ctx, e.t.ID, logs); err != nil {
			e.m.logger.Error("taskmgr: insert logs", "err", err)
		}
		if logFile != nil {
			for _, l := range logs {
				line, _ := logJSON(l)
				logFile.WriteString(string(line))
			}
		}
		emit("task:log", logPayload{TaskID: e.t.ID, Lines: logs})
	}
	if len(rows) > 0 {
		if err := e.m.db.InsertResults(ctx, e.t.ID, rows); err != nil {
			e.m.logger.Error("taskmgr: insert results", "err", err)
		}
		// UI mengikuti baris yang masuk selama run berjalan. Yang dikirim
		// ekor batch, bukan seluruhnya: DB sudah menyimpan semuanya, dan
		// event ini hanya untuk feed live — payload 50k baris akan lebih
		// lambat dirender daripada gunanya.
		live := rows
		if len(live) > LiveRowBatchMax {
			live = live[len(live)-LiveRowBatchMax:]
		}
		emit("task:results", resultsPayload{TaskID: e.t.ID, Rows: live})
	}
	if sendProgress {
		done, total := e.t.DoneTotal()
		emit("task:progress", progressPayload{TaskID: e.t.ID, Done: done, Total: total, Counters: e.t.CountersSnapshot()})
		emit("task:counters", countersPayload{TaskID: e.t.ID, Counters: e.t.CountersSnapshot()})
	}
}

// close menutup file log setelah flush terakhir.
func (e *taskEmitter) close() {
	e.mu.Lock()
	if e.logFile != nil {
		e.logFile.Close()
		e.logFile = nil
	}
	e.closed = true
	e.mu.Unlock()
}

type logPayload struct {
	TaskID string         `json:"taskId"`
	Lines  []store.LogRow `json:"lines"`
}

// resultsPayload membawa baris hasil yang baru di-flush, untuk feed live
// di drawer. Bukan sumber kebenaran: pembaca yang butuh seluruh hasil
// tetap query task_results.
type resultsPayload struct {
	TaskID string            `json:"taskId"`
	Rows   []store.ResultRow `json:"rows"`
}

type progressPayload struct {
	TaskID   string           `json:"taskId"`
	Done     int64            `json:"done"`
	Total    int64            `json:"total"`
	Counters map[string]int64 `json:"counters"`
}

func logJSON(l store.LogRow) ([]byte, error) {
	// Format baris task.log sesuai PLAN/04 §4.
	return json.Marshal(map[string]any{"ts": l.TS, "lvl": l.Level, "msg": l.Msg, "seq": l.Seq})
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
