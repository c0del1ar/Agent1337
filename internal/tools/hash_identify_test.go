package tools

// Test hash_identify: API hashlookup.circl.lu diganti httptest via var
// hashIdentifyBase. Kontrak privasi dikunci: sha256/sha512 dan hash
// non-hex diklasifikasi OFFLINE — tidak boleh menyentuh server (sumber
// hanya melayani md5/sha1). Plus determinisme dan fuzzer classifier.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"agent1337/internal/registry"
)

// Fixture record hashlookup bentuk nyata (field huruf besar, parents[]).
const hashIdentifyFixtureKnown = `{"CRC32":"6851CF3C","FileName":"eicar.com","FileSize":"68",` +
	`"KnownMalicious":"malshare.com","MD5":"44D88612FEA8A8F36DE82E1278ABB02F",` +
	`"SHA-1":"3395856CE81F2B7382DEE72602F798B642F14140",` +
	`"SHA-256":"275A021BBFB6489E54D471899F7DB9D1663FC695EC2FE2A2C4538AABF651FD0F",` +
	`"mimetype":"text/plain","db":"nsrl_legacy","source":"RDS_2025.03.1_android.db",` +
	`"ProductCode":{"ProductName":"Gentoo Linux 2005.0"},"hashlookup:parent-total":2,` +
	`"parents":[{"PackageName":"eicar","PackageVersion":"1.0","PackageDescription":"test file"},` +
	`{"FileName":"/usr/share/eicar.com"}]}`

func withHashIdentify(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := hashIdentifyBase
	hashIdentifyBase = srv.URL
	t.Cleanup(func() { hashIdentifyBase = old })
	return srv
}

