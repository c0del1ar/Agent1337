package main

// Playbook (PLAN/08 post-MVP): rantai tool tersimpan yang bisa
// dijalankan ulang per proyek tanpa model. Eksekusinya tetap lewat
// gateway.Execute — validasi param, mode otonomi, confirmation gate,
// deny list, dan audit tool.invoke semua berlaku seperti panggilan
// model; playbook TIDAK membuat jalur samping.
//
// Chaining antar-langkah memakai slot {{N}} (N = nomor langkah,
// 1-based) di nilai param string: runner menggantinya dengan
// "task:<id>" langkah ke-N, dan ekspansi target gateway yang sudah
// ada (task:<id> chaining) mengerakan sisanya.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/audit"
	"agent1337/internal/gateway"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

// settingPlaybookList menyimpan daftar playbook sebagai JSON array di
// settings DB utama — playbook milik user, lintas proyek.
const settingPlaybookList = "playbooks.list"

// PlaybookStep satu langkah: tool + params. Nilai string param boleh
// memuat slot {{N}} yang diganti task ID langkah ke-N saat run.
type PlaybookStep struct {
	Tool   string         `json:"tool"`
	Params map[string]any `json:"params,omitempty"`
}

// Playbook rantai tool tersimpan.
type Playbook struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Steps       []PlaybookStep `json:"steps"`
	CreatedAt   int64          `json:"createdAt"`
}

// PlaybookRunView jawaban PlaybookRun — run berjalan async di
// background; progres mengalir lewat event playbook:step.
type PlaybookRunView struct {
	PlaybookID string `json:"playbookId"`
	ProjectID  string `json:"projectId"`
	ConvID     string `json:"convId"`
	RunID      string `json:"runId"`
	Steps      int    `json:"steps"`
}

// PlaybookStepEvent payload event playbook:step.
type PlaybookStepEvent struct {
	PlaybookID string `json:"playbookId"`
	ProjectID  string `json:"projectId,omitempty"`
	RunID      string `json:"runId,omitempty"`
	Name       string `json:"name"`
	ConvID     string `json:"convId"`
	Step       int    `json:"step"` // 1-based; 0 = ringkasan run
	Total      int    `json:"total"`
	Status     string `json:"status"` // running | done | failed | waiting | paused
	TaskID     string `json:"taskId,omitempty"`
	Error      string `json:"error,omitempty"`
}

// playbookStatusFinal mengklasifikasikan status task untuk runner:
// final=true berarti langkah selesai (sukses atau gagal), paused
// berarti user menjeda — run berhenti di langkah itu.
func playbookStatusFinal(s taskmgr.Status) (state string, final bool) {
	switch s {
	case taskmgr.StatusCompleted, taskmgr.StatusCompletedWithErrors:
		return "done", true
	case taskmgr.StatusFailed, taskmgr.StatusCanceled:
		return "failed", true
	case taskmgr.StatusPaused:
		return "paused", true
	}
	return "", false
}

