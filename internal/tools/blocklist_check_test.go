package tools

// Test blocklist_check: kelima URL daftar diganti httptest via var
// (tor/drop/dropv6/ipsum/feodo). Kontrak privasi terkuat dikunci:
// IP target TIDAK PERNAH dikirim — server hanya melihat unduhan daftar,
// dan IP privat tidak dicocokkan walau daftar memuatnya. Plus degradasi
// satu daftar, semua daftar gagal, determinisme, dan fuzzer parser.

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

// Fixture berbentuk seperti daftar asli (Spamhaus ';' komentar, IPsum
// level polos, Feodo CSV ber-header). "10.0.0.1" sengaja ada di fixture
// tor: IP privat tidak boleh pernah dicocokkan walau daftar memuatnya.
const blocklistTorFixture = "# Tor bulk exit list (fixture)\n185.220.101.1\n45.155.205.233\n10.0.0.1\nnot-an-ip\n"

const blocklistDropFixture = "; Spamhaus DROP List (fixture)\n" +
	"; Last-Modified: 2026-03-01T00:00:00Z\n" +
	"1.10.16.0/20 ; SBL256894\n" +
	"5.183.44.0/22 ; SBL545330\n"

const blocklistDropV6Fixture = "; Spamhaus DROPv6 List (fixture)\n" +
	"; Last-Modified: 2026-03-01T00:00:00Z\n" +
	"2001:db8::/32 ; SBL1234\n"

const blocklistIPsumFixture = "# Last update: 2026-03-01 00:00:00\n1.2.3.4\n8.8.4.4\n"

const blocklistFeodoFixture = "# Feodo Tracker ip blocklist (fixture)\n" +
	`"first_seen_utc","dst_ip","dst_port","c2_status","last_online","malware"` + "\n" +
	`"2024-01-01 00:00:00","45.155.205.233","443","online","2024-01-02 00:00:00","Emotet"` + "\n" +
	`"2024-01-03 00:00:00","203.0.113.99","8080","online","2024-01-04 00:00:00","QakBot"` + "\n"

func withBlocklist(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	oldTor, oldDrop, oldDropV6, oldIPsum, oldFeodo := blocklistTorURL, blocklistDropURL, blocklistDropV6URL, blocklistIPsumBase, blocklistFeodoURL
	blocklistTorURL = srv.URL + "/torbulkexitlist"
	blocklistDropURL = srv.URL + "/drop.txt"
	blocklistDropV6URL = srv.URL + "/dropv6.txt"
	blocklistIPsumBase = srv.URL + "/ipsum"
	blocklistFeodoURL = srv.URL + "/ipblocklist.csv"
	t.Cleanup(func() {
		blocklistTorURL, blocklistDropURL, blocklistDropV6URL, blocklistIPsumBase, blocklistFeodoURL = oldTor, oldDrop, oldDropV6, oldIPsum, oldFeodo
	})
	return srv
}

