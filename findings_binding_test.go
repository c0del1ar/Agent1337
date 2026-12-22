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

func TestFindingDetailConfidenceAndAssetLink(t *testing.T) {
	app, ws := newFindingsApp(t)
	ctx := context.Background()

	bad := store.Finding{Title: "x", Severity: "high", Confidence: "certain", Asset: "api.example.com", BodyMD: "b"}
	if _, err := app.FindingsSave(ws, bad); err == nil {
		t.Fatal("invalid confidence accepted")
	}
	saved, err := app.FindingsSave(ws, store.Finding{
		Title: "TLS issue", Severity: "medium", Confidence: "low",
		Asset: "https://api.example.com/login", BodyMD: "body", Evidence: `["task:missing"]`,
	})
	if err != nil {
		t.Fatalf("FindingsSave: %v", err)
	}
	if saved.Confidence != "low" || saved.AssetID == "" {
		t.Fatalf("saved finding missing confidence/asset link: %+v", saved)
	}
	asset, err := app.db.GetAsset(ctx, ws, saved.AssetID)
	if err != nil || asset.ProjectID != ws {
		t.Fatalf("linked asset = %+v/%v", asset, err)
	}

	// Add a real task evidence ref in the project.
	conv, err := app.db.CreateConversation(ctx, "finding chat", ws)
	if err != nil {
		t.Fatal(err)
	}
	convID := conv.ID
	if err := app.db.CreateTask(ctx, store.Task{
		ID: "t_finding", ConversationID: &convID, Tool: "http_probe",
		ToolVersion: "1.0.0", Status: "completed", CreatedAt: 10, Workdir: "/tmp/t_finding",
	}); err != nil {
		t.Fatal(err)
	}
	saved.Evidence = `["task:t_finding","traffic:tf_missing"]`
	if _, err := app.FindingsSave(ws, saved); err != nil {
		t.Fatal(err)
	}
	if _, err := app.db.UpdateFindingState(ctx, ws, saved.ID, store.FindingSubmitted, "https://example.test/report", "1", 0, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := app.db.InsertFindingRetest(ctx, store.FindingRetest{
		FindingID: saved.ID, ProjectID: ws, TaskID: "t_finding", Tool: "http_probe", Result: store.RetestVerified,
	}); err != nil {
		t.Fatal(err)
	}

	detail, err := app.FindingDetail(ws, saved.ID)
	if err != nil {
		t.Fatalf("FindingDetail: %v", err)
	}
	if detail.Asset == nil || detail.Asset.ID != saved.AssetID {
		t.Fatalf("detail asset = %+v", detail.Asset)
	}
	if len(detail.Evidence) != 2 || !detail.Evidence[0].Found || detail.Evidence[0].TaskID != "t_finding" || detail.Evidence[0].Origin == "" {
		t.Fatalf("detail evidence = %+v", detail.Evidence)
	}
	if detail.Evidence[1].Found {
		t.Fatalf("missing traffic evidence marked found: %+v", detail.Evidence[1])
	}
	if len(detail.Events) != 1 || len(detail.Retests) != 1 {
		t.Fatalf("detail history events=%d retests=%d", len(detail.Events), len(detail.Retests))
	}
	if _, err := app.FindingDetail("ws_missing", saved.ID); err == nil {
		t.Fatal("FindingDetail accepted unregistered project")
	}
	other, err := app.WorkspaceCreate("Other Finding Project")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.FindingDetail(other.ID, saved.ID); err == nil {
		t.Fatal("FindingDetail leaked finding across projects in the same database")
	}
}

func TestFindingsSaveMultiAssetLinksAndCrossProjectRejection(t *testing.T) {
	app, ws := newFindingsApp(t)
	ctx := context.Background()
	second, err := app.db.UpsertAsset(ctx, store.Asset{ProjectID: ws, Kind: store.AssetIP, Value: "192.0.2.77", IP: "192.0.2.77"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := app.WorkspaceCreate("Other Links")
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := app.db.UpsertAsset(ctx, store.Asset{ProjectID: other.ID, Kind: store.AssetHost, Value: "foreign.example.com"})
	if err != nil {
		t.Fatal(err)
	}

	saved, err := app.FindingsSave(ws, store.Finding{
		Title: "Credential reuse", Severity: "high", Asset: "https://api.example.com/login",
		BodyMD: "body", AffectedAssetIDs: []string{second.ID},
	})
	if err != nil {
		t.Fatalf("FindingsSave multi-asset: %v", err)
	}
	detail, err := app.FindingDetail(ws, saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Assets) != 2 {
		t.Fatalf("detail assets = %+v, want 2", detail.Assets)
	}
	if detail.Assets[0].Role != store.FindingAssetRolePrimary || detail.Assets[1].Asset.ID != second.ID {
		t.Fatalf("detail asset roles = %+v", detail.Assets)
	}
	if len(detail.Finding.AffectedAssetIDs) != 2 {
		t.Fatalf("affected asset ids = %+v", detail.Finding.AffectedAssetIDs)
	}

	// A caller cannot attach another project's asset.
	before := saved
	before.AffectedAssetIDs = []string{second.ID, foreign.ID}
	if _, err := app.FindingsSave(ws, before); err == nil {
		t.Fatal("FindingsSave accepted cross-project affected asset")
	}
	after, _ := app.FindingDetail(ws, saved.ID)
	if len(after.Assets) != 2 {
		t.Fatalf("rejected update mutated asset links: %+v", after.Assets)
	}
}

func TestFindingsSaveRejectsCrossProjectConversationOwnership(t *testing.T) {
	app, ws := newFindingsApp(t)
	ctx := context.Background()
	ownConv, err := app.db.CreateConversation(ctx, "own", ws)
	if err != nil {
		t.Fatal(err)
	}
	other, err := app.WorkspaceCreate("Other Conversation Project")
	if err != nil {
		t.Fatal(err)
	}
	foreignConv, err := app.db.CreateConversation(ctx, "foreign", other.ID)
	if err != nil {
		t.Fatal(err)
	}
	base := store.Finding{
		Title: "Conversation ownership", Severity: "medium",
		Asset: "https://api.example.com", BodyMD: "body",
		ConversationID: foreignConv.ID,
	}
	if _, err := app.FindingsSave(ws, base); err == nil {
		t.Fatal("FindingsSave accepted another project's conversation")
	}
	base.ConversationID = "c_missing"
	if _, err := app.FindingsSave(ws, base); err == nil {
		t.Fatal("FindingsSave accepted missing conversation")
	}
	base.ConversationID = ownConv.ID
	saved, err := app.FindingsSave(ws, base)
	if err != nil {
		t.Fatalf("FindingsSave with own conversation: %v", err)
	}
	if saved.ConversationID != ownConv.ID {
		t.Fatalf("saved conversationId = %q, want %q", saved.ConversationID, ownConv.ID)
	}
	// Update path must enforce the same ownership check.
	saved.ConversationID = foreignConv.ID
	if _, err := app.FindingsSave(ws, saved); err == nil {
		t.Fatal("FindingsSave update accepted another project's conversation")
	}
	got, err := app.db.GetFinding(ctx, ws, saved.ID)
	if err != nil || got.ConversationID != ownConv.ID {
		t.Fatalf("rejected update mutated stored conversation: %+v/%v", got, err)
	}
}
