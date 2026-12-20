package gateway

import (
	"context"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// TestEphemeralSessionBrowserExtraAndTrafficInMemory: sesi Private
// menandai Extra private_session dan traffic tidak pernah masuk SQLite
// tetapi tetap terlihat lewat proxy_flows/proxy_replay selama sesi.
func TestEphemeralSessionBrowserExtraAndTrafficInMemory(t *testing.T) {
	g, _ := newTestGatewayDir(t)
	registerGapsTools()
	fake := &fakeProxyProvider{startRes: registry.ProxyStartResult{Addr: "127.0.0.1:18081"}}
	g.SetProxyProvider(fake)
	ctx := context.Background()

	priv, err := g.db.CreatePrivateConversation(ctx, "priv", "ws_ephem")
	if err != nil {
		t.Fatalf("CreatePrivateConversation: %v", err)
	}
	normal, _ := g.db.CreateConversation(ctx, "normal", "ws_ephem")

	if extra := g.utilityExtra(priv.ID); extra["private_session"] != true {
		t.Fatalf("utilityExtra private_session = %v", extra["private_session"])
	}
	if extra := g.utilityExtra(normal.ID); extra["private_session"] != nil {
		t.Fatalf("percakapan normal tidak boleh private_session: %v", extra["private_session"])
	}

	res := g.Execute(ctx, "proxy_listen", map[string]any{"addr": "127.0.0.1:0"}, priv.ID, nil)
	if res.Status != "ok" {
		t.Fatalf("proxy_listen: %s %s", res.Status, res.Error)
	}
	fake.record(ProxyFlow{
		Method: "GET", URL: "https://example.com/a", Host: "example.com", Scheme: "https",
		RespStatus: 200, RespBody: []byte("hello"), StartedAt: 1,
	})
	if rows, err := g.db.ListTrafficFlows(ctx, "ws_ephem", store.TrafficFilter{Limit: 10}); err != nil || len(rows) != 0 {
		t.Fatalf("traffic private bocor ke DB: %d %v", len(rows), err)
	}
	rows := g.listEphemeralTraffic(priv.ID, "ws_ephem", registry.TrafficFilter{Limit: 10})
	if len(rows) != 1 || rows[0].RespBody != "hello" {
		t.Fatalf("ephemeral flows = %+v", rows)
	}
	origID := rows[0].ID
	if origID == "" {
		t.Fatal("flow ephemeral tanpa id")
	}

	res = g.Execute(ctx, "proxy_flows", map[string]any{"host": "example.com"}, priv.ID, nil)
	if res.Status != "ok" || res.Summary == nil || len(res.Summary.Samples) != 1 {
		t.Fatalf("proxy_flows ephemeral: %+v", res)
	}

	res = g.Execute(ctx, "proxy_replay", map[string]any{"flow_id": origID}, priv.ID, nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("proxy_replay ephemeral: %s %s", res.Status, res.Error)
	}
	if len(fake.replayArgs) != 1 || fake.replayArgs[0].url != "https://example.com/a" {
		t.Fatalf("replayArgs = %+v", fake.replayArgs)
	}
	savedID, _ := res.Summary.Fields["saved_flow_id"].(string)
	if savedID == "" || savedID == origID {
		t.Fatalf("saved_flow_id = %q", savedID)
	}
	if rows, _ := g.db.ListTrafficFlows(ctx, "ws_ephem", store.TrafficFilter{Limit: 10}); len(rows) != 0 {
		t.Fatalf("replay private bocor ke DB: %d", len(rows))
	}
	if got := g.listEphemeralTraffic(priv.ID, "ws_ephem", registry.TrafficFilter{Limit: 10}); len(got) != 2 {
		t.Fatalf("flow ephemeral setelah replay = %d, ingin 2", len(got))
	}

	g.DropEphemeralTraffic(priv.ID)
	if got := g.listEphemeralTraffic(priv.ID, "ws_ephem", registry.TrafficFilter{Limit: 10}); len(got) != 0 {
		t.Fatalf("DropEphemeralTraffic meninggalkan %d flow", len(got))
	}
}
