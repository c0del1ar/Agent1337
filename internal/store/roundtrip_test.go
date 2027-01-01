package store

// Round-trip CRUD untuk tabel yang dipakai semua report: tasks, messages,
// results, logs, artifacts, conversations. db_test.go sudah menutup migrasi
// dan agents_test.go pohon agen; yang belum ada adalah "tulis lewat satu API,
// baca lewat API lain, nilainya benar" untuk kolom yang dirender pengguna.
//
// Catatan: coverage dihitung per paket. Test di package lain (agent, taskmgr)
// exercising store tetap dihitung ke package ITU, bukan ke store — itu sebabnya
// store pernah 35.9% padahal ada di setiap hot path.

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
)

func openRTDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// seedRTTask membuat task minimal supaya baris log/artifact punya induk yang
// sah (FOREIGN KEY).
func seedRTTask(t *testing.T, db *DB, id string) {
	t.Helper()
	if err := db.CreateTask(context.Background(), Task{
		ID: id, Tool: "seed", Status: "pending", CreatedAt: 1,
	}); err != nil {
		t.Fatalf("CreateTask %s: %v", id, err)
	}
}

func strp(s string) *string { return &s }
func i64p(v int64) *int64   { return &v }

func TestTaskRoundTripPreservesEveryColumn(t *testing.T) {
	db := openRTDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)

	task := Task{
		ID:             "task_rt_1",
		ConversationID: strp(convID),
		Tool:           "pe_analyze",
		ToolVersion:    "1.0.0",
		Status:         "pending",
		Params:         `{"targets":"att:x"}`,
		Workdir:        "/tmp/wd",
		CreatedAt:      1700000000,
		// Gate + detection diisi bersamaan: keduanya ditambahkan migrasi
		// terpisah (0003 gate, 0002 detection) dan kolomnya nullable.
		GateLevel:   "high",
		GateReason:  "writes files",
		GateSubject: "sample.exe",
	}
	if err := db.CreateTask(ctx, task); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	got, err := db.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if got.ConversationID == nil || *got.ConversationID != convID {
		t.Errorf("ConversationID = %v, ingin %q", got.ConversationID, convID)
	}
	if got.Tool != "pe_analyze" || got.ToolVersion != "1.0.0" {
		t.Errorf("tool = %q@%q, ingin pe_analyze@1.0.0", got.Tool, got.ToolVersion)
	}
	if got.Params != task.Params {
		t.Errorf("Params = %q, ingin %q", got.Params, task.Params)
	}
	if got.Workdir != "/tmp/wd" {
		t.Errorf("Workdir = %q, ingin /tmp/wd", got.Workdir)
	}
	if got.GateLevel != "high" || got.GateReason != "writes files" || got.GateSubject != "sample.exe" {
		t.Errorf("gate columns = %q/%q/%q, ingin high/writes files/sample.exe",
			got.GateLevel, got.GateReason, got.GateSubject)
	}
	// CreateTask SENGAJA tidak menulis kolom detection: verdict blue-team
	// datang belakangan lewat SetTaskDetection, bukan saat task disubmit.
	// Kalau diam-diam ikut terisi di sini, satu tool bisa "menandai" temuannya
	// sendiri sebelum penilaian independen.
	if got.Detection != "" || got.DetectionNote != "" || got.DetectionRule != "" {
		t.Errorf("detection harus kosong setelah CreateTask, dapat %q/%q/%q",
			got.Detection, got.DetectionNote, got.DetectionRule)
	}
	// Nullable harus tetap NULL, bukan jadi string kosong — kolom ini jadi
	// predicate query (StartedAt != NULL), jadi "" akan salah menyaring.
	if got.StartedAt != nil {
		t.Errorf("StartedAt = %v, ingin nil (belum mulai)", *got.StartedAt)
	}
}

