package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestAssetObservationAndInvestigationLinks(t *testing.T) {
	db := newFindingsDB(t)
	ctx := context.Background()

	asset, err := db.UpsertAsset(ctx, Asset{ProjectID: "ws_1", Kind: AssetHost, Value: "api.example.com", Host: "api.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	obs, err := db.RecordAssetObservation(ctx, AssetObservation{
		ProjectID: "ws_1", AssetID: asset.ID, TaskID: "t_1", ConversationID: "c_1",
		SourceTool: "port_scan", Detail: "observed during scan",
	})
	if err != nil || obs.ID == "" || obs.ObservedAt == 0 {
		t.Fatalf("RecordAssetObservation = %+v/%v", obs, err)
	}
	// Repeated summary reads for the same task are deduplicated.
	dup, err := db.RecordAssetObservation(ctx, AssetObservation{
		ProjectID: "ws_1", AssetID: asset.ID, TaskID: "t_1", ConversationID: "c_1",
		SourceTool: "port_scan",
	})
	if err != nil || dup.ID != obs.ID {
		t.Fatalf("dedupe observation = %+v/%v, want %s", dup, err, obs.ID)
	}
	if _, err := db.RecordAssetObservation(ctx, AssetObservation{ProjectID: "ws_other", AssetID: asset.ID}); err == nil {
		t.Fatal("cross-project observation accepted")
	}
	list, err := db.ListAssetObservations(ctx, "ws_1", asset.ID, 10)
	if err != nil || len(list) != 1 || list[0].TaskID != "t_1" {
		t.Fatalf("ListAssetObservations = %+v/%v", list, err)
	}

	f, err := db.InsertFinding(ctx, Finding{
		ProjectID: "ws_1", Title: "Exposed service", Severity: "high", Confidence: "low",
		Asset: "api.example.com", AssetID: asset.ID, BodyMD: "body",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetFinding(ctx, "ws_1", f.ID); got.Confidence != "low" {
		t.Fatalf("confidence round trip = %q", got.Confidence)
	}
	if !ValidFindingConfidence("") || !ValidFindingConfidence("medium") || ValidFindingConfidence("certain") {
		t.Error("ValidFindingConfidence classification wrong")
	}
	related, err := db.ListFindingsByAsset(ctx, "ws_1", asset, 10)
	if err != nil || len(related) != 1 || related[0].ID != f.ID {
		t.Fatalf("ListFindingsByAsset = %+v/%v", related, err)
	}
	// Another project with the same value must not see the finding/asset links.
	if list, _ := db.ListFindingsByAsset(ctx, "ws_other", Asset{ID: asset.ID, ProjectID: "ws_other", Value: "api.example.com"}, 10); len(list) != 0 {
		t.Fatalf("cross-project findings leaked: %+v", list)
	}
	if _, err := db.GetAsset(ctx, "ws_other", asset.ID); err == nil {
		t.Fatal("cross-project GetAsset succeeded")
	}

	if _, err := db.UpsertCoverage(ctx, CoverageEntry{ProjectID: "ws_1", Asset: "api.example.com", Technique: "tls", Status: "tested", TaskID: "t_1", SourceTool: "tls_audit"}); err != nil {
		t.Fatal(err)
	}
	cov, err := db.ListCoverageForAsset(ctx, "ws_1", asset, 10)
	if err != nil || len(cov) != 1 || cov[0].TaskID != "t_1" {
		t.Fatalf("ListCoverageForAsset = %+v/%v", cov, err)
	}
	if covOther, _ := db.ListCoverageForAsset(ctx, "ws_other", asset, 10); len(covOther) != 0 {
		t.Fatalf("cross-project coverage leaked: %+v", covOther)
	}
}

func TestFindingAssetsJunctionExplicitLinksOnly(t *testing.T) {
	db := newFindingsDB(t)
	ctx := context.Background()
	host, err := db.UpsertAsset(ctx, Asset{ProjectID: "ws_1", Kind: AssetHost, Value: "api.example.com", Host: "api.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	urlAsset, err := db.UpsertAsset(ctx, Asset{ProjectID: "ws_1", Kind: AssetURL, Value: "https://api.example.com/login", Host: "api.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	ipAsset, err := db.UpsertAsset(ctx, Asset{ProjectID: "ws_1", Kind: AssetIP, Value: "192.0.2.10", IP: "192.0.2.10"})
	if err != nil {
		t.Fatal(err)
	}
	otherAsset, err := db.UpsertAsset(ctx, Asset{ProjectID: "ws_other", Kind: AssetHost, Value: "elsewhere.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := db.InsertFinding(ctx, Finding{
		ProjectID: "ws_1", Title: "Multi asset", Severity: "high",
		Asset: urlAsset.Value, AssetID: urlAsset.ID, BodyMD: "body",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Primary link created by InsertFinding.
	links, err := db.ListFindingAssets(ctx, "ws_1", f.ID)
	if err != nil || len(links) != 1 || links[0].AssetID != urlAsset.ID || links[0].Role != FindingAssetRolePrimary {
		t.Fatalf("primary links = %+v/%v", links, err)
	}
	// Explicit additional link persists and produces reverse lookup.
	if err := db.SetFindingAssets(ctx, "ws_1", f.ID, []string{ipAsset.ID}); err != nil {
		t.Fatalf("SetFindingAssets: %v", err)
	}
	links, _ = db.ListFindingAssets(ctx, "ws_1", f.ID)
	if len(links) != 2 || links[0].AssetID != urlAsset.ID || links[1].AssetID != ipAsset.ID {
		t.Fatalf("links = %+v", links)
	}
	byURL, _ := db.ListFindingsByAsset(ctx, "ws_1", urlAsset, 10)
	byIP, _ := db.ListFindingsByAsset(ctx, "ws_1", ipAsset, 10)
	if len(byURL) != 1 || len(byIP) != 1 || byIP[0].ID != f.ID {
		t.Fatalf("reverse links url=%d ip=%d", len(byURL), len(byIP))
	}
	// Shared hostname must NOT create an implicit host association.
	if byHost, _ := db.ListFindingsByAsset(ctx, "ws_1", host, 10); len(byHost) != 0 {
		t.Fatalf("exact host asset falsely associated: %+v", byHost)
	}
	// Cross-project asset links are rejected without changing existing links.
	if err := db.SetFindingAssets(ctx, "ws_1", f.ID, []string{otherAsset.ID}); err == nil {
		t.Fatal("cross-project asset link accepted")
	}
	links, _ = db.ListFindingAssets(ctx, "ws_1", f.ID)
	if len(links) != 2 {
		t.Fatalf("links changed after rejected update: %+v", links)
	}
	// Removing additional link keeps primary; deleting finding removes all links.
	if err := db.SetFindingAssets(ctx, "ws_1", f.ID, nil); err != nil {
		t.Fatal(err)
	}
	links, _ = db.ListFindingAssets(ctx, "ws_1", f.ID)
	if len(links) != 1 || links[0].AssetID != urlAsset.ID {
		t.Fatalf("links after clear = %+v", links)
	}
	if err := db.DeleteFinding(ctx, "ws_1", f.ID); err != nil {
		t.Fatal(err)
	}
	if links, _ := db.ListFindingAssets(ctx, "ws_1", f.ID); len(links) != 0 {
		t.Fatalf("links remain after finding delete: %+v", links)
	}
}

func TestMigration0019BackfillsLegacyFindingAssets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	all, err := pendingMigrations(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range all {
		if m.version >= 19 {
			break
		}
		if _, err := raw.Exec(m.script); err != nil {
			t.Fatalf("legacy migration %d: %v", m.version, err)
		}
		if _, err := raw.Exec(fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
			t.Fatal(err)
		}
	}
	// Seed legacy asset + finding before 0019 (asset_id/confidence column absent).
	if _, err := raw.Exec(`INSERT INTO assets (id, project_id, kind, value, host, first_seen, last_seen)
		VALUES ('as_legacy','ws_legacy','host','api.example.com','api.example.com',1,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO findings (id, project_id, title, severity, asset, body_md, evidence, created_at, updated_at)
		VALUES ('f_legacy','ws_legacy','Legacy', 'high', 'api.example.com', 'body', '[]', 5, 6)`); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(path, nil)
	if err != nil {
		t.Fatalf("upgrade to 0019: %v", err)
	}
	defer db.Close()
	got, err := db.GetFinding(context.Background(), "ws_legacy", "f_legacy")
	if err != nil || got.Confidence != "" {
		t.Fatalf("legacy finding after upgrade = %+v/%v", got, err)
	}
	links, err := db.ListFindingAssets(context.Background(), "ws_legacy", "f_legacy")
	if err != nil || len(links) != 1 || links[0].AssetID != "as_legacy" || links[0].Role != "primary" {
		t.Fatalf("backfilled links = %+v/%v", links, err)
	}
}
