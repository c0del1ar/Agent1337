package tools

// Test peeringdb_asn: API peeringdb.com diganti httptest via var
// peeringDBBase. ASN valid → baris net dengan detail ringkas; 404 dan
// data[] kosong → not_found; bukan-ASN → invalid offline. Plus kasus IPv6
// loopback, determinisme, dan fuzzer parser.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"agent1337/internal/registry"
)

// peeringDBFixture bentuk asli respons /api/net (subset yang dipakai).
const peeringDBFixture = `{"data":[{"id":1,"org_id":2,"name":"Cloudflare, Inc.",` +
	`"aka":"Cloudflare","website":"https://www.cloudflare.com/","irr_as_set":"AS13335:AS-CLOUDFLARE",` +
	`"info_prefixes4":80000,"info_prefixes6":30000,"policy_general":"Open",` +
	`"looking_glass":"https://lg.cloudflare.com/","route_server":"https://route.cloudflare.com/",` +
	`"social_media":[{"service":"twitter","identifier":"cloudflare"}],` +
	`"created":"2010-07-21T00:00:00Z","updated":"2024-01-01T00:00:00Z"}],"meta":{}}`

const peeringDBEmptyFixture = `{"data":[],"meta":{"error":"Entity not found"}}`

func withPeeringDB(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := peeringDBBase
	peeringDBBase = srv.URL
	t.Cleanup(func() { peeringDBBase = old })
	return srv
}

func TestPeeringDBRun(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	withPeeringDB(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.Path+"?asn="+r.URL.Query().Get("asn"))
		mu.Unlock()
		switch r.URL.Query().Get("asn") {
		case "13335":
			fmt.Fprint(w, peeringDBFixture)
		case "64500":
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, peeringDBEmptyFixture)
		case "64501":
			// 200 dengan data[] kosong (bentuk kedua "tidak ada").
			fmt.Fprint(w, peeringDBEmptyFixture)
		case "64502":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := PeeringDBASN().Run(context.Background(), registry.Input{
		TaskID: "t_pdb", Workdir: workdir,
		Params: map[string]any{
			"targets":    []string{"AS13335", "13335", "AS64500", "AS64501", "AS64502", "bukan-asn"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["asns"] != 6 || out.Summary.Counters["nets"] != 2 ||
		out.Summary.Counters["not_found"] != 2 || out.Summary.Counters["invalid"] != 1 ||
		out.Summary.Counters["errors"] != 1 || out.Summary.Counters["rate_limited"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}

	// Rows deterministik (target terurut ASCII: "13335" < "AS13335" < ...).
	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"13335|net",
		"AS13335|net",
		"AS64500|not_found",
		"AS64501|not_found",
		"AS64502|error",
		"bukan-asn|invalid",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v, ingin %v", rows, want)
	}

	// Detail baris net: nama — IRR — jumlah prefix.
	d := em.rows[0].Detail
	if !strings.Contains(d, "Cloudflare, Inc.") || !strings.Contains(d, "AS13335:AS-CLOUDFLARE") ||
		!strings.Contains(d, "80000 IPv4") || !strings.Contains(d, "30000 IPv6") {
		t.Errorf("detail net = %q", d)
	}
	// Bukan-ASN tidak pernah di-query.
	for _, q := range queries {
		if strings.Contains(q, "bukan-asn") {
			t.Fatalf("input invalid bocor ke layanan: %q", q)
		}
	}
	if len(queries) != 5 {
		t.Fatalf("queries = %v, ingin 5 (invalid offline)", queries)
	}

	raw, err := os.ReadFile(filepath.Join(workdir, "peeringdb_nets.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	for _, wantJSON := range []string{"AS13335:AS-CLOUDFLARE", "https://lg.cloudflare.com/", `"state": "not_found"`} {
		if !strings.Contains(string(raw), wantJSON) {
			t.Errorf("artifact tidak memuat %q", wantJSON)
		}
	}
}

func TestPeeringDBInvalidNeverLeavesMachine(t *testing.T) {
	var hits atomic.Int64
	withPeeringDB(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "jangan sampai kesini", http.StatusInternalServerError)
	})

	em := &collectEmitter{}
	out, err := PeeringDBASN().Run(context.Background(), registry.Input{
		TaskID: "t_pdb2", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{"", "AS", "AS0", "0", "-1", "AS4294967296", "8.8.8.8", "example.com"},
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("server dihit %d kali — input invalid bocor ke layanan", n)
	}
	if out.Summary.Counters["invalid"] != 8 {
		t.Fatalf("invalid = %d, ingin 8: %v", out.Summary.Counters["invalid"], out.Summary.Counters)
	}
}

func TestPeeringDBIPv6Loopback(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("listener IPv6 loopback tidak tersedia: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, peeringDBFixture)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	old := peeringDBBase
	peeringDBBase = "http://" + ln.Addr().String()
	t.Cleanup(func() { peeringDBBase = old })

	em := &collectEmitter{}
	out, err := PeeringDBASN().Run(context.Background(), registry.Input{
		TaskID: "t_pdb_v6", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"AS13335"}, "timeout_ms": int64(3000)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["nets"] != 1 {
		t.Fatalf("nets = %d via [::1]", out.Summary.Counters["nets"])
	}
}

func TestPeeringDBDeterminism(t *testing.T) {
	withPeeringDB(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, peeringDBFixture)
	})
	run := func(order []string) []string {
		em := &collectEmitter{}
		_, err := PeeringDBASN().Run(context.Background(), registry.Input{
			TaskID: "t_det", Workdir: t.TempDir(),
			Params: map[string]any{"targets": order, "timeout_ms": int64(3000), "concurrency": int64(2)},
		}, em)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var got []string
		for _, r := range em.rows {
			got = append(got, r.Target+"|"+r.State)
		}
		return got
	}
	a := run([]string{"AS64500", "AS64501", "AS13335"})
	b := run([]string{"AS13335", "AS64500", "AS64501"})
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

// FuzzPeeringDBParse: parser JSON respons harus tahan input acak.
func FuzzPeeringDBParse(f *testing.F) {
	f.Add(peeringDBFixture)
	f.Add(peeringDBEmptyFixture)
	f.Add(`{"data":[],"meta":{}}`)
	f.Add(`{"data":[{"name":"X","info_prefixes4":"banyak"}]}`)
	f.Add(`{"data":[{"name":"X"}`)
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		data, err := parsePeeringDBResponse([]byte(s))
		if err != nil {
			return
		}
		if len(data.Data) > 0 {
			_ = data.Data[0].Name
		}
		_ = data.Meta.Error
	})
}