func (a *App) loadPlaybooks() ([]Playbook, error) {
	raw, ok, err := a.db.GetSetting(a.ctx, settingPlaybookList)
	if err != nil {
		return nil, err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return []Playbook{}, nil
	}
	var out []Playbook
	if err := json.Unmarshal([]byte(gatewayUnquote(raw)), &out); err != nil {
		return []Playbook{}, nil
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (a *App) savePlaybooks(list []Playbook) error {
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return a.db.SetSetting(a.ctx, settingPlaybookList, marshalSetting(string(b)))
}

// PlaybookList mengembalikan playbook terurut nama.
func (a *App) PlaybookList() ([]Playbook, error) {
	return a.loadPlaybooks()
}

// PlaybookSave membuat (ID kosong) atau memperbarui playbook. Validasi
// ketat: nama unik, ≥1 langkah, tool harus ada di registry fixed, slot
// {{N}} tidak boleh menunjuk langkah yang belum jalan.
func (a *App) PlaybookSave(pb Playbook) (Playbook, error) {
	pb.Name = strings.TrimSpace(pb.Name)
	if pb.Name == "" {
		return Playbook{}, fmt.Errorf("nama playbook wajib diisi")
	}
	if len(pb.Steps) == 0 {
		return Playbook{}, fmt.Errorf("playbook butuh minimal satu langkah")
	}
	list, err := a.loadPlaybooks()
	if err != nil {
		return Playbook{}, err
	}
	for i, s := range pb.Steps {
		if _, ok := registry.Get(s.Tool); !ok {
			return Playbook{}, fmt.Errorf("langkah %d: tool %q tidak dikenal (playbook v1 hanya menerima tool registry)", i+1, s.Tool)
		}
	}
	// Slot harus menunjuk langkah SEBELUMNYA (chaining maju).
	for i, s := range pb.Steps {
		for _, ref := range slotRefsIn(s.Params) {
			if ref >= i+1 {
				return Playbook{}, fmt.Errorf("langkah %d: slot {{%d}} menunjuk langkah yang belum berjalan", i+1, ref)
			}
		}
	}
	// Nama unik (case-insensitive), kecuali update dirinya sendiri.
	for _, other := range list {
		if strings.EqualFold(other.Name, pb.Name) && other.ID != pb.ID {
			return Playbook{}, fmt.Errorf("playbook %q sudah ada", pb.Name)
		}
	}
	if pb.ID == "" {
		pb.ID = "pb_" + ulid.Make().String()
		pb.CreatedAt = time.Now().Unix()
		for i := range list {
			if list[i].ID == pb.ID {
				return Playbook{}, fmt.Errorf("ID playbook bentrok")
			}
		}
		list = append(list, pb)
	} else {
		found := false
		for i := range list {
			if list[i].ID == pb.ID {
				list[i] = pb
				found = true
				break
			}
		}
		if !found {
			return Playbook{}, fmt.Errorf("playbook %q tidak ditemukan", pb.ID)
		}
	}
	if err := a.savePlaybooks(list); err != nil {
		return Playbook{}, err
	}
	a.audit.Record(audit.EventPlaybookChange, "", "", audit.Detail{
		"action": "saved", "name": pb.Name, "steps": len(pb.Steps),
	}, audit.OutcomeOk)
	return pb, nil
}

// PlaybookDelete menghapus playbook dari registri.
func (a *App) PlaybookDelete(id string) error {
	list, err := a.loadPlaybooks()
	if err != nil {
		return err
	}
	out := list[:0]
	var removed *Playbook
	for _, p := range list {
		if p.ID == id {
			p := p
			removed = &p
			continue
		}
		out = append(out, p)
	}
	if removed == nil {
		return fmt.Errorf("playbook %q tidak ditemukan", id)
	}
	if err := a.savePlaybooks(out); err != nil {
		return err
	}
	a.audit.Record(audit.EventPlaybookChange, "", "", audit.Detail{
		"action": "deleted", "name": removed.Name,
	}, audit.OutcomeOk)
	return nil
}

// PlaybookRun menjalankan playbook dalam satu proyek (wajib) dengan
// percakapan opsional. Run selalu dicatat sebagai Run trigger=playbook;
// langkah dieksekusi berurutan lewat gateway yang sama — validasi, scope,
// mode, gate, deny list, dan audit tidak berubah. Tanpa percakapan, tidak
// ada conversation fiktif: task dan agent terkait lewat Run/project.
// Async: balik segera, progres lewat event playbook:step + run:update.
func (a *App) PlaybookRun(id, projectID, convID string) (PlaybookRunView, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return PlaybookRunView{}, fmt.Errorf("proyek wajib untuk menjalankan playbook")
	}
	if _, err := a.workspaceEntry(projectID); err != nil {
		return PlaybookRunView{}, err
	}
	list, err := a.loadPlaybooks()
	if err != nil {
		return PlaybookRunView{}, err
	}
	var pb *Playbook
	for i := range list {
		if list[i].ID == id {
			pb = &list[i]
			break
		}
	}
	if pb == nil {
		return PlaybookRunView{}, fmt.Errorf("playbook %q tidak ditemukan", id)
	}
	if convID != "" {
		conv, err := a.db.GetConversation(a.ctx, convID)
		if err != nil {
			return PlaybookRunView{}, fmt.Errorf("percakapan tidak ditemukan: %w", err)
		}
		if conv.WorkspaceID != projectID {
			return PlaybookRunView{}, fmt.Errorf("percakapan %s bukan milik proyek %s", convID, projectID)
		}
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	a.playbookMu.Lock()
	defer a.playbookMu.Unlock()
	if a.closingPlaybooks || !a.activity.enter() {
		return PlaybookRunView{}, fmt.Errorf("the app is shutting down")
	}
	run, err := a.runs.Create(ctx, store.Run{
		ConversationID: convID, ProjectID: projectID,
		Trigger: store.RunTriggerPlaybook, PlaybookID: pb.ID,
	})
	if err != nil {
		a.activity.leave()
		return PlaybookRunView{}, err
	}
	if _, err := a.runs.Start(ctx, run.ID); err != nil {
		a.activity.leave()
		_ = a.runs.Finish(ctx, run.ID, store.RunStatusFailed, "start", map[string]any{"reason": "start"})
		return PlaybookRunView{}, err
	}
	view := PlaybookRunView{PlaybookID: pb.ID, ProjectID: projectID, ConvID: convID, RunID: run.ID, Steps: len(pb.Steps)}
	a.audit.Record(audit.EventPlaybookRun, "", "", audit.Detail{
		"playbook": pb.Name, "project": projectID, "conv": convID, "steps": len(pb.Steps), "run": run.ID,
	}, audit.OutcomeOk)
	a.playbookWG.Add(1)
	go func() {
		defer a.activity.leave()
		defer a.playbookWG.Done()
		a.runPlaybook(*pb, projectID, convID, run.ID)
	}()
	return view, nil
}

// waitPlaybookTask waits for a step task while projecting its real status
// onto the Run: approval resolution transitions waiting_approval -> executing
// as soon as the approved task actually starts running. It never schedules or
// executes anything; taskmgr owns execution.
func (a *App) waitPlaybookTask(ctx context.Context, runID, taskID string, onPause, onResume func()) error {
	wasPaused := false
	for {
		row, err := a.db.GetTask(ctx, taskID)
		if err != nil {
			return err
		}
		st := taskmgr.Status(row.Status)
		if st.Terminal() {
			if wasPaused && onResume != nil {
				onResume()
			}
			return nil
		}
		if st == taskmgr.StatusPaused {
			a.runs.PauseForRun(context.Background(), runID)
			if !wasPaused {
				wasPaused = true
				if onPause != nil {
					onPause()
				}
			}
		} else if st == taskmgr.StatusQueued || st == taskmgr.StatusRunning {
			if wasPaused {
				wasPaused = false
				if onResume != nil {
					onResume()
				}
			}
			if cur, gerr := a.db.GetRun(ctx, runID); gerr == nil &&
				(cur.Status == store.RunStatusWaitingApproval || cur.Status == store.RunStatusPaused || cur.Status == store.RunStatusPausing) {
				_, _ = a.runs.Transition(ctx, runID, store.RunStatusExecuting, "", nil)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// runPlaybook badan runner. Jalankan di goroutine PlaybookRun.
func (a *App) runPlaybook(pb Playbook, projectID, convID, runID string) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = gateway.WithRunID(ctx, runID)
	ctx = gateway.WithProjectID(ctx, projectID)
	statusCtx := context.Background()
	taskByStep := map[int]string{} // 1-based
	total := len(pb.Steps)

	addEvent := func(kind, label, taskID string, detail map[string]any) {
		_, _ = a.runs.AddEvent(statusCtx, runID, kind, label, taskID, "", detail)
	}
	finish := func(status, errorKind string, outcome map[string]any) {
		_ = a.runs.Finish(statusCtx, runID, status, errorKind, outcome)
	}
	emit := func(step int, status, taskID, errMsg string) {
		a.desktop.emit("playbook:step", PlaybookStepEvent{
			PlaybookID: pb.ID, ProjectID: projectID, RunID: runID, Name: pb.Name, ConvID: convID,
			Step: step, Total: total, Status: status, TaskID: taskID, Error: errMsg,
		})
	}

	addEvent("playbook.started", "Playbook started: "+pb.Name, "", map[string]any{"steps": total, "playbookId": pb.ID})
	for i, step := range pb.Steps {
		n := i + 1
		if ctx.Err() != nil {
			finish(store.RunStatusFailed, "interrupted", map[string]any{"step": n, "tool": step.Tool})
			return
		}
		clean, err := substituteSlots(step.Params, taskByStep)
		if err != nil {
			emit(n, "failed", "", err.Error())
			addEvent("step.failed", fmt.Sprintf("Playbook step %d failed: %s", n, step.Tool), "", map[string]any{"step": n, "tool": step.Tool})
			finish(store.RunStatusFailed, "invalid_step", map[string]any{"step": n, "tool": step.Tool})
			return
		}
		emit(n, "running", "", "")
		addEvent("step.started", fmt.Sprintf("Playbook step %d: %s", n, step.Tool), "", map[string]any{"step": n, "tool": step.Tool})
		// Shutdown may have started while publishing progress. An inline
		// step can complete without ever consulting the task manager.
		if ctx.Err() != nil {
			finish(store.RunStatusFailed, "interrupted", map[string]any{"step": n, "tool": step.Tool})
			return
		}
		res := a.gateway.Execute(ctx, step.Tool, clean, convID, nil)
		switch res.Status {
		case "ok":
			if res.TaskID == "" {
				// Utility inline: selesai seketika, tidak bisa dirujuk.
				emit(n, "done", "", "")
				addEvent("step.completed", fmt.Sprintf("Playbook step %d completed: %s", n, step.Tool), "", map[string]any{"step": n, "tool": step.Tool})
				continue
			}
			taskByStep[n] = res.TaskID
			emit(n, "running", res.TaskID, "")
		case "pending_confirmation":
			// Task diparkir menunggu user — inbox approvals yang sudah
			// ada yang menanganinya. Runner menunggu keputusan.
			taskByStep[n] = res.TaskID
			emit(n, "waiting", res.TaskID, "")
			if cur, gerr := a.db.GetRun(statusCtx, runID); gerr == nil && !store.RunTerminal(cur.Status) {
				_, _ = a.runs.Transition(statusCtx, runID, store.RunStatusWaitingApproval, "", map[string]any{"step": n, "taskId": res.TaskID, "tool": step.Tool})
			}
			addEvent("step.waiting", fmt.Sprintf("Playbook step %d waiting for approval: %s", n, step.Tool), res.TaskID, map[string]any{"step": n, "tool": step.Tool})
		default:
			emit(n, "failed", res.TaskID, res.Error)
			addEvent("step.failed", fmt.Sprintf("Playbook step %d rejected: %s", n, step.Tool), res.TaskID, map[string]any{"step": n, "tool": step.Tool, "status": res.Status})
			finish(store.RunStatusFailed, "gateway_"+res.Status, map[string]any{"step": n, "tool": step.Tool})
			return
		}

		if res.TaskID == "" {
			continue
		}
		// Tunggu task terminal, projecting approval/pause/resume state onto
		// the Run while the task executes.
		stepN := n
		stepTool := step.Tool
		stepTaskID := res.TaskID
		err = a.waitPlaybookTask(ctx, runID, res.TaskID,
			func() {
				emit(stepN, "paused", stepTaskID, "task paused — resume it from the task drawer to continue")
				addEvent("step.paused", fmt.Sprintf("Playbook step %d paused: %s", stepN, stepTool), stepTaskID, map[string]any{"step": stepN, "tool": stepTool})
			},
			func() {
				emit(stepN, "running", stepTaskID, "")
				addEvent("step.resumed", fmt.Sprintf("Playbook step %d resumed: %s", stepN, stepTool), stepTaskID, map[string]any{"step": stepN, "tool": stepTool})
			})
		if err != nil {
			if ctx.Err() != nil {
				addEvent("step.interrupted", fmt.Sprintf("Playbook step %d interrupted", n), res.TaskID, map[string]any{"step": n, "tool": step.Tool})
				finish(store.RunStatusFailed, "interrupted", map[string]any{"step": n, "tool": step.Tool})
				return // app shutdown — task tetap berjalan milik taskmgr
			}
			emit(n, "failed", res.TaskID, err.Error())
			addEvent("step.failed", fmt.Sprintf("Playbook step %d failed: %s", n, step.Tool), res.TaskID, map[string]any{"step": n, "tool": step.Tool})
			finish(store.RunStatusFailed, "task_wait", map[string]any{"step": n, "tool": step.Tool})
			return
		}
		// Resumed from waiting_approval; paused tasks keep the Run paused.
		if cur, gerr := a.db.GetRun(statusCtx, runID); gerr == nil && cur.Status == store.RunStatusWaitingApproval {
			_, _ = a.runs.Transition(statusCtx, runID, store.RunStatusExecuting, "", nil)
		}
		row, err := a.db.GetTask(ctx, res.TaskID)
		if err != nil {
			emit(n, "failed", res.TaskID, err.Error())
			addEvent("step.failed", fmt.Sprintf("Playbook step %d failed: %s", n, step.Tool), res.TaskID, map[string]any{"step": n, "tool": step.Tool})
			finish(store.RunStatusFailed, "task_lookup", map[string]any{"step": n, "tool": step.Tool})
			return
		}
		if state, final := playbookStatusFinal(taskmgr.Status(row.Status)); !final {
			// Paused oleh user: jangan buang waktu menunggu — hentikan
			// run di sini; task bisa di-resume lewat drawer.
			if row.Status == string(taskmgr.StatusPaused) {
				a.runs.PauseForRun(statusCtx, runID)
			}
			addEvent("step.paused", fmt.Sprintf("Playbook step %d paused: %s", n, step.Tool), res.TaskID, map[string]any{"step": n, "tool": step.Tool, "status": row.Status})
			emit(n, "paused", res.TaskID, "task "+string(row.Status)+" — playbook berhenti di langkah "+strconv.Itoa(n))
			return
		} else if state == "failed" {
			reason := ""
			if row.FailReason != nil {
				reason = ": " + *row.FailReason
			}
			emit(n, "failed", res.TaskID, "task "+string(row.Status)+reason)
			addEvent("step.failed", fmt.Sprintf("Playbook step %d failed: %s", n, step.Tool), res.TaskID, map[string]any{"step": n, "tool": step.Tool, "status": row.Status})
			status := store.RunStatusFailed
			errKind := "step_failed"
			if row.Status == string(taskmgr.StatusCanceled) {
				status = store.RunStatusCanceled
				errKind = "step_canceled"
			}
			finish(status, errKind, map[string]any{"step": n, "taskId": res.TaskID, "tool": step.Tool, "status": row.Status})
			return
		}
		emit(n, "done", res.TaskID, "")
		addEvent("step.completed", fmt.Sprintf("Playbook step %d completed: %s", n, step.Tool), res.TaskID, map[string]any{"step": n, "tool": step.Tool})
	}
	emit(0, "done", "", "") // ringkasan: run selesai semua langkah
	addEvent("playbook.completed", "Playbook completed: "+pb.Name, "", map[string]any{"steps": total, "playbookId": pb.ID})
	finish(store.RunStatusCompleted, "", map[string]any{"steps": total})
}

// slotRe pola slot {{N}}.
var slotRe = regexp.MustCompile(`\{\{(\d+)\}\}`)

// slotRefsIn mengumpulkan nomor slot yang dirujuk params.
func slotRefsIn(params map[string]any) []int {
	seen := map[int]bool{}
	for _, v := range params {
		s, ok := v.(string)
		if !ok {
			continue
		}
		for _, m := range slotRe.FindAllStringSubmatch(s, -1) {
			n, err := strconv.Atoi(m[1])
			if err == nil {
				seen[n] = true
			}
		}
	}
	out := make([]int, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	return out
}

// substituteSlots mengganti {{N}} dengan "task:<id>" langkah ke-N yang
// SUDAH berjalan. Hanya nilai string tingkat atas (param playbook
// berbentuk datar; targets/dll. selalu string).
func substituteSlots(params map[string]any, taskByStep map[int]string) (map[string]any, error) {
	if len(params) == 0 {
		return params, nil
	}
	out := make(map[string]any, len(params))
	for k, v := range params {
		s, ok := v.(string)
		if !ok || !strings.Contains(s, "{{") {
			out[k] = v
			continue
		}
		var subErr error
		replaced := slotRe.ReplaceAllStringFunc(s, func(m string) string {
			n, _ := strconv.Atoi(slotRe.FindStringSubmatch(m)[1])
			id, done := taskByStep[n]
			if !done {
				subErr = fmt.Errorf("slot {{%d}} dirujuk sebelum langkah itu berjalan", n)
				return m
			}
			return "task:" + id
		})
		if subErr != nil {
			return nil, subErr
		}
		out[k] = replaced
	}
	return out, nil
}

// playbookRunsCount menghitung run yang sedang berjalan untuk test
// (PlaybookRun async; test menunggu lewat WaitGroup App).
func (a *App) playbookRunsWait() {
	a.playbookWG.Wait()
}
