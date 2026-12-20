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
