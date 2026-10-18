package store

import (
	"context"
	"strings"
	"testing"
)

func TestReportInsertGetRoundTrip(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	rec, err := db.InsertReport(ctx, ReportRecord{
		ProjectID:    "ws_1",
		Path:         "/tmp/proj/Reports/a.html",
		TaskCount:    3,
		CoverageJSON: `{"tasks":[]}`,
	})
	if err != nil {
		t.Fatalf("InsertReport: %v", err)
	}
	if rec.ID == "" || !strings.HasPrefix(rec.ID, "r_") {
		t.Fatalf("ID = %q, ingin prefix r_", rec.ID)
	}
	if rec.Kind != "project" {
		t.Errorf("Kind = %q, ingin default project", rec.Kind)
	}
	if rec.CreatedAt == 0 {
		t.Error("CreatedAt tidak diisi")
	}

	got, err := db.GetReport(ctx, rec.ID)
	if err != nil {
		t.Fatalf("GetReport: %v", err)
	}
	if got.ProjectID != "ws_1" || got.Path != rec.Path || got.TaskCount != 3 ||
		got.CoverageJSON != `{"tasks":[]}` || got.CreatedAt != rec.CreatedAt {
		t.Fatalf("round-trip = %+v, ingin %+v", got, rec)
	}

	if _, err := db.GetReport(ctx, "r_tidak_ada"); err == nil {
		t.Error("GetReport untuk ID fiktif harus error")
	}
}

func TestListReportsByProjectOrderAndScope(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	// created_at eksplisit supaya urutan deterministik; ID ULID memberi
	// tie-break untuk timestamp yang sama.
	base := int64(1_700_000_000)
	for i, r := range []ReportRecord{
		{ID: "r_a", ProjectID: "ws_1", Path: "/a.html", CreatedAt: base},
		{ID: "r_b", ProjectID: "ws_1", Path: "/b.html", CreatedAt: base + 10},
		{ID: "r_c", ProjectID: "ws_1", Path: "/c.html", CreatedAt: base + 20},
		{ID: "r_x", ProjectID: "ws_2", Path: "/x.html", CreatedAt: base + 30},
	} {
		if _, err := db.InsertReport(ctx, r); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}

	list, err := db.ListReportsByProject(ctx, "ws_1", 10)
	if err != nil {
		t.Fatalf("ListReportsByProject: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("len = %d, ingin 3 (proyek lain tidak boleh ikut)", len(list))
	}
	want := []string{"r_c", "r_b", "r_a"}
	for i, id := range want {
		if list[i].ID != id {
			t.Errorf("list[%d] = %s, ingin %s (terbaru dulu)", i, list[i].ID, id)
		}
	}

	limited, err := db.ListReportsByProject(ctx, "ws_1", 2)
	if err != nil {
		t.Fatalf("limit: %v", err)
	}
	if len(limited) != 2 || limited[0].ID != "r_c" || limited[1].ID != "r_b" {
		t.Fatalf("limit = %+v, ingin 2 terbaru", limited)
	}

	empty, err := db.ListReportsByProject(ctx, "ws_kosong", 10)
	if err != nil || len(empty) != 0 {
		t.Fatalf("proyek tanpa report = %+v/%v, ingin kosong", empty, err)
	}
}