func TestHashIdentifyRun(t *testing.T) {
	var hits atomic.Int64
	withHashIdentify(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/lookup/md5/44d88612fea8a8f36de82e1278abb02f",
			"/lookup/sha1/3395856ce81f2b7382dee72602f798b642f14140":
			fmt.Fprint(w, hashIdentifyFixtureKnown)
		case "/lookup/md5/00000000000000000000000000000000":
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"message":"Non existing MD5"}`)
		case "/lookup/md5/11111111111111111111111111111111":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := HashIdentify().Run(context.Background(), registry.Input{
		TaskID: "t_hash", Workdir: workdir,
		Params: map[string]any{
			"targets": "44D88612FEA8A8F36DE82E1278ABB02F, 3395856ce81f2b7382dee72602f798b642f14140\n" +
				"00000000000000000000000000000000, 11111111111111111111111111111111\n" +
				"275a021bbfb6489e54d471899f7db9d1663fc695ec2fe2a2c4538aabf651fd0f\n" +
				"bukan-hash, 1234567890abcdef, 44d88612fea8a8f36de82e1278abb02f",
			"timeout_ms": int64(3000),
		},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// 8 unik setelah dedup lowercase (md5 EICAR muncul 2x).
	wantCounters := map[string]int64{
		"hashes": 7, "known": 2, "unknown": 1, "unsupported": 1,
		"invalid": 2, "errors": 1, "rate_limited": 1,
	}
	for k, v := range wantCounters {
		if out.Summary.Counters[k] != v {
			t.Errorf("counter %s = %d, ingin %d (semua: %v)", k, out.Summary.Counters[k], v, out.Summary.Counters)
		}
	}
	// Hanya md5/sha1 yang menyentuh server: 4 request (2 known + 1 unknown + 1 rate limited).
	if n := hits.Load(); n != 4 {
		t.Errorf("hits = %d, ingin 4 (sha256/invalid tidak dikirim)", n)
	}

	var got []string
	for _, r := range em.rows {
		got = append(got, r.Target+"|"+r.State)
	}
	want := []string{
		"00000000000000000000000000000000|unknown",
		"11111111111111111111111111111111|error",
		"1234567890abcdef|invalid",
		"275a021bbfb6489e54d471899f7db9d1663fc695ec2fe2a2c4538aabf651fd0f|unsupported",
		"3395856ce81f2b7382dee72602f798b642f14140|known",
		"44d88612fea8a8f36de82e1278abb02f|known",
		"bukan-hash|invalid",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows = %v\n ingin %v", got, want)
	}

	// Detail record EICAR menyebut nama file + mimetype + parents + KnownMalicious.
	for _, r := range em.rows {
		if r.Target == "44d88612fea8a8f36de82e1278abb02f" {
			for _, want := range []string{"eicar.com", "text/plain", "eicar 1.0", "malshare.com"} {
				if !strings.Contains(r.Detail, want) {
					t.Errorf("detail = %q, tidak memuat %q", r.Detail, want)
				}
			}
		}
	}

	raw, err := os.ReadFile(filepath.Join(workdir, "hash_identify.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	for _, wantJSON := range []string{"eicar.com", `"state": "unsupported"`, `"known_malicious": "malshare.com"`} {
		if !strings.Contains(string(raw), wantJSON) {
			t.Errorf("artifact tidak memuat %q", wantJSON)
		}
	}
}

func TestHashIdentifyOfflineInputsNeverLeaveMachine(t *testing.T) {
	var hits atomic.Int64
	withHashIdentify(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "jangan sampai kesini", http.StatusInternalServerError)
	})

	sha256Hex := strings.Repeat("ab", 32)
	sha512Hex := strings.Repeat("cd", 64)
	em := &collectEmitter{}
	out, err := HashIdentify().Run(context.Background(), registry.Input{
		TaskID: "t_hash2", Workdir: t.TempDir(),
		Params: map[string]any{"targets": sha256Hex + ", " + sha512Hex + ", bukan-hash, , zz" + strings.Repeat("0", 30)},
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("server dihit %d kali — input offline bocor", n)
	}
	if out.Summary.Counters["unsupported"] != 2 || out.Summary.Counters["invalid"] != 2 {
		t.Fatalf("counters = %v, ingin unsupported 2 invalid 2", out.Summary.Counters)
	}
}

func TestHashIdentifyClassifier(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"44d88612fea8a8f36de82e1278abb02f", "md5"},
		{"44D88612FEA8A8F36DE82E1278ABB02F", "md5"},
		{"3395856ce81f2b7382dee72602f798b642f14140", "sha1"},
		{strings.Repeat("a", 64), "sha256"},
		{strings.Repeat("a", 128), "sha512"},
		{"zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz", "invalid"}, // 32 char tapi bukan hex
		{strings.Repeat("g", 40), "invalid"},
		{"abc", "invalid"},
		{"", "invalid"},
		{strings.Repeat("a", 63), "invalid"},
		{strings.Repeat("a", 65), "invalid"},
	}
	for _, c := range cases {
		if got := classifyHashHex(c.in); got != c.want {
			t.Errorf("classifyHashHex(%q) = %q, ingin %q", c.in, got, c.want)
		}
	}
}

func TestHashIdentifyDeterminism(t *testing.T) {
	withHashIdentify(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, hashIdentifyFixtureKnown)
	})
	run := func(order string) []string {
		em := &collectEmitter{}
		_, err := HashIdentify().Run(context.Background(), registry.Input{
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
	a := run("44d88612fea8a8f36de82e1278abb02f, 00000000000000000000000000000000, bukan-hash")
	b := run("bukan-hash, 44d88612fea8a8f36de82e1278abb02f, 00000000000000000000000000000000")
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatalf("dua run berbeda:\n%v\nvs\n%v", a, b)
	}
}

// FuzzHashIdentifyClassify: classifier tidak boleh panic dan selalu
// mengembalikan kategori yang dikenal.
func FuzzHashIdentifyClassify(f *testing.F) {
	f.Add("44d88612fea8a8f36de82e1278abb02f")
	f.Add("3395856ce81f2b7382dee72602f798b642f14140")
	f.Add(strings.Repeat("a", 64))
	f.Add(strings.Repeat("a", 128))
	f.Add("bukan-hash")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		switch classifyHashHex(s) {
		case "md5", "sha1", "sha256", "sha512", "invalid":
		default:
			t.Errorf("kategori tak dikenal untuk %q", s)
		}
	})
}
