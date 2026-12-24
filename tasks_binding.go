package main

// tasks_binding.go — binding task: daftar/detail, hasil, log, artifact,
// pause/resume/cancel, approval gate, penilaian deteksi, dan konversi DTO.
// Retry task tetap di task_retry.go; eksekusi tetap milik taskmgr.

import (
	"encoding/json"
	"fmt"

	"agent1337/internal/audit"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
)

// ============ tasks ============

// TaskList mengembalikan task terbaru (dari DB) dengan counter.
func (a *App) TaskList() ([]taskmgr.DTO, error) {
	rows, err := a.db.ListTasks(a.ctx, 100)
	if err != nil {
		return nil, err
	}
	out := make([]taskmgr.DTO, 0, len(rows))
	for _, row := range rows {
		if t, ok := a.tasks.Get(row.ID); ok {
			out = append(out, t.SnapshotDTO())
		} else {
			out = append(out, a.taskDTO(row))
		}
	}
	return out, nil
}

// TaskGet mengembalikan satu task by ID.
func (a *App) TaskGet(id string) (taskmgr.DTO, error) {
	// Task aktif di memori: DTO punya progres live.
	if t, ok := a.tasks.Get(id); ok {
		return t.SnapshotDTO(), nil
	}
	row, err := a.db.GetTask(a.ctx, id)
	if err != nil {
		return taskmgr.DTO{}, err
	}
	return a.taskDTO(row), nil
}

func (a *App) taskDTO(row store.Task) taskmgr.DTO {
	counters, _ := a.db.GetCounters(a.ctx, row.ID)
	var params map[string]any
	_ = json.Unmarshal([]byte(row.Params), &params)
	projectID := ""
	if row.RunID != "" {
		if run, rerr := a.db.GetRun(a.ctx, row.RunID); rerr == nil {
			projectID = run.ProjectID
		}
	}
	if projectID == "" && row.ConversationID != nil && *row.ConversationID != "" {
		if conv, cerr := a.db.GetConversation(a.ctx, *row.ConversationID); cerr == nil {
			projectID = conv.WorkspaceID
		}
	}
	dto := taskmgr.DTO{
		ID: row.ID, Tool: row.Tool, ToolVersion: row.ToolVersion,
		Status: row.Status, RunID: row.RunID, ProjectID: projectID,
		Params: params, Workdir: row.Workdir,
		CreatedAt: row.CreatedAt, Counters: counters,
		Detection: row.Detection, DetectionNote: row.DetectionNote,
		DetectionRule: row.DetectionRule,
		GateLevel:     row.GateLevel,
		GateReason:    row.GateReason,
		GateSubject:   row.GateSubject,
		GateDecision:  row.GateDecision,
	}
	if row.ConversationID != nil {
		dto.ConvID = *row.ConversationID
	}
	if row.FailReason != nil {
		dto.FailReason = *row.FailReason
	}
	if row.StartedAt != nil {
		dto.StartedAt = *row.StartedAt
	}
	if row.FinishedAt != nil {
		dto.FinishedAt = *row.FinishedAt
	}
	return dto
}

// TaskResultsPage mengembalikan satu halaman hasil + total dengan
// filter state/search dan sort kolom (PLAN/05 §4.2).
func (a *App) TaskResultsPage(taskID, state, search, sortBy, sortDir string, offset, limit int) (ResultPage, error) {
	rows, total, err := a.db.QueryResultsFiltered(a.ctx, taskID, store.ResultQuery{
		State: state, Search: search, SortBy: sortBy, SortDir: sortDir,
		Offset: offset, Limit: limit,
	})
	if err != nil {
		return ResultPage{}, err
	}
	return ResultPage{Rows: rows, Total: total}, nil
}

// ResultPage payload TaskResultsPage.
type ResultPage struct {
	Rows  []store.ResultRow `json:"rows"`
	Total int               `json:"total"`
}

// EngagementSummary mengembalikan agregat hasil seluruh task milik satu
// percakapan: target, port terbuka, dan temuan per severity. Read-only.
func (a *App) EngagementSummary(conversationID string) (store.EngagementSummary, error) {
	return a.db.EngagementSummary(a.ctx, conversationID)
}

// TaskLogs mengembalikan baris log setelah seq tertentu. Untuk task
// aktif memakai ring buffer (re-attach cepat), sisanya DB.
func (a *App) TaskLogs(taskID string, afterSeq int64, limit int) ([]store.LogRow, error) {
	if t, ok := a.tasks.Get(taskID); ok {
		return t.Ring().After(afterSeq, limit), nil
	}
	return a.db.QueryLogsAfter(a.ctx, taskID, afterSeq, limit)
}

