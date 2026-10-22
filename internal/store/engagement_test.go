package store

import (
	"context"
	"path/filepath"
	"testing"
)

func openEngagementDB(t *testing.T) (*DB, context.Context) {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db, context.Background()
}

// seedEngagementTask membuat task yang menempel ke satu percakapan.
func seedEngagementTask(t *testing.T, db *DB, ctx context.Context, id, convID, status string) {
	t.Helper()
	if err := db.CreateTask(ctx, Task{
		ID: id, ConversationID: strp(convID), Tool: "port_scan",
		ToolVersion: "1", Status: status, Params: "{}", Workdir: "/tmp",
		CreatedAt: 100, StartedAt: int64p(110), FinishedAt: int64p(120),
	}); err != nil {
		t.Fatalf("CreateTask %s: %v", id, err)
	}
}

func int64p(v int64) *int64 { return &v }

func TestEngagementSummaryCountsDistinctPortsAcrossRuns(t *testing.T) {
	db, ctx := openEngagementDB(t)
	conv, err := db.CreateConversation(ctx, "eng", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	seedEngagementTask(t, db, ctx, "t1", conv.ID, "completed")
	seedEngagementTask(t, db, ctx, "t2", conv.ID, "completed")
	seedEngagementTask(t, db, ctx, "t3", conv.ID, "failed")

	// Run 1 memindai 10.0.0.1 dan menemukan 22/80.
	if err := db.InsertResults(ctx, "t1", []ResultRow{
		{Seq: 1, Target: "10.0.0.1", Port: 22, State: "open", Detail: "ssh"},
		{Seq: 2, Target: "10.0.0.1", Port: 80, State: "open", Detail: "http"},
		{Seq: 3, Target: "10.0.0.1", Port: 443, State: "closed"},
	}); err != nil {
		t.Fatalf("InsertResults t1: %v", err)
	}
	// Run 2 memindai host yang sama lagi dan menemukan port yang sama,
	// plus satu port baru. Ini kasus yang membuat penjumlahan counter
	// per task salah: 22/80 tidak boleh jadi dua kali.
	if err := db.InsertResults(ctx, "t2", []ResultRow{
		{Seq: 1, Target: "10.0.0.1", Port: 22, State: "open", Detail: "ssh"},
		{Seq: 2, Target: "10.0.0.1", Port: 80, State: "open", Detail: "http"},
		{Seq: 3, Target: "10.0.0.2", Port: 8080, State: "open", Detail: "http-alt"},
	}); err != nil {
		t.Fatalf("InsertResults t2: %v", err)
	}

	got, err := db.EngagementSummary(ctx, conv.ID)
	if err != nil {
		t.Fatalf("EngagementSummary: %v", err)
	}
	if got.Tasks != 3 {
		t.Errorf("Tasks = %d, ingin 3", got.Tasks)
	}
	if got.Failed != 1 {
		t.Errorf("Failed = %d, ingin 1", got.Failed)
	}
	if got.Targets != 2 {
		t.Errorf("Targets = %d, ingin 2 (10.0.0.1, 10.0.0.2)", got.Targets)
	}
	if got.OpenPorts != 3 {
		t.Errorf("OpenPorts = %d, ingin 3 (22, 80, 8080 — duplikat antar-run tidak dihitung)", got.OpenPorts)
	}
	if got.Rows != 6 {
		t.Errorf("Rows = %d, ingin 6", got.Rows)
	}
	if len(got.TopTargets) != 2 {
		t.Fatalf("TopTargets = %+v, ingin 2", got.TopTargets)
	}
	// 10.0.0.1 punya 2 port terbuka, 10.0.0.2 punya 1 — urut terbanyak dulu.
	if got.TopTargets[0].Target != "10.0.0.1" || got.TopTargets[0].Open != 2 {
		t.Errorf("TopTargets[0] = %+v, ingin 10.0.0.1 dengan 2 port", got.TopTargets[0])
	}
}

func TestEngagementSummaryCountsFindingsBySeverity(t *testing.T) {
	db, ctx := openEngagementDB(t)
	conv, err := db.CreateConversation(ctx, "eng", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	seedEngagementTask(t, db, ctx, "t1", conv.ID, "completed")

	if err := db.InsertResults(ctx, "t1", []ResultRow{
		{Seq: 1, Target: "pkg:npm/lodash@4", State: "vulnerable", Extra: `{"severity":"high"}`},
		{Seq: 2, Target: "pkg:npm/lodash@4", State: "vulnerable", Extra: `{"severity":"MODERATE"}`},
		{Seq: 3, Target: "CVE-2030-0001", State: "known", Extra: `{"cvss_severity":"Critical"}`},
		// Label yang tidak masuk skala tidak boleh dihitung sebagai temuan.
		{Seq: 4, Target: "CVE-2030-0002", State: "unknown", Extra: `{"cvss_severity":"unknown"}`},
		// Payload rusak diabaikan, bukan menggagalkan agregat.
		{Seq: 5, Target: "CVE-2030-0003", State: "error", Extra: `{bukan json`},
		{Seq: 6, Target: "CVE-2030-0004", State: "known"},
	}); err != nil {
		t.Fatalf("InsertResults: %v", err)
	}

	got, err := db.EngagementSummary(ctx, conv.ID)
	if err != nil {
		t.Fatalf("EngagementSummary: %v", err)
	}
	if got.Findings != 3 {
		t.Errorf("Findings = %d, ingin 3", got.Findings)
	}
	want := map[string]int{"high": 1, "medium": 1, "critical": 1}
	for k, v := range want {
		if got.Severity[k] != v {
			t.Errorf("Severity[%s] = %d, ingin %d (semua: %v)", k, got.Severity[k], v, got.Severity)
		}
	}
	if _, ok := got.Severity["unknown"]; ok {
		t.Errorf("Severity memuat 'unknown', ingin label non-skala diabaikan: %v", got.Severity)
	}
}

func TestEngagementSummaryIsScopedToConversation(t *testing.T) {
	db, ctx := openEngagementDB(t)
	mine, err := db.CreateConversation(ctx, "mine", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	other, err := db.CreateConversation(ctx, "other", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	seedEngagementTask(t, db, ctx, "t1", mine.ID, "completed")
	seedEngagementTask(t, db, ctx, "t2", other.ID, "completed")
	if err := db.InsertResults(ctx, "t1", []ResultRow{
		{Seq: 1, Target: "10.0.0.1", Port: 22, State: "open"},
	}); err != nil {
		t.Fatalf("InsertResults t1: %v", err)
	}
	if err := db.InsertResults(ctx, "t2", []ResultRow{
		{Seq: 1, Target: "192.168.0.9", Port: 3389, State: "open"},
	}); err != nil {
		t.Fatalf("InsertResults t2: %v", err)
	}

	got, err := db.EngagementSummary(ctx, mine.ID)
	if err != nil {
		t.Fatalf("EngagementSummary: %v", err)
	}
	if got.Tasks != 1 || got.OpenPorts != 1 || got.Targets != 1 {
		t.Errorf("ringkasan bocor antar percakapan: %+v", got)
	}
	if got.TopTargets[0].Target != "10.0.0.1" {
		t.Errorf("TopTargets[0] = %q, ingin 10.0.0.1", got.TopTargets[0].Target)
	}
}

func TestEngagementSummaryRejectsEmptyConversation(t *testing.T) {
	db, ctx := openEngagementDB(t)
	// Tanpa filter, query ini akan membaca seluruh tabel hasil dan
	// mengembalikan angka global yang tampak seperti angka percakapan.
	if _, err := db.EngagementSummary(ctx, ""); err == nil {
		t.Fatal("EngagementSummary(\"\") = nil error, ingin error")
	}
}

func TestEngagementSummarySkipsRowsWithoutTarget(t *testing.T) {
	db, ctx := openEngagementDB(t)
	conv, err := db.CreateConversation(ctx, "eng", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	seedEngagementTask(t, db, ctx, "t1", conv.ID, "completed")
	if err := db.InsertResults(ctx, "t1", []ResultRow{
		{Seq: 1, Target: "", Port: 22, State: "open"},
		{Seq: 2, Target: "   ", Port: 80, State: "open"},
		{Seq: 3, Target: "10.0.0.1", Port: 22, State: "open"},
	}); err != nil {
		t.Fatalf("InsertResults: %v", err)
	}

	got, err := db.EngagementSummary(ctx, conv.ID)
	if err != nil {
		t.Fatalf("EngagementSummary: %v", err)
	}
	if got.Targets != 1 || got.OpenPorts != 1 || got.Rows != 1 {
		t.Errorf("baris tanpa target ikut terhitung: %+v", got)
	}
}

// TestResultSeverityCountsNormalizesAndIgnoresJunk: hitungan per severity
// harus memakai skala yang sama dengan UI, membaca dua kunci yang dipakai
// tool, dan tidak gagal pada payload yang bukan JSON.
func TestResultSeverityCountsNormalizesAndIgnoresJunk(t *testing.T) {
	db, ctx := openEngagementDB(t)
	if err := db.CreateTask(ctx, Task{
		ID: "t_sev", Tool: "osv_query", ToolVersion: "1", Status: "completed",
		Params: "{}", Workdir: "/tmp", CreatedAt: 1,
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := db.InsertResults(ctx, "t_sev", []ResultRow{
		{Seq: 1, Target: "a", State: "vulnerable", Extra: `{"severity":"critical"}`},
		{Seq: 2, Target: "b", State: "vulnerable", Extra: `{"severity":"HIGH"}`},
		{Seq: 3, Target: "c", State: "vulnerable", Extra: `{"severity":"Moderate"}`},
		{Seq: 4, Target: "d", State: "vulnerable", Extra: `{"cvss_severity":"low"}`},
		{Seq: 5, Target: "e", State: "unknown", Extra: `{"cvss_severity":"unknown"}`},
		{Seq: 6, Target: "f", State: "vulnerable", Extra: `{"severity":""}`},
		{Seq: 7, Target: "g", State: "vulnerable", Extra: `{"severity":"high"}`},
		{Seq: 8, Target: "h", State: "ok", Extra: `not json at all`},
		{Seq: 9, Target: "i", State: "ok"},
	}); err != nil {
		t.Fatalf("InsertResults: %v", err)
	}

	got, err := db.ResultSeverityCounts(ctx, "t_sev")
	if err != nil {
		t.Fatalf("ResultSeverityCounts: %v", err)
	}
	want := map[string]int{"critical": 1, "high": 2, "medium": 1, "low": 1}
	if len(got) != len(want) {
		t.Fatalf("got %v, ingin %v", got, want)
	}
	for level, n := range want {
		if got[level] != n {
			t.Errorf("Severity[%s] = %d, ingin %d (semua: %v)", level, got[level], n, got)
		}
	}
}

// TestResultSeverityCountsEmptyTask: task tanpa baris hasil mengembalikan
// map kosong, bukan error — laporan harus tetap bisa diekspor.
func TestResultSeverityCountsEmptyTask(t *testing.T) {
	db, ctx := openEngagementDB(t)
	got, err := db.ResultSeverityCounts(ctx, "tidak-ada")
	if err != nil {
		t.Fatalf("ResultSeverityCounts: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("ingin map kosong, dapat %v", got)
	}
}
