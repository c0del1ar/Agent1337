package store

import (
	"context"
	"testing"
)

func TestTrafficFlowRoundTripAndLink(t *testing.T) {
	db := newFindingsDB(t)
	ctx := context.Background()

	f, err := db.InsertTrafficFlow(ctx, TrafficFlow{
		ProjectID: "ws_1", ConversationID: "c_1", Method: "POST",
		URL: "https://example.com/login", Host: "example.com", Scheme: "https",
		ReqHeaders: `{"Content-Type":"application/json"}`, ReqBody: `{"u":"admin"}`,
		ReqBodySHA256: "abc", RespStatus: 200, RespHeaders: `{"Server":"nginx"}`,
		RespBody: "ok", RespBodySHA256: "def", DurationMS: 42,
	})
	if err != nil {
		t.Fatalf("InsertTrafficFlow: %v", err)
	}
	if f.ID == "" || f.StartedAt == 0 || f.Source != "proxy" {
		t.Fatalf("field turunan salah: %+v", f)
	}
	got, err := db.GetTrafficFlow(ctx, "ws_1", f.ID)
	if err != nil {
		t.Fatalf("GetTrafficFlow: %v", err)
	}
	if got.URL != f.URL || got.RespStatus != 200 || got.ReqBody != f.ReqBody {
		t.Errorf("round-trip berubah: %+v", got)
	}
	if _, err := db.GetTrafficFlow(ctx, "ws_lain", f.ID); err == nil {
		t.Error("flow lintas proyek harus tidak ditemukan")
	}

	list, err := db.ListTrafficFlows(ctx, "ws_1", TrafficFilter{Host: "example.com", Method: "post"})
	if err != nil || len(list) != 1 {
		t.Fatalf("filter list = %v err=%v", list, err)
	}
	if list, _ := db.ListTrafficFlows(ctx, "ws_1", TrafficFilter{Search: "nope"}); len(list) != 0 {
		t.Errorf("search tidak cocok harus kosong: %+v", list)
	}

	if err := db.LinkFindingTraffic(ctx, "ws_1", "f_1", f.ID); err != nil {
		t.Fatalf("LinkFindingTraffic: %v", err)
	}
	// idempoten
	if err := db.LinkFindingTraffic(ctx, "ws_1", "f_1", f.ID); err != nil {
		t.Fatalf("LinkFindingTraffic kedua: %v", err)
	}
	linked, err := db.FindingTrafficFlows(ctx, "ws_1", "f_1")
	if err != nil || len(linked) != 1 || linked[0].ID != f.ID {
		t.Fatalf("linked = %+v err=%v", linked, err)
	}
	byID, _ := db.TrafficFlowsByID(ctx, "ws_1", []string{f.ID, "tf_missing"})
	if len(byID) != 1 {
		t.Errorf("TrafficFlowsByID = %+v, ingin 1", byID)
	}
}

func TestAssetUpsertAndCoverage(t *testing.T) {
	db := newFindingsDB(t)
	ctx := context.Background()

	a, err := db.UpsertAsset(ctx, Asset{ProjectID: "ws_1", Kind: AssetHost, Value: " Example.COM ", Host: "example.com"})
	if err != nil {
		t.Fatalf("UpsertAsset: %v", err)
	}
	if a.Value != "example.com" || a.FirstSeen == 0 {
		t.Fatalf("normalisasi/seen salah: %+v", a)
	}
	// Kunci sama (case-insensitive) → baris yang sama, first_seen tetap.
	b, err := db.UpsertAsset(ctx, Asset{ProjectID: "ws_1", Kind: AssetHost, Value: "example.com", IP: "1.2.3.4"})
	if err != nil {
		t.Fatalf("UpsertAsset kedua: %v", err)
	}
	if b.ID != a.ID || b.FirstSeen != a.FirstSeen || b.IP != "1.2.3.4" || b.Host != "example.com" {
		t.Errorf("upsert harus merge: %+v vs %+v", a, b)
	}
	// Proyek lain = baris terpisah.
	other, err := db.UpsertAsset(ctx, Asset{ProjectID: "ws_2", Kind: AssetHost, Value: "example.com"})
	if err != nil || other.ID == a.ID {
		t.Errorf("aset proyek lain harus terpisah: %v %+v", err, other)
	}
	_ = db.UpsertAssetEdge(ctx, AssetEdge{ProjectID: "ws_1", FromAsset: a.ID, ToAsset: other.ID, Relation: "resolves_to"})
	_ = db.UpsertAssetEdge(ctx, AssetEdge{ProjectID: "ws_1", FromAsset: a.ID, ToAsset: other.ID, Relation: "resolves_to"})
	edges, err := db.ListAssetEdges(ctx, "ws_1", 0)
	if err != nil || len(edges) != 1 {
		t.Fatalf("edges = %+v err=%v", edges, err)
	}
	counts, _ := db.AssetCounts(ctx, "ws_1")
	if counts[AssetHost] != 1 {
		t.Errorf("asset counts = %v", counts)
	}

	c, err := db.UpsertCoverage(ctx, CoverageEntry{ProjectID: "ws_1", Asset: "https://example.com", Technique: "XSS", Status: "tested"})
	if err != nil {
		t.Fatalf("UpsertCoverage: %v", err)
	}
	c2, err := db.UpsertCoverage(ctx, CoverageEntry{ProjectID: "ws_1", Asset: "https://example.com", Technique: "xss", Status: "finding"})
	if err != nil || c2.ID != c.ID || c2.Status != "finding" {
		t.Errorf("coverage upsert = %+v err=%v", c2, err)
	}
	cc, _ := db.CoverageCounts(ctx, "ws_1")
	if cc["finding"] != 1 || len(cc) != 1 {
		t.Errorf("coverage counts = %v", cc)
	}
}

func TestFindingRetestRoundTrip(t *testing.T) {
	db := newFindingsDB(t)
	ctx := context.Background()
	r, err := db.InsertFindingRetest(ctx, FindingRetest{
		FindingID: "f_1", ProjectID: "ws_1", TaskID: "t_1", Tool: "sql_inject",
		Result: RetestVerified, Note: "still injectable",
	})
	if err != nil {
		t.Fatalf("InsertFindingRetest: %v", err)
	}
	if r.ID == "" || r.At == 0 {
		t.Fatalf("id/at harus terisi: %+v", r)
	}
	list, err := db.ListFindingRetests(ctx, "ws_1", "f_1")
	if err != nil || len(list) != 1 || list[0].Result != RetestVerified {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	if list, _ := db.ListFindingRetests(ctx, "ws_lain", "f_1"); len(list) != 0 {
		t.Errorf("proyek lain tidak boleh melihat retest")
	}
}
