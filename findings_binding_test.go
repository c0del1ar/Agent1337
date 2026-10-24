package main

// Round-trip binding findings: validasi menolak severity/cvss/vrt asing,
// save-GET-update-delete bekerja terikat proyek, export menghasilkan
// file markdown HackerOne/Bugcrowd di Reports/findings/.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/store"
)

func newFindingsApp(t *testing.T) (*App, string) {
	t.Helper()
	app := newWorkspaceTestApp(t)
	entry, err := app.workspaceAddPath(filepath.Join(t.TempDir(), "clientA"))
	if err != nil {
		t.Fatalf("workspaceAddPath: %v", err)
	}
	return app, entry.ID
}

func TestFindingsSaveValidateAndRoundTrip(t *testing.T) {
	app, ws := newFindingsApp(t)
	ctx := context.Background()

	bad := store.Finding{Title: "x", Severity: "severe", Asset: "a", BodyMD: "b"}
	if _, err := app.FindingsSave(ws, bad); err == nil {
		t.Fatal("severity asing harus ditolak")
	}
	bad.Severity = "high"
	bad.CVSSVector = "AV:??"
	if _, err := app.FindingsSave(ws, bad); err == nil {
		t.Fatal("cvss rusak harus ditolak")
	}
	bad.CVSSVector = ""
	bad.VRTID = "made.up"
	if _, err := app.FindingsSave(ws, bad); err == nil {
		t.Fatal("vrt asing harus ditolak")
	}

	good := store.Finding{Title: "SQLi /login", Severity: "critical", Asset: "https://x/login",
		BodyMD: "steps", VRTID: "server_side_injection.sql_injection", Platform: "hackerone"}
	saved, err := app.FindingsSave(ws, good)
	if err != nil {
		t.Fatalf("FindingsSave: %v", err)
	}
	if saved.ID == "" || saved.ProjectID != ws {
		t.Fatalf("save mengisi id+proyek: %+v", saved)
	}
	list, err := app.FindingsList(ws)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %v err=%v", list, err)
	}

	// Project binding: proyek lain tak bisa update/hapus.
	other := store.Finding{ID: saved.ID, ProjectID: "ws_lain", Title: "t", Severity: "low", Asset: "a", BodyMD: "b"}
	if _, err := app.FindingsSave("ws_lain", other); err == nil {
		t.Fatal("save lintas proyek harus ditolak (proyek tak terdaftar)")
	}

	saved.Severity = "high"
	if _, err := app.FindingsSave(ws, saved); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, _ := app.db.GetFinding(ctx, ws, saved.ID)
	if got.Severity != "high" {
		t.Fatalf("update tidak nyata: %+v", got)
	}
	if err := app.FindingsDelete(ws, saved.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
}

func TestFindingsExportMarkdown(t *testing.T) {
	app, ws := newFindingsApp(t)
	saved, err := app.FindingsSave(ws, store.Finding{
		Title: "SQLi /login", Severity: "critical", Asset: "https://x/login",
		BodyMD: "1. kirim ' OR 1=1--", RemediationMD: "parameterize",
		CVSSVector: "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H",
		VRTID:      "server_side_injection.sql_injection",
		Evidence:   `["task:t_1"]`,
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	for _, tmpl := range []string{"hackerone", "bugcrowd"} {
		path, err := app.FindingsExport(ws, saved.ID, tmpl)
		if err != nil {
			t.Fatalf("export %s: %v", tmpl, err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("baca %s: %v", path, err)
		}
		md := string(raw)
		if !strings.Contains(md, "SQLi /login") || !strings.Contains(md, "9.8") {
			t.Errorf("%s: judul/skor hilang:\n%s", tmpl, md)
		}
		if tmpl == "bugcrowd" && !strings.Contains(md, "VRT category") {
			t.Errorf("bugcrowd: severity justification VRT hilang:\n%s", md)
		}
		if tmpl == "hackerone" && !strings.Contains(md, "Impact") {
			t.Errorf("hackerone: section Impact hilang:\n%s", md)
		}
	}
	if _, err := app.FindingsExport(ws, saved.ID, "nope"); err == nil {
		t.Fatal("template asing harus ditolak")
	}
}

func TestFindingsRenderWithoutFile(t *testing.T) {
	app, ws := newFindingsApp(t)
	saved, err := app.FindingsSave(ws, store.Finding{
		Title: "SQLi", Severity: "critical", Asset: "https://x/login",
		BodyMD: "steps", VRTID: "server_side_injection.sql_injection",
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	md, err := app.FindingsRender(ws, saved.ID, "hackerone")
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(md, "SQLi") || strings.Contains(md, "file:") {
		t.Errorf("render salah: %q", md[:min(80, len(md))])
	}
	if _, err := app.FindingsRender(ws, saved.ID, "nope"); err == nil {
		t.Error("template asing harus ditolak")
	}
}