// blocklistFixtureHandler melayani kelima daftar fixture.
func blocklistFixtureHandler(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/torbulkexitlist":
		fmt.Fprint(w, blocklistTorFixture)
	case "/drop.txt":
		fmt.Fprint(w, blocklistDropFixture)
	case "/dropv6.txt":
		fmt.Fprint(w, blocklistDropV6Fixture)
	case "/ipsum/3.txt":
		fmt.Fprint(w, blocklistIPsumFixture)
	case "/ipblocklist.csv":
		fmt.Fprint(w, blocklistFeodoFixture)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestBlocklistCheckRun(t *testing.T) {
	var hits atomic.Int64
	withBlocklist(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		blocklistFixtureHandler(w, r)
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := BlocklistCheck().Run(context.Background(), registry.Input{
		TaskID: "t_bl", Workdir: workdir,
		Params: map[string]any{
			"targets": []string{"185.220.101.1", "45.155.205.233", "1.10.16.5", "2001:db8::5",
				"1.2.3.4", "9.9.9.9", "10.0.0.1", "127.0.0.1", "bukan-ip"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	c := out.Summary.Counters
	if c["targets"] != 9 || c["listed"] != 5 || c["clean"] != 1 || c["private"] != 2 ||
		c["invalid"] != 1 || c["lists_loaded"] != 5 || c["list_errors"] != 0 || c["rate_limited"] != 0 {
		t.Fatalf("counters = %v", c)
	}

	// Rows deterministik (target terurut).
	var rows []string
	for _, r := range em.rows {
		rows = append(rows, r.Target+"|"+r.State)
	}
	want := []string{
		"1.10.16.5|listed",
		"1.2.3.4|listed",
		"10.0.0.1|private",
		"127.0.0.1|private",
		"185.220.101.1|listed",
		"2001:db8::5|listed",
		"45.155.205.233|listed",
		"9.9.9.9|clean",
		"bukan-ip|invalid",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v, ingin %v", rows, want)
	}

	// Satu unduhan per daftar — tidak ada request per target.
	if n := hits.Load(); n != 5 {
		t.Fatalf("hits = %d, ingin 5 (satu per daftar)", n)
	}

	detail := func(target string) string {
		for _, r := range em.rows {
			if r.Target == target {
				return r.Detail
			}
		}
		return ""
	}
	if d := detail("45.155.205.233"); !strings.Contains(d, "tor-exit") || !strings.Contains(d, "feodo(Emotet)") {
		t.Errorf("detail 45.155.205.233 = %q, ingin tor-exit + feodo(Emotet)", d)
	}
	if d := detail("2001:db8::5"); !strings.Contains(d, "SBL1234") {
		t.Errorf("detail DROPv6 = %q", d)
	}
	if d := detail("1.10.16.5"); !strings.Contains(d, "spamhaus-drop(SBL256894)") {
		t.Errorf("detail DROP = %q", d)
	}
	if d := detail("9.9.9.9"); !strings.Contains(d, "5 list") {
		t.Errorf("detail clean = %q", d)
	}
	if d := detail("10.0.0.1"); !strings.Contains(d, "privat") {
		t.Errorf("detail private = %q", d)
	}

	raw, err := os.ReadFile(filepath.Join(workdir, "blocklist_check.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	for _, wantJSON := range []string{"SBL256894", "feodo(Emotet)", `"last_update"`, `"lists"`,
		`"2026-03-01T00:00:00Z"`, `"2026-03-01 00:00:00"`} {
		if !strings.Contains(string(raw), wantJSON) {
			t.Errorf("artifact tidak memuat %q", wantJSON)
		}
	}
}

func TestBlocklistTargetNeverLeavesMachine(t *testing.T) {
	// Server mencatat SETIAP request; IP target tidak boleh muncul di
	// request mana pun — hanya unduhan daftar yang boleh terlihat.
	var mu sync.Mutex
	var reqs []string
	withBlocklist(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reqs = append(reqs, r.URL.RequestURI())
		mu.Unlock()
		blocklistFixtureHandler(w, r)
	})

	em := &collectEmitter{}
	out, err := BlocklistCheck().Run(context.Background(), registry.Input{
		TaskID: "t_bl_priv", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"203.0.113.77", "198.51.100.9", "10.0.0.1", "bukan-ip"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	c := out.Summary.Counters
	if c["clean"] != 2 || c["private"] != 1 || c["invalid"] != 1 {
		t.Fatalf("counters = %v", c)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(reqs) != 5 {
		t.Fatalf("request = %v, ingin tepat 5 unduhan daftar", reqs)
	}
	for _, req := range reqs {
		for _, tgt := range []string{"203.0.113.77", "198.51.100.9", "10.0.0.1", "bukan-ip"} {
			if strings.Contains(req, tgt) {
				t.Errorf("target %q bocor ke request %q", tgt, req)
			}
		}
	}
}

func TestBlocklistOneListDown(t *testing.T) {
	withBlocklist(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ipblocklist.csv" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		blocklistFixtureHandler(w, r)
	})

	em := &collectEmitter{}
	out, err := BlocklistCheck().Run(context.Background(), registry.Input{
		TaskID: "t_bl_down", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":    []string{"45.155.205.233", "203.0.113.99", "9.9.9.9"},
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	c := out.Summary.Counters
	if c["listed"] != 1 || c["clean"] != 2 || c["lists_loaded"] != 4 || c["list_errors"] != 1 {
		t.Fatalf("counters = %v", c)
	}
	joined := strings.Join(out.Summary.Notes, "\n")
	if !strings.Contains(joined, "daftar feodo gagal") {
		t.Errorf("notes tidak menyebut daftar gagal: %v", out.Summary.Notes)
	}
	for _, r := range em.rows {
		if r.Target == "45.155.205.233" && r.Detail != "tor-exit" {
			t.Errorf("detail tor setelah feodo down = %q", r.Detail)
		}
	}
}

func TestBlocklistAllListsDown(t *testing.T) {
	withBlocklist(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	_, err := BlocklistCheck().Run(context.Background(), registry.Input{
		TaskID: "t_bl_all", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"9.9.9.9"}, "timeout_ms": int64(3000)},
	}, &collectEmitter{})
	if err == nil || !strings.Contains(err.Error(), "semua daftar gagal") {
		t.Fatalf("err = %v, ingin semua daftar gagal", err)
	}
}

func TestBlocklistUnknownSourceRejected(t *testing.T) {
	withBlocklist(t, blocklistFixtureHandler)
	_, err := BlocklistCheck().Run(context.Background(), registry.Input{
		TaskID: "t_bl_src", Workdir: t.TempDir(),
		Params: map[string]any{"targets": []string{"9.9.9.9"}, "sources": "tor,foo"},
	}, &collectEmitter{})
	if err == nil || !strings.Contains(err.Error(), "sumber tidak dikenal") {
		t.Fatalf("err = %v, ingin sumber tidak dikenal", err)
	}
}

func TestBlocklistIPsumLevel(t *testing.T) {
	var mu sync.Mutex
	var gotPath string
	withBlocklist(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ipsum/5.txt" {
			mu.Lock()
			gotPath = r.URL.Path
			mu.Unlock()
			fmt.Fprint(w, blocklistIPsumFixture)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})

	em := &collectEmitter{}
	out, err := BlocklistCheck().Run(context.Background(), registry.Input{
		TaskID: "t_bl_lvl", Workdir: t.TempDir(),
		Params: map[string]any{
			"targets":         []string{"1.2.3.4"},
			"sources":         "ipsum",
			"ipsum_min_level": int64(5),
			"timeout_ms":      int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	mu.Lock()
	path := gotPath
	mu.Unlock()
	if path != "/ipsum/5.txt" {
		t.Fatalf("path ipsum = %q, ingin /ipsum/5.txt", path)
	}
	if out.Summary.Counters["listed"] != 1 || out.Summary.Counters["lists_loaded"] != 1 {
		t.Fatalf("counters = %v", out.Summary.Counters)
	}
}

func TestBlocklistDeterminism(t *testing.T) {
	withBlocklist(t, blocklistFixtureHandler)
	run := func(order []string) []string {
		em := &collectEmitter{}
		_, err := BlocklistCheck().Run(context.Background(), registry.Input{
			TaskID: "t_bl_det", Workdir: t.TempDir(),
			Params: map[string]any{"targets": order, "timeout_ms": int64(3000), "concurrency": int64(5)},
		}, em)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		var got []string
		for _, r := range em.rows {
			got = append(got, r.Target+"|"+r.State+"|"+r.Detail)
		}
		return got
	}
	a := run([]string{"1.2.3.4", "9.9.9.9", "45.155.205.233", "1.10.16.5"})
	b := run([]string{"45.155.205.233", "1.10.16.5", "9.9.9.9", "1.2.3.4"})
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

func TestBlocklistParsers(t *testing.T) {
	tor := parseTorList([]byte("# comment\n1.1.1.1\n\n2.2.2.2\nbukan-ip\n"))
	if len(tor) != 2 || !tor["1.1.1.1"] || !tor["2.2.2.2"] {
		t.Fatalf("parseTorList = %v", tor)
	}

	drop := parseSpamhausDrop([]byte("; comment\n1.10.16.0/20 ; SBL256894\n5.183.44.0/22;SBL545330\nbukan-cidr\n"))
	if len(drop) != 2 || drop[0].SBL != "SBL256894" || drop[1].SBL != "SBL545330" {
		t.Fatalf("parseSpamhausDrop = %+v", drop)
	}
	if !drop[0].Net.Contains(net.ParseIP("1.10.20.5")) {
		t.Errorf("1.10.20.5 tidak terdeteksi di 1.10.16.0/20")
	}

	ipsum := parseIPsum([]byte("# comment\n1.2.3.4\n8.8.4.4\t42\nbukan\n"))
	if len(ipsum) != 2 || !ipsum["1.2.3.4"] || !ipsum["8.8.4.4"] {
		t.Fatalf("parseIPsum = %v", ipsum)
	}

	feodo := parseFeodoCSV([]byte(blocklistFeodoFixture))
	if len(feodo) != 2 || feodo["45.155.205.233"] != "Emotet" || feodo["203.0.113.99"] != "QakBot" {
		t.Fatalf("parseFeodoCSV = %v", feodo)
	}
	// Tanpa header: fallback indeks 1 (ip) dan 5 (malware).
	noHdr := parseFeodoCSV([]byte("x,1.2.3.4,x,x,x,Emotet\n"))
	if noHdr["1.2.3.4"] != "Emotet" {
		t.Fatalf("parseFeodoCSV tanpa header = %v", noHdr)
	}

	if u := blocklistLastUpdate([]byte("; Last-Modified: 2026-03-01T00:00:00Z\n")); u != "2026-03-01T00:00:00Z" {
		t.Errorf("last update spamhaus = %q", u)
	}
	if u := blocklistLastUpdate([]byte("# Last update: 2026-03-01 00:00:00\n")); u != "2026-03-01 00:00:00" {
		t.Errorf("last update ipsum = %q", u)
	}
	if u := blocklistLastUpdate([]byte("# nothing here\n")); u != "" {
		t.Errorf("last update tanpa tanggal = %q", u)
	}
}

func TestBlocklistMatchOrder(t *testing.T) {
	sets := &blocklistSets{
		tor:   map[string]bool{"1.2.3.4": true},
		ipsum: map[string]bool{"1.2.3.4": true},
		feodo: map[string]string{"1.2.3.4": "Emotet"},
	}
	_, net4, _ := net.ParseCIDR("1.2.3.0/24")
	_, net6, _ := net.ParseCIDR("2001:db8::/32")
	sets.drop = []blocklistCIDR{{Net: net4, SBL: "SBL1"}}
	sets.dropv6 = []blocklistCIDR{{Net: net6, SBL: "SBL2"}}

	// IPv4: urutan sumber tetap (tor → drop → ipsum → feodo); set v6 tidak
	// boleh ikut match.
	hits := matchBlocklists(sets, net.ParseIP("1.2.3.4"))
	want := []string{"tor-exit", "spamhaus-drop(SBL1)", "ipsum", "feodo(Emotet)"}
	if strings.Join(hits, "|") != strings.Join(want, "|") {
		t.Fatalf("hits v4 = %v, ingin %v", hits, want)
	}

	// IPv6: hanya set v6 yang match.
	hits6 := matchBlocklists(sets, net.ParseIP("2001:db8::5"))
	want6 := []string{"spamhaus-dropv6(SBL2)"}
	if strings.Join(hits6, "|") != strings.Join(want6, "|") {
		t.Fatalf("hits v6 = %v, ingin %v", hits6, want6)
	}

	if got := matchBlocklists(&blocklistSets{}, net.ParseIP("9.9.9.9")); len(got) != 0 {
		t.Fatalf("hits kosong = %v", got)
	}
}

// FuzzBlocklistParse: semua parser daftar harus tahan input acak.
func FuzzBlocklistParse(f *testing.F) {
	f.Add(blocklistTorFixture)
	f.Add(blocklistDropFixture)
	f.Add(blocklistDropV6Fixture)
	f.Add(blocklistIPsumFixture)
	f.Add(blocklistFeodoFixture)
	f.Add("")
	f.Add("\n\n#\n")
	f.Add("1.2.3.4 ; SBL1\n")
	f.Add(`"a","b"`)
	f.Fuzz(func(t *testing.T, s string) {
		b := []byte(s)
		for ip := range parseTorList(b) {
			if net.ParseIP(ip) == nil {
				t.Errorf("tor memuat non-IP: %q", ip)
			}
		}
		for _, e := range parseSpamhausDrop(b) {
			if e.Net == nil {
				t.Error("drop entry tanpa Net")
			}
		}
		for ip := range parseIPsum(b) {
			if net.ParseIP(ip) == nil {
				t.Errorf("ipsum memuat non-IP: %q", ip)
			}
		}
		for ip, mal := range parseFeodoCSV(b) {
			if net.ParseIP(ip) == nil {
				t.Errorf("feodo memuat non-IP: %q", ip)
			}
			if mal == "" {
				t.Error("feodo malware kosong")
			}
		}
		if u := blocklistLastUpdate(b); len(u) > 63 { // 60 + 3 byte "…"
			t.Errorf("last update kepanjangan: %q", u)
		}
	})
}