func TestTaskGateDetectionAndStatusUpdates(t *testing.T) {
	db := openRTDB(t)
	ctx := context.Background()
	seedConv(t, db)

	if err := db.CreateTask(ctx, Task{
		ID: "task_upd", Tool: "ssh_audit", Status: "pending", CreatedAt: 1,
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	if err := db.SetGateDecision(ctx, "task_upd", "approved", 1700000500); err != nil {
		t.Fatalf("SetGateDecision: %v", err)
	}
	got, err := db.GetTask(ctx, "task_upd")
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if got.GateDecision != "approved" {
		t.Errorf("GateDecision = %q, ingin approved", got.GateDecision)
	}
	if got.GateDecidedAt == nil || *got.GateDecidedAt != 1700000500 {
		t.Errorf("GateDecidedAt = %v, ingin 1700000500", got.GateDecidedAt)
	}

	if err := db.SetTaskDetection(ctx, "task_upd", "not_detected", "clean", ""); err != nil {
		t.Fatalf("SetTaskDetection: %v", err)
	}
	if got, err = db.GetTask(ctx, "task_upd"); err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if got.Detection != "not_detected" || got.DetectionNote != "clean" {
		t.Errorf("detection = %q/%q, ingin not_detected/clean", got.Detection, got.DetectionNote)
	}
	// Gate tidak boleh tergerus oleh update detection.
	if got.GateDecision != "approved" {
		t.Errorf("GateDecision = %q setelah SetTaskDetection, ingin approved (tidak boleh reset)", got.GateDecision)
	}

	if err := db.UpdateTaskStatus(ctx, "task_upd", "failed", strp("timeout"), i64p(10), i64p(20)); err != nil {
		t.Fatalf("UpdateTaskStatus: %v", err)
	}
	if got, err = db.GetTask(ctx, "task_upd"); err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if got.Status != "failed" {
		t.Errorf("Status = %q, ingin failed", got.Status)
	}
	if got.FailReason == nil || *got.FailReason != "timeout" {
		t.Errorf("FailReason = %v, ingin timeout", got.FailReason)
	}
	if got.StartedAt == nil || *got.StartedAt != 10 {
		t.Errorf("StartedAt = %v, ingin 10", got.StartedAt)
	}
	if got.FinishedAt == nil || *got.FinishedAt != 20 {
		t.Errorf("FinishedAt = %v, ingin 20", got.FinishedAt)
	}
}

func TestUpdateTaskStatusIfNonTerminalRejectsTerminalDowngrade(t *testing.T) {
	db := openRTDB(t)
	ctx := context.Background()

	for _, terminal := range []string{"canceled", "completed", "completed_with_errors", "failed"} {
		t.Run(terminal, func(t *testing.T) {
			id := "task_guard_" + terminal
			if err := db.CreateTask(ctx, Task{
				ID: id, Tool: "guard", Status: "running", CreatedAt: 1,
			}); err != nil {
				t.Fatalf("CreateTask: %v", err)
			}
			updated, err := db.UpdateTaskStatusIfNonTerminal(ctx, id, terminal, strp("done"), nil, i64p(20))
			if err != nil || !updated {
				t.Fatalf("transition to %s = updated %v, err %v; want true/nil", terminal, updated, err)
			}
			for _, stale := range []string{"canceling", "running", "paused", "queued", "completed"} {
				if stale == terminal {
					continue
				}
				updated, err := db.UpdateTaskStatusIfNonTerminal(ctx, id, stale, nil, nil, nil)
				if err != nil {
					t.Fatalf("stale transition to %s: %v", stale, err)
				}
				if updated {
					t.Fatalf("terminal %s row accepted stale transition to %s", terminal, stale)
				}
				got, err := db.GetTask(ctx, id)
				if err != nil {
					t.Fatalf("GetTask: %v", err)
				}
				if got.Status != terminal {
					t.Fatalf("status after rejected %s -> %s = %s, want %s", terminal, stale, got.Status, terminal)
				}
			}
		})
	}

	// Nonterminal transitions remain allowed in sequence.
	if err := db.CreateTask(ctx, Task{
		ID: "task_guard_chain", Tool: "guard", Status: "queued", CreatedAt: 1,
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	for _, next := range []string{"running", "paused", "running", "canceling", "canceled"} {
		updated, err := db.UpdateTaskStatusIfNonTerminal(ctx, "task_guard_chain", next, nil, nil, nil)
		if err != nil || !updated {
			t.Fatalf("nonterminal chain step %s = updated %v, err %v", next, updated, err)
		}
	}
}

func TestListTasksFiltersAndTerminalSplit(t *testing.T) {
	db := openRTDB(t)
	ctx := context.Background()
	convA := seedConv(t, db)
	convB, err := db.CreateConversation(ctx, "other", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	for _, s := range []struct {
		id, conv, status string
	}{
		{"t_a1", convA, "done"},
		{"t_a2", convA, "running"},
		{"t_a3", convA, "queued"},
		{"t_a4", convA, "canceling"},
		{"t_a5", convA, "failed"},
		{"t_b1", convB.ID, "pending"},
	} {
		if err := db.CreateTask(ctx, Task{
			ID: s.id, ConversationID: strp(s.conv), Tool: "x", Status: s.status, CreatedAt: 1,
		}); err != nil {
			t.Fatalf("CreateTask %s: %v", s.id, err)
		}
	}

	all, err := db.ListTasks(ctx, 100)
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(all) != 6 {
		t.Errorf("ListTasks = %d rows, ingin 6", len(all))
	}

	// Limit harus dipatuhi — report capped, bukan dump semua.
	limited, err := db.ListTasks(ctx, 2)
	if err != nil {
		t.Fatalf("ListTasks(2): %v", err)
	}
	if len(limited) != 2 {
		t.Errorf("ListTasks(limit=2) = %d rows, ingin 2", len(limited))
	}

	byConv, err := db.ListTasksByConversation(ctx, convA, 100)
	if err != nil {
		t.Fatalf("ListTasksByConversation: %v", err)
	}
	if len(byConv) != 5 {
		t.Errorf("ListTasksByConversation(%s) = %d rows, ingin 5", convA, len(byConv))
	}

	// Recovery memakai ini: hanya task non-terminal yang boleh di-retry.
	// Recovery hanya Picking tiga status in-flight: queued, running,
	// canceling. "pending" (menunggu gate) TIDAK termasuk — itu punya jalur
	// sendiri di taskmgr, dan termasukkannya akan membuat Recover()
	// menjalankan ulang task yang masih menunggu persetujuan user.
	nonTerminal, err := db.ListNonTerminalTasks(ctx)
	if err != nil {
		t.Fatalf("ListNonTerminalTasks: %v", err)
	}
	if len(nonTerminal) != 3 {
		t.Fatalf("ListNonTerminalTasks = %d rows, ingin 3 (queued+running+canceling)", len(nonTerminal))
	}
	want := map[string]bool{"queued": true, "running": true, "canceling": true}
	for _, tk := range nonTerminal {
		if !want[tk.Status] {
			t.Errorf("ListNonTerminalTasks mengembalikan status %q yang bukan in-flight", tk.Status)
		}
	}
}

func TestCountersUpsertMerges(t *testing.T) {
	db := openRTDB(t)
	ctx := context.Background()

	seedRTTask(t, db, "task_c")

	if err := db.UpsertCounters(ctx, "task_c", map[string]int64{"hosts": 3, "open": 1}); err != nil {
		t.Fatalf("UpsertCounters: %v", err)
	}
	// Upsert adalah snapshot FINAL: menimpa, bukan menjumlah. Kalau diubah
	// jadi increment, re-run task akan melaporkan angka kumulatif yang salah.
	if err := db.UpsertCounters(ctx, "task_c", map[string]int64{"hosts": 2}); err != nil {
		t.Fatalf("UpsertCounters kedua: %v", err)
	}
	got, err := db.GetCounters(ctx, "task_c")
	if err != nil {
		t.Fatalf("GetCounters: %v", err)
	}
	if got["hosts"] != 2 {
		t.Errorf("counters[hosts] = %d, ingin 2 (snapshot menimpa, bukan menjumlah)", got["hosts"])
	}
	if got["open"] != 1 {
		t.Errorf("counters[open] = %d, ingin 1 (tidak tersentuh upsert kedua)", got["open"])
	}

	// Task tanpa counter -> map kosong, bukan error.
	if empty, err := db.GetCounters(ctx, "task_kosong"); err != nil || len(empty) != 0 {
		t.Errorf("GetCounters(task tanpa counter) = %v (err %v), ingin map kosong", empty, err)
	}
}

func TestMessageRoundTripWithToolCallsAndResults(t *testing.T) {
	db := openRTDB(t)
	ctx := context.Background()
	convID := seedConv(t, db)

	msg := Message{
		ID:             "msg_1",
		ConversationID: convID,
		Role:           "assistant",
		Content:        "menjalankan tool",
		ToolCalls: []ToolCallRecord{{
			ID: "call_1", Name: "pe_analyze",
			Args: map[string]any{"targets": "sample.exe"},
		}},
		ToolResults: []ToolResultRecord{{
			ID: "call_1", Status: "ok", TaskID: "task_m",
			Summary: json.RawMessage(`{"detected":1}`),
			Artifacts: []Artifact{{
				ID: "art_1", TaskID: "task_m", Name: "report.html",
				Path: "/tmp/r.html", Kind: "report", SizeBytes: 12, Entries: 3,
			}},
		}},
		Attachments: []string{"att_1"},
		CreatedAt:   1700000000,
	}
	if err := db.InsertMessage(ctx, msg); err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}

	got, err := db.ListMessages(ctx, convID)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("ListMessages = %d rows, ingin 1", len(got))
	}
	m := got[0]
	if m.Role != "assistant" || m.Content != "menjalankan tool" {
		t.Errorf("role/content = %q/%q, ingin assistant/menjalankan tool", m.Role, m.Content)
	}
	if len(m.ToolCalls) != 1 || m.ToolCalls[0].Name != "pe_analyze" {
		t.Fatalf("ToolCalls = %+v, ingin 1 call pe_analyze", m.ToolCalls)
	}
	// Args JSON harus balik sebagai map yang bisa dipakai, bukan string.
	if v, ok := m.ToolCalls[0].Args["targets"].(string); !ok || v != "sample.exe" {
		t.Errorf("ToolCalls[0].Args[targets] = %#v, ingin string \"sample.exe\"", m.ToolCalls[0].Args["targets"])
	}
	if len(m.ToolResults) != 1 {
		t.Fatalf("ToolResults = %d, ingin 1", len(m.ToolResults))
	}
	tr := m.ToolResults[0]
	if tr.Status != "ok" || tr.TaskID != "task_m" {
		t.Errorf("ToolResult status/task = %q/%q, ingin ok/task_m", tr.Status, tr.TaskID)
	}
	if len(tr.Artifacts) != 1 {
		t.Fatalf("Artifacts = %d, ingin 1", len(tr.Artifacts))
	}
	if tr.Artifacts[0].Name != "report.html" || tr.Artifacts[0].Entries != 3 {
		t.Errorf("Artifact = %q entries=%d, ingin report.html/3", tr.Artifacts[0].Name, tr.Artifacts[0].Entries)
	}
	if len(m.Attachments) != 1 || m.Attachments[0] != "att_1" {
		t.Errorf("Attachments = %v, ingin [att_1]", m.Attachments)
	}

	// Percakapan lain tidak boleh bocor.
	empty, err := db.ListMessages(ctx, "conv_tidak_ada")
	if err != nil {
		t.Fatalf("ListMessages(foreign): %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("ListMessages(percakapan lain) = %d rows, ingin 0", len(empty))
	}
}

func TestResultQueryFilterSortAndPaging(t *testing.T) {
	db := openRTDB(t)
	ctx := context.Background()
	seedRTTask(t, db, "task_r")

	// seq wajib unik per task (UNIQUE(task_id, seq)) — penomoran baris hasil.
	rows := []ResultRow{
		{Seq: 1, Target: "10.0.0.1", Port: 22, State: "open", Detail: "ssh", DurMS: 30},
		{Seq: 2, Target: "10.0.0.2", Port: 80, State: "closed", Detail: "http", DurMS: 10},
		{Seq: 3, Target: "10.0.0.3", Port: 443, State: "open", Detail: "https tls", DurMS: 20},
	}
	if err := db.InsertResults(ctx, "task_r", rows); err != nil {
		t.Fatalf("InsertResults: %v", err)
	}

	all, err := db.QueryResults(ctx, "task_r", "", 0, 100)
	if err != nil {
		t.Fatalf("QueryResults: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("QueryResults = %d rows, ingin 3", len(all))
	}

	open, err := db.QueryResults(ctx, "task_r", "open", 0, 100)
	if err != nil {
		t.Fatalf("QueryResults(open): %v", err)
	}
	if len(open) != 2 {
		t.Errorf("QueryResults(state=open) = %d, ingin 2", len(open))
	}

	n, err := db.CountResults(ctx, "task_r", "open")
	if err != nil {
		t.Fatalf("CountResults: %v", err)
	}
	if n != 2 {
		t.Errorf("CountResults(open) = %d, ingin 2", n)
	}
	if nAll, err := db.CountResults(ctx, "task_r", ""); err != nil || nAll != 3 {
		t.Errorf("CountResults(all) = %d (err %v), ingin 3", nAll, err)
	}

	// Filtered: search substring + sort by port desc, lalu paging.
	got, total, err := db.QueryResultsFiltered(ctx, "task_r", ResultQuery{
		Search: "10.0.0", SortBy: "port", SortDir: "desc",
	})
	if err != nil {
		t.Fatalf("QueryResultsFiltered: %v", err)
	}
	if total != 3 {
		t.Errorf("total = %d, ingin 3", total)
	}
	if len(got) != 3 || got[0].Port != 443 {
		t.Errorf("sort port desc = %v, ingin 443 di depan", got)
	}

	got, total, err = db.QueryResultsFiltered(ctx, "task_r", ResultQuery{
		State: "open", SortBy: "port", SortDir: "asc", Limit: 1,
	})
	if err != nil {
		t.Fatalf("QueryResultsFiltered(state+limit): %v", err)
	}
	if total != 2 {
		t.Errorf("total dengan filter state = %d, ingin 2 (total harus BEFORE limit)", total)
	}
	if len(got) != 1 || got[0].Port != 22 {
		t.Errorf("limit 1 = %+v, ingin satu baris port 22", got)
	}

	if _, total, err = db.QueryResultsFiltered(ctx, "task_r", ResultQuery{
		Search: "zzz-tidak-ada",
	}); err != nil || total != 0 {
		t.Errorf("search tanpa hasil = total %d (err %v), ingin 0", total, err)
	}
}

func TestLogAppendTailAndAfterCursor(t *testing.T) {
	db := openRTDB(t)
	ctx := context.Background()
	seedRTTask(t, db, "task_l")

	// Log menempel pada task lewat FOREIGN KEY — inilah integritas yang
	// menopang join log per-task di report.
	if err := db.InsertLogs(ctx, "task_hantu", []LogRow{
		{Seq: 1, TS: 10, Level: "info", Msg: "yatim"},
	}); err == nil {
		t.Error("InsertLogs untuk task tidak ada seharusnya error (FOREIGN KEY)")
	}

	if err := db.InsertLogs(ctx, "task_l", []LogRow{
		{Seq: 1, TS: 10, Level: "info", Msg: "mulai"},
		{Seq: 2, TS: 11, Level: "warn", Msg: "pelan"},
		{Seq: 3, TS: 12, Level: "info", Msg: "selesai"},
	}); err != nil {
		t.Fatalf("InsertLogs: %v", err)
	}
	// Batch kosong harus no-op, bukan error — emitter memanggilnya tiap tick.
	if err := db.InsertLogs(ctx, "task_l", nil); err != nil {
		t.Errorf("InsertLogs(nil) = %v, ingin no-op", err)
	}

	all, err := db.QueryLogsAfter(ctx, "task_l", 0, 100)
	if err != nil {
		t.Fatalf("QueryLogsAfter(0): %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("QueryLogsAfter(0) = %d, ingin 3", len(all))
	}

	// Kursor: hanya baris SEJAKJEKAK yang lewat — inilah yang dipakai live tail.
	after, err := db.QueryLogsAfter(ctx, "task_l", 2, 100)
	if err != nil {
		t.Fatalf("QueryLogsAfter(2): %v", err)
	}
	if len(after) != 1 || after[0].Seq != 3 {
		t.Errorf("QueryLogsAfter(2) = %+v, ingin hanya Seq 3", after)
	}

	tail, err := db.QueryLogsTail(ctx, "task_l", 2)
	if err != nil {
		t.Fatalf("QueryLogsTail: %v", err)
	}
	if len(tail) != 2 {
		t.Fatalf("QueryLogsTail(2) = %d, ingin 2", len(tail))
	}
	// Subquery mengambil N terakhir (DESC) lalu diurutkan ASC lagi, jadi
	// hasilnya URUT WAKTU NAIK — renderer bisa append tanpa mengurut ulang.
	if tail[0].Seq != 2 || tail[1].Seq != 3 {
		t.Errorf("QueryLogsTail urutan = %d,%d; ingin 2,3 (naik dalam jendela tail)",
			tail[0].Seq, tail[1].Seq)
	}
	if tail[0].Msg != "pelan" || tail[1].Msg != "selesai" {
		t.Errorf("isi tail = %q,%q; ingin pelan,selesai", tail[0].Msg, tail[1].Msg)
	}
}

func TestArtifactRoundTrip(t *testing.T) {
	db := openRTDB(t)
	ctx := context.Background()
	seedRTTask(t, db, "task_x")

	if err := db.InsertArtifact(ctx, Artifact{
		ID: "art_hantu", TaskID: "task_hantu", Name: "out.bin", Path: "/tmp/out.bin",
		Kind: "binary", SizeBytes: 2048,
	}); err == nil {
		t.Error("InsertArtifact untuk task tidak ada seharusnya error (FOREIGN KEY)")
	}

	if err := db.InsertArtifact(ctx, Artifact{
		ID: "art_a", TaskID: "task_x", Name: "out.bin", Path: "/tmp/out.bin",
		Kind: "binary", SizeBytes: 2048, Entries: 7, CreatedAt: 1700000000,
	}); err != nil {
		t.Fatalf("InsertArtifact: %v", err)
	}

	got, err := db.ListArtifacts(ctx, "task_x")
	if err != nil {
		t.Fatalf("ListArtifacts: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("ListArtifacts = %d, ingin 1", len(got))
	}
	if got[0].Name != "out.bin" || got[0].SizeBytes != 2048 || got[0].Entries != 7 {
		t.Errorf("artifact = %+v, ingin out.bin/2048/7", got[0])
	}

	// Artifact di task lain tidak boleh ikut.
	none, err := db.ListArtifacts(ctx, "task_lain")
	if err != nil {
		t.Fatalf("ListArtifacts(foreign): %v", err)
	}
	if len(none) != 0 {
		t.Errorf("ListArtifacts(task lain) = %d, ingin 0", len(none))
	}
}

func TestConversationListTouchAndGet(t *testing.T) {
	db := openRTDB(t)
	ctx := context.Background()

	first, err := db.CreateConversation(ctx, "percakapan pertama", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if first.Title != "percakapan pertama" {
		t.Errorf("Title = %q, ingin percakapan pertama", first.Title)
	}

	// Percakapan tanpa judul: touch MENGISI judul yang masih kosong.
	untitled, err := db.CreateConversation(ctx, "", "")
	if err != nil {
		t.Fatalf("CreateConversation kosong: %v", err)
	}
	if err := db.TouchConversation(ctx, untitled.ID, "judul dari giliran pertama"); err != nil {
		t.Fatalf("TouchConversation: %v", err)
	}
	if got, err := db.GetConversation(ctx, untitled.ID); err != nil {
		t.Fatalf("GetConversation: %v", err)
	} else if got.Title != "judul dari giliran pertama" {
		t.Errorf("Title kosong tidak diisi = %q, ingin \"judul dari giliran pertama\"", got.Title)
	}

	// Percakapan yang sudah berjudul tidak boleh ditimpa touch berikutnya —
	// judul yang diketik user bertahan lintas giliran.
	if err := db.TouchConversation(ctx, first.ID, "judul dari giliran berikutnya"); err != nil {
		t.Fatalf("TouchConversation (ada judul): %v", err)
	}
	got, err := db.GetConversation(ctx, first.ID)
	if err != nil {
		t.Fatalf("GetConversation: %v", err)
	}
	if got.Title != "percakapan pertama" {
		t.Errorf("Title ditimpa = %q, ingin \"percakapan pertama\" (judul user tidak boleh clobber)", got.Title)
	}

	// Touch tanpa title tetap menyegarkan updated_at (dipakai sorting).
	if err := db.TouchConversation(ctx, first.ID, ""); err != nil {
		t.Fatalf("TouchConversation tanpa title: %v", err)
	}

	if _, err := db.CreateConversation(ctx, "kedua", ""); err != nil {
		t.Fatalf("CreateConversation kedua: %v", err)
	}
	list, err := db.ListConversations(ctx, 100)
	if err != nil {
		t.Fatalf("ListConversations: %v", err)
	}
	if len(list) != 3 {
		t.Errorf("ListConversations = %d, ingin 3", len(list))
	}
	if capped, err := db.ListConversations(ctx, 1); err != nil || len(capped) != 1 {
		t.Errorf("ListConversations(1) = %d (err %v), ingin 1", len(capped), err)
	}
	// Terbaru dulu — tiga touch berurutan berarti updated_at harus mengurutkan.
	if list[0].UpdatedAt < list[len(list)-1].UpdatedAt {
		t.Errorf("ListConversations tidak terurut terbaru dulu: %+v", list)
	}

	if err := db.DeleteConversation(ctx, first.ID); err != nil {
		t.Fatalf("DeleteConversation: %v", err)
	}
	if _, err := db.GetConversation(ctx, first.ID); err == nil {
		t.Error("GetConversation setelah delete seharusnya error")
	}
}

func TestAttachmentRoundTripPreservesKindColumn(t *testing.T) {
	db := openRTDB(t)
	ctx := context.Background()

	// kind ditambahkan migrasi 0005 (ALTER TABLE ... ADD COLUMN kind default
	// 'targets'). InsertAttachment menormalisasi Kind kosong menjadi "targets"
	// karena string kosong EKSPLISIT menimpa DEFAULT kolom — jadi normalisasi
	// harus di kode, tidak bisa mengandalkan schema. Baris baru harus bisa
	// menyimpan "sample" (file untuk tool berbasis file, M-A).
	if err := db.InsertAttachment(ctx, Attachment{
		ID: "att_default", Filename: "lama.txt", Path: "/tmp/lama.txt",
		SHA256: "aa", SizeBytes: 3, LineCount: 1,
	}); err != nil {
		t.Fatalf("InsertAttachment tanpa kind: %v", err)
	}
	if err := db.InsertAttachment(ctx, Attachment{
		ID: "att_sample", Filename: "dump.bin", Path: "/tmp/dump.bin",
		SHA256: "bb", SizeBytes: 9, Kind: "sample",
	}); err != nil {
		t.Fatalf("InsertAttachment sample: %v", err)
	}

	// Kind kosong harus TERSIMPAN sebagai "targets", bukan "" — kosong akan
	// membuat ArtifactHex salah classifies lampiran.
	got, err := db.GetAttachment(ctx, "att_default")
	if err != nil {
		t.Fatalf("GetAttachment: %v", err)
	}
	if got.Kind != "targets" {
		t.Errorf("Kind default = %q, ingin targets (normalisasi InsertAttachment)", got.Kind)
	}
	if got.Filename != "lama.txt" || got.SHA256 != "aa" || got.SizeBytes != 3 {
		t.Errorf("attachment = %+v, ingin lama.txt/aa/3", got)
	}

	got, err = db.GetAttachment(ctx, "att_sample")
	if err != nil {
		t.Fatalf("GetAttachment sample: %v", err)
	}
	if got.Kind != "sample" {
		t.Errorf("Kind = %q, ingin sample (kolom hasil migrasi 0005 tidak tersimpan)", got.Kind)
	}
	if got.Filename != "dump.bin" {
		t.Errorf("Filename = %q, ingin dump.bin", got.Filename)
	}

	// GetAttachments all-or-nothing: satu id hilang menggagalkan SELURUH
	// batch (frontend sudah menyaring id lebih dulu), dan urutan hasil mengikuti
	// urutan id yang pemanggil kirim — bukan urutan baris di DB.
	batch, err := db.GetAttachments(ctx, []string{"att_default", "att_sample"})
	if err != nil {
		t.Fatalf("GetAttachments: %v", err)
	}
	if len(batch) != 2 {
		t.Fatalf("GetAttachments = %d, ingin 2", len(batch))
	}
	if batch[0].ID != "att_default" || batch[1].ID != "att_sample" {
		t.Errorf("urutan batch = %q,%q; ingin att_default,att_sample (urutan pemanggil)",
			batch[0].ID, batch[1].ID)
	}
	if _, err := db.GetAttachments(ctx, []string{"att_sample", "att_hilang"}); err == nil {
		t.Error("GetAttachments dengan id hilang seharusnya error (all-or-nothing)")
	}
}
