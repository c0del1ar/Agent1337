package store

// Round-trip DAO findings: insert (id+times), update terikat proyek,
// get/list/delete, agregat severity.

import (
	"context"
	"path/filepath"
	"testing"
)

func newFindingsDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestFindingRoundTrip(t *testing.T) {
	db := newFindingsDB(t)
	ctx := context.Background()

	f, err := db.InsertFinding(ctx, Finding{
		ProjectID: "ws_1", Title: "SQLi di /login", Severity: "critical",
		CVSSVector: "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H",
		VRTID:      "server_side_injection.sql_injection",
		Asset:      "https://example.com/login?user=", Platform: "hackerone",
		BodyMD: "steps...", Evidence: `["task:t_1"]`, SourceTool: "sql_inject",
	})
	if err != nil {
		t.Fatalf("InsertFinding: %v", err)
	}
	if f.ID == "" || f.CreatedAt == 0 || f.UpdatedAt == 0 {
		t.Fatalf("id/times harus terisi: %+v", f)
	}

	got, err := db.GetFinding(ctx, "ws_1", f.ID)
	if err != nil {
		t.Fatalf("GetFinding: %v", err)
	}
	if got.Title != f.Title || got.CVSSVector != f.CVSSVector || got.VRTID != f.VRTID ||
		got.SourceTool != f.SourceTool || got.Evidence != `["task:t_1"]` {
		t.Errorf("round-trip berubah: %+v vs %+v", got, f)
	}

	// Update terikat proyek: proyek lain tidak bisa menyentuh.
	got.Severity = "high"
	got.RemediationMD = "parameterize"
	if err := db.UpdateFinding(ctx, got); err != nil {
		t.Fatalf("UpdateFinding: %v", err)
	}
	if err := db.UpdateFinding(ctx, Finding{ID: f.ID, ProjectID: "ws_lain", Title: "x", Severity: "low", Asset: "a", BodyMD: "b"}); err == nil {
		t.Error("update lintas proyek harus gagal")
	}
	again, _ := db.GetFinding(ctx, "ws_1", f.ID)
	if again.Severity != "high" || again.RemediationMD != "parameterize" || again.CreatedAt != got.CreatedAt {
		t.Errorf("update salah: %+v", again)
	}

	list, err := db.ListFindingsByProject(ctx, "ws_1", 0)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %v err=%v, ingin 1", list, err)
	}
	counts, err := db.SeverityCounts(ctx, "ws_1")
	if err != nil || counts["high"] != 1 {
		t.Fatalf("counts = %v err=%v", counts, err)
	}

	if err := db.DeleteFinding(ctx, "ws_lain", f.ID); err == nil {
		t.Error("delete lintas proyek harus gagal")
	}
	if err := db.DeleteFinding(ctx, "ws_1", f.ID); err != nil {
		t.Fatalf("DeleteFinding: %v", err)
	}
	if _, err := db.GetFinding(ctx, "ws_1", f.ID); err == nil {
		t.Error("finding terhapus harus tidak ditemukan")
	}
}

func TestValidFindingSeverity(t *testing.T) {
	for _, s := range []string{"critical", "high", "medium", "low", "info"} {
		if !ValidFindingSeverity(s) {
			t.Errorf("%s harus sah", s)
		}
	}
	for _, s := range []string{"", "Critical", "severe", "p1"} {
		if ValidFindingSeverity(s) {
			t.Errorf("%s tidak boleh sah", s)
		}
	}
}

func TestFindingLifecycleTransitions(t *testing.T) {
	db := newFindingsDB(t)
	ctx := context.Background()
	f, err := db.InsertFinding(ctx, Finding{ProjectID: "ws_1", Title: "t", Severity: "high", Asset: "a", BodyMD: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if f.State != FindingDraft {
		t.Fatalf("state awal = %q, ingin draft", f.State)
	}
	// draft → resolved TIDAK sah (harus lewat submitted).
	if _, err := db.UpdateFindingState(ctx, "ws_1", f.ID, FindingResolved, "", "", 0, ""); err == nil {
		t.Fatal("draft → resolved harus ditolak")
	}
	// draft → submitted dengan URL.
	f, err = db.UpdateFindingState(ctx, "ws_1", f.ID, FindingSubmitted, "https://hackerone.com/reports/1", "1", 0, "")
	if err != nil {
		t.Fatalf("draft → submitted: %v", err)
	}
	if f.SubmittedAt == 0 || f.PlatformReportURL == "" {
		t.Errorf("submitted_at/url harus terisi: %+v", f)
	}
	// submitted → triaged → resolved + bounty.
	if _, err := db.UpdateFindingState(ctx, "ws_1", f.ID, FindingTriaged, "", "", 0, ""); err != nil {
		t.Fatal(err)
	}
	f, err = db.UpdateFindingState(ctx, "ws_1", f.ID, FindingResolved, "", "", 1500, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if f.BountyAmount != 1500 || f.Currency != "USD" || f.ResolvedAt == 0 {
		t.Errorf("meta resolved salah: %+v", f)
	}
	// Terminal: tidak ada transisi keluar.
	if ValidFindingTransition(FindingResolved, FindingDraft) {
		t.Error("resolved tidak boleh bisa kembali")
	}
	// Riwayat event urut.
	events, err := db.FindingEvents(ctx, "ws_1", f.ID)
	if err != nil || len(events) != 3 {
		t.Fatalf("events = %v err=%v, ingin 3", events, err)
	}
	want := [][2]string{{FindingDraft, FindingSubmitted}, {FindingSubmitted, FindingTriaged}, {FindingTriaged, FindingResolved}}
	for i, e := range events {
		if e.FromState != want[i][0] || e.ToState != want[i][1] {
			t.Errorf("event[%d] = %s→%s, ingin %s→%s", i, e.FromState, e.ToState, want[i][0], want[i][1])
		}
	}
	// Rollup bounty.
	total, err := db.FindingsBountyTotal(ctx, "ws_1")
	if err != nil || total != 1500 {
		t.Fatalf("bounty total = %d err=%v, ingin 1500", total, err)
	}
	// Lintas proyek tetap terikat.
	if _, err := db.UpdateFindingState(ctx, "ws_lain", f.ID, FindingSubmitted, "", "", 0, ""); err == nil {
		t.Error("transisi lintas proyek harus gagal")
	}
}
