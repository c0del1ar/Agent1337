package gateway

import (
	"context"
	"path/filepath"
	"testing"

	"agent1337/internal/store"
)

func TestIngestReconAssetsRecordsObservationProvenance(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	gw := New(db, nil, nil, nil)

	gw.ingestReconAssets(ctx, "ws_1", "t_scan", "c_1", "discover_hosts", []string{"192.0.2.55"})
	// Repeated summary read for the same task must not duplicate provenance.
	gw.ingestReconAssets(ctx, "ws_1", "t_scan", "c_1", "discover_hosts", []string{"192.0.2.55"})

	assets, err := db.ListAssets(ctx, "ws_1", 10)
	if err != nil || len(assets) != 1 || assets[0].Value != "192.0.2.55" {
		t.Fatalf("assets = %+v/%v", assets, err)
	}
	obs, err := db.ListAssetObservations(ctx, "ws_1", assets[0].ID, 10)
	if err != nil || len(obs) != 1 {
		t.Fatalf("observations = %+v/%v", obs, err)
	}
	if obs[0].TaskID != "t_scan" || obs[0].ConversationID != "c_1" || obs[0].SourceTool != "discover_hosts" {
		t.Fatalf("observation provenance = %+v", obs[0])
	}
	if other, _ := db.ListAssetObservations(ctx, "ws_other", assets[0].ID, 10); len(other) != 0 {
		t.Fatalf("observation leaked across projects: %+v", other)
	}
}
