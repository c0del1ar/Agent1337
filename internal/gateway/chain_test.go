package gateway

// Test chaining per-producer (PLAN/00 §3): task:<id> kini mengikuti
// ChainStates tool penghasil — web_fuzz "found" bisa dirantai ke
// http_probe, URL utuh dipertahankan, dan pesan error memuat histogram
// state yang bisa ditindaklanjuti model.

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/tools"
)

var chainRegOnce sync.Once

// registerChainTools: registry.Register panic bila duplikat, jadi cek
// dulu — test lain di package ini mendaftarkan tool yang sama.
func registerChainTools() {
	chainRegOnce.Do(func() {
		for _, tool := range []struct {
			name string
			reg  func() *registry.Tool
		}{
			{"web_fuzz", tools.WebFuzz},
			{"web_vuln_probe", tools.WebVulnProbe},
		} {
			if _, ok := registry.Get(tool.name); !ok {
				registry.Register(tool.reg())
			}
		}
	})
}

// seedChainTask membuat task selesai + baris hasil dengan state apa adanya.
func seedChainTask(t *testing.T, g *Gateway, db *store.DB, tool string, rows []store.ResultRow) string {
	t.Helper()
	ctx := context.Background()
	if err := db.CreateTask(ctx, store.Task{
		ID: "t_chain_" + tool + "_" + strings.ToLower(tool)[:2], Tool: tool, ToolVersion: "1", Status: "completed",
		Params: "{}", Workdir: "/tmp/nowhere", CreatedAt: time.Now().Unix(),
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := db.InsertResults(ctx, "t_chain_"+tool+"_"+strings.ToLower(tool)[:2], rows); err != nil {
		t.Fatalf("InsertResults: %v", err)
	}
	return "t_chain_" + tool + "_" + strings.ToLower(tool)[:2]
}

func TestChainWebFuzzFoundIntoURLConsumer(t *testing.T) {
	registerChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "web_fuzz", []store.ResultRow{
		{Seq: 1, Target: "https://target.example:8443/admin", State: "found"},
		{Seq: 2, Target: "http://target.example/.git/config", State: "found"},
		{Seq: 3, Target: "https://target.example/", State: "notfound"},
	})

	// Consumer url: URL utuh dipertahankan — skema, port, path.
	chain, detail, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chainTargetsForConsumer: %v", err)
	}
	if detail != "" {
		t.Fatalf("detail = %q, ingin kosong", detail)
	}
	if len(chain) != 2 {
		t.Fatalf("chain = %+v, ingin 2 URL (state found saja)", chain)
	}
	if chain[0].Target != "http://target.example/.git/config" {
		t.Errorf("url[0] = %s", chain[0].Target)
	}
	if chain[1].Target != "https://target.example:8443/admin" {
		t.Errorf("url[1] = %s — skema/port/path harus utuh", chain[1].Target)
	}
}

func TestChainHostlistExtractsHostFromURL(t *testing.T) {
	registerChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "web_fuzz", []store.ResultRow{
		{Seq: 1, Target: "https://target.example:8443/admin", State: "found"},
	})

	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	// Port DILEPAS: consumer hostlist memakai param port sendiri, dan
	// bentuk host:port lama malah ditolak parser hostlist (':' tidak
	// valid untuk hostname). IPv6 pun kehilangan kurungnya di sini —
	// "[::1]" jadi "::1" yang bentuk kanoniknya.
	if len(hosts) != 1 || hosts[0] != "target.example" {
		t.Fatalf("hosts = %v, ingin host tanpa port dari URL", hosts)
	}
}

func TestChainDiscoverStillWorks(t *testing.T) {
	registerChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "discover_hosts", []store.ResultRow{
		{Seq: 1, Target: "10.0.0.5", State: "live"},
		{Seq: 2, Target: "10.0.0.6", State: "dead"},
	})
	hosts, err := g.taskUsableHosts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 1 || hosts[0] != "10.0.0.5" {
		t.Fatalf("hosts = %v, ingin [10.0.0.5]", hosts)
	}
}

func TestChainErrorListsStateHistogram(t *testing.T) {
	registerChainTools()
	g, db := newBareGateway(t)
	// Task http_probe yang error-nya saja — dulu error menyebut
	// live/open tanpa petunjuk; sekarang histogram state muncul.
	taskID := seedChainTask(t, g, db, "web_fuzz", []store.ResultRow{
		{Seq: 1, Target: "https://x/1", State: "notfound"},
		{Seq: 2, Target: "https://x/2", State: "notfound"},
		{Seq: 3, Target: "https://x/3", State: "error"},
	})
	// Paksa chainStates yang tidak cocok: produk tidak punya state chainable.
	_, err := g.taskUsableHosts(context.Background(), taskID)
	if err == nil {
		t.Fatal("harusnya error (tidak ada state found)")
	}
	for _, want := range []string{"notfound=2", "error=1"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q tidak memuat %q", err.Error(), want)
		}
	}
}

func TestChainStatesForFallback(t *testing.T) {
	if got := chainStatesFor("tool_tidak_ada"); len(got) != 2 || got[0] != "live" {
		t.Errorf("fallback = %v, ingin [live open]", got)
	}
	if got := chainStatesFor("web_fuzz"); len(got) != 1 || got[0] != "found" {
		t.Errorf("web_fuzz = %v, ingin [found]", got)
	}
}

func TestChainCandidatePrefixMatch(t *testing.T) {
	registerChainTools()
	g, db := newBareGateway(t)
	taskID := seedChainTask(t, g, db, "web_vuln_probe", []store.ResultRow{
		{Seq: 1, Target: "https://x/login", State: "candidate_sqli"},
	})
	chain, _, err := g.chainTargetsForConsumer(context.Background(), taskID, true)
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 1 || chain[0].State != "candidate_sqli" {
		t.Fatalf("chain = %+v, prefix candidate harus cocok", chain)
	}
}