// TaskLogTail mengembalikan N baris log terakhir (buka detail task panjang).
func (a *App) TaskLogTail(taskID string, limit int) ([]store.LogRow, error) {
	if t, ok := a.tasks.Get(taskID); ok {
		all := t.Ring().Snapshot()
		if len(all) > limit {
			all = all[len(all)-limit:]
		}
		return all, nil
	}
	return a.db.QueryLogsTail(a.ctx, taskID, limit)
}

// TaskArtifacts mengembalikan daftar artifact task + path absolut.
func (a *App) TaskArtifacts(taskID string) ([]store.Artifact, error) {
	return a.db.ListArtifacts(a.ctx, taskID)
}

// TaskCancel meminta pembatalan task (latensi rendah, bukan via LLM — M5).
func (a *App) TaskCancel(taskID string) error {
	return a.tasks.Cancel(taskID)
}

// TaskPause menjeda task yang sedang berjalan (PLAN/04 §7). Operasi UI
// langsung latensi rendah — pola sama dengan TaskCancel, bukan tool LLM.
func (a *App) TaskPause(taskID string) error {
	return a.tasks.Pause(taskID)
}

// TaskResume melanjutkan task yang paused persis dari titik jeda.
func (a *App) TaskResume(taskID string) error {
	return a.tasks.Resume(taskID)
}

// TaskApprove melepas satu task ber-gate ke antrean eksekusi. Ini
// satu-satunya jalan masuk perintah berisiko tinggi, jadi audit-nya
// tidak boleh dilewati: nama approver dan level risiko ikut terekam
// (PLAN/11 §2.4).
func (a *App) TaskApprove(taskID string) error {
	t, ok := a.tasks.Get(taskID)
	if !ok {
		return fmt.Errorf("task %s tidak ditemukan", taskID)
	}
	level, reason, subject, _ := t.GateSnapshot()
	if err := a.tasks.Approve(taskID); err != nil {
		return err
	}
	if err := a.audit.Record(audit.EventShellApproved, t.Tool, taskID, audit.Detail{
		"approver": ApproverLocalUser, "riskLevel": level, "reason": reason, "subject": subject,
	}, audit.OutcomeOk); err != nil {
		a.logger.Error("app: audit shell approval", "err", err)
	}
	return nil
}

// TaskDeny menolak task ber-gate. Tidak ada yang dieksekusi; alasannya
// dicatat supaya agent bisa menjelaskan ke user kenapa langkahnya batal.
func (a *App) TaskDeny(taskID, reason string) error {
	t, ok := a.tasks.Get(taskID)
	if !ok {
		return fmt.Errorf("task %s tidak ditemukan", taskID)
	}
	level, why, subject, _ := t.GateSnapshot()
	if reason == "" {
		reason = "denied_by_user"
	}
	if err := a.tasks.Deny(taskID, reason); err != nil {
		return err
	}
	if err := a.audit.Record(audit.EventShellDenied, t.Tool, taskID, audit.Detail{
		"approver": ApproverLocalUser, "riskLevel": level, "reason": why,
		"subject": subject, "denyReason": reason,
	}, audit.OutcomeRejected); err != nil {
		a.logger.Error("app: audit shell denial", "err", err)
	}
	return nil
}

// ApproverLocalUser adalah identitas approver yang tercatat di audit.
// Aplikasi ini desktop-scope dan tidak punya login, jadi persetujuan
// selalu datang dari orang yang memegang mesin — bukan dari model.
const ApproverLocalUser = "local-user"

// TaskSetDetection menyimpan penilaian deteksi blue team untuk satu task
// (purple workflow): detected | not_detected | unknown + catatan + rule ID.
// Hanya user yang menilai — model tidak bisa menyentuh ini.
func (a *App) TaskSetDetection(taskID, detection, note, rule string) error {
	switch detection {
	case "detected", "not_detected", "unknown", "":
		// ok
	default:
		return fmt.Errorf("nilai detection tidak valid: %q", detection)
	}
	if err := a.db.SetTaskDetection(a.ctx, taskID, detection, note, rule); err != nil {
		return err
	}
	if err := a.audit.Record(audit.EventDetectionChange, "", taskID, audit.Detail{
		"detection": detection, "rule": rule,
	}, audit.OutcomeOk); err != nil {
		a.logger.Error("app: audit detection change", "err", err)
	}
	return nil
}
