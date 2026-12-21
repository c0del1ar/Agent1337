package main

// Round-trip binding graf aset + coverage: daftar aset per proyek,
// rollup per kind, ledger coverage per status, dan penolakan proyek asing.

import (
	"context"
	"testing"

	"agent1337/internal/store"
)

func TestGraphBindingsRoundTrip(t *testing.T) {
	app, ws := newFindingsApp(t)
	ctx := context.Background()

	if _, err := app.db.UpsertAsset(ctx, store.Asset{ProjectID: ws, Kind: store.AssetHost, Value: "api.example.com"}); err != nil {
		t.Fatalf("UpsertAsset: %v", err)
	}
	if _, err := app.db.UpsertAsset(ctx, store.Asset{ProjectID: ws, Kind: store.AssetIP, Value: "192.0.2.10", IP: "192.0.2.10"}); err != nil {
		t.Fatalf("UpsertAsset ip: %v", err)
	}
	if _, err := app.db.UpsertCoverage(ctx, store.CoverageEntry{ProjectID: ws, Asset: "api.example.com", Technique: "sqli", Status: "tested"}); err != nil {
		t.Fatalf("UpsertCoverage: %v", err)
	}

	assets, err := app.AssetsList(ws)
	if err != nil || len(assets) != 2 {
		t.Fatalf("AssetsList = %v err=%v", assets, err)
	}
	counts, err := app.AssetCounts(ws)
	if err != nil || counts[store.AssetHost] != 1 || counts[store.AssetIP] != 1 {
		t.Fatalf("AssetCounts = %v err=%v", counts, err)
	}
	ledger, err := app.CoverageList(ws)
	if err != nil || len(ledger) != 1 || ledger[0].Technique != "sqli" {
		t.Fatalf("CoverageList = %v err=%v", ledger, err)
	}
	cov, err := app.CoverageCounts(ws)
	if err != nil || cov["tested"] != 1 {
		t.Fatalf("CoverageCounts = %v err=%v", cov, err)
	}

	if _, err := app.AssetsList("ws_lain"); err == nil {
		t.Fatal("AssetsList proyek asing harus ditolak")
	}
	if _, err := app.AssetCounts("ws_lain"); err == nil {
		t.Fatal("AssetCounts proyek asing harus ditolak")
	}
	if _, err := app.CoverageList("ws_lain"); err == nil {
		t.Fatal("CoverageList proyek asing harus ditolak")
	}
	if _, err := app.CoverageCounts("ws_lain"); err == nil {
		t.Fatal("CoverageCounts proyek asing harus ditolak")
	}
}

func TestAssetDetailCrossReferencesAndIsolation(t *testing.T) {
	app, ws := newFindingsApp(t)
	ctx := context.Background()

	asset, err := app.db.UpsertAsset(ctx, store.Asset{ProjectID: ws, Kind: store.AssetHost, Value: "api.example.com", Host: "api.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	ipAsset, err := app.db.UpsertAsset(ctx, store.Asset{ProjectID: ws, Kind: store.AssetIP, Value: "192.0.2.10", IP: "192.0.2.10"})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.db.UpsertAssetEdge(ctx, store.AssetEdge{ProjectID: ws, FromAsset: asset.ID, ToAsset: ipAsset.ID, Relation: "resolves_to"}); err != nil {
		t.Fatal(err)
	}
	obs, err := app.db.RecordAssetObservation(ctx, store.AssetObservation{
		ProjectID: ws, AssetID: asset.ID, TaskID: "t_asset", SourceTool: "port_scan",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.db.UpsertCoverage(ctx, store.CoverageEntry{
		ProjectID: ws, Asset: "api.example.com", Technique: "tls", Status: "tested",
		TaskID: "t_asset", SourceTool: "tls_audit",
	}); err != nil {
		t.Fatal(err)
	}
	finding, err := app.FindingsSave(ws, store.Finding{
		Title: "Finding on asset", Severity: "high", Asset: "api.example.com",
		BodyMD: "body", Evidence: `["task:t_asset"]`,
	})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := app.db.CreateConversation(ctx, "asset chat", ws)
	if err != nil {
		t.Fatal(err)
	}
	convID := conv.ID
	if err := app.db.CreateTask(ctx, store.Task{
		ID: "t_asset", ConversationID: &convID, Tool: "port_scan", ToolVersion: "1.0.0",
		Status: "completed", CreatedAt: 1, Workdir: "/tmp/t_asset",
	}); err != nil {
		t.Fatal(err)
	}

	detail, err := app.AssetDetail(ws, asset.ID)
	if err != nil {
		t.Fatalf("AssetDetail: %v", err)
	}
	if detail.Asset.ID != asset.ID {
		t.Fatalf("detail asset = %+v", detail.Asset)
	}
	foundObs := false
	for _, o := range detail.Observations {
		if o.ID == obs.ID {
			foundObs = true
		}
	}
	if !foundObs || len(detail.Observations) < 1 {
		t.Fatalf("detail provenance missing observation %s: %+v", obs.ID, detail.Observations)
	}
	if len(detail.Coverage) != 1 || len(detail.Edges) != 1 || detail.Edges[0].Asset.ID != ipAsset.ID {
		t.Fatalf("detail relations = %+v edges=%+v", detail.Coverage, detail.Edges)
	}
	if len(detail.RelatedFindings) != 1 || detail.RelatedFindings[0].Finding.ID != finding.ID ||
		len(detail.RelatedFindings[0].Evidence) != 1 || !detail.RelatedFindings[0].Evidence[0].Found {
		t.Fatalf("detail findings/evidence = %+v", detail.RelatedFindings)
	}

	if _, err := app.AssetDetail(ws, "as_missing"); err == nil {
		t.Fatal("AssetDetail accepted missing asset")
	}
	if _, err := app.AssetDetail("ws_missing", asset.ID); err == nil {
		t.Fatal("AssetDetail accepted unregistered project")
	}
	other, err := app.WorkspaceCreate("Other Asset Project")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.AssetDetail(other.ID, asset.ID); err == nil {
		t.Fatal("AssetDetail leaked asset across projects in the same database")
	}
}
