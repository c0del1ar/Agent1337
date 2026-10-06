package gateway

// Test lanjutan hardening-pass: menutup gap coverage gateway (§8.4 menandai
// gateway sebagai satu-satunya target §5.2 yang belum terpenuhi).
//
// Fokus file ini bukan "punya test" tapi jalur yang BELUM pernah dieksekusi
// sama sekali: batas ekspansi hostlist/CIDR, propagasi error validasi param,
// tepi attachment (tak terbaca / kosong / di luar workspace / melebihi batas),
// chaining task: yang ditolak karena belum selesai, dan jalur DB gagal.
//
// Catatan jujur soal yang TIDAK dicakup di sini: GetCounters/ListArtifacts
// yang gagal (gateway.go) butuh task yang terbaca tapi query berikutnya
// gagal — butuh seam pada *sql.DB yang tidak ada. rows.Scan gagal di
// taskUsableHosts juga tidak direkayasa. Keduanya dibiarkan, bukan dipalsukan.

import (
	"agent1337/internal/audit"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---- fixture ----

// newBareGateway membuat gateway dengan DB hidup tapi manager TIDAK di-Start.
//
// Dipakai test yang hanya menulis ke DB secara langsung lalu memanggil
// helper gateway (chaining, ringkasan, validasi). Tidak ada worker yang bisa
// menyentuh DB, jadi tidak ada balapan dengan goroutine -- berbeda dengan
// newTestGateway yang menjalankan manager dan karena itu tidak aman dipakai
// untuk test yang menutup DB di tengah jalan.
func newBareGateway(t *testing.T) (*Gateway, *store.DB) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	aud, err := audit.Open(dir, db, nil)
	if err != nil {
		t.Fatalf("audit.Open: %v", err)
	}
	m := taskmgr.New(db, dir, nil)
	m.SetSink(nopSink{})
	t.Cleanup(func() { db.Close() })
	g := New(db, aud, m, nil)
	g.SetContext(ContextProvider{WorkspacePath: dir})
	return g, db
}

// newDeadDBGateway mengembalikan gateway yang DB-nya sudah ditutup.
//
// Menutup DB adalah cara paling jujur menyuntikkan kegagalan I/O: bukan mock
// yang bisa memalsukan kondisi, tapi kegagalan sungguhan dari lapisan
// yang sama dengan yang dipakai produksi. Semua jalur "DB gagal" diuji
// lewat jalur ini, bukan stub.
func newDeadDBGateway(t *testing.T) *Gateway {
	t.Helper()
	g, db := newBareGateway(t)
	if err := db.Close(); err != nil {
		t.Fatalf("db.Close: %v", err)
	}
	return g
}

// seedTask membuat task langsung di DB dengan status yang diminta, tanpa
// lewat manager -- supaya status tak biasa (mis. "running") bisa dibuat
// tanpa menjalankan worker sungguhan.
func seedTask(t *testing.T, db *store.DB, status string) string {
	t.Helper()
	// ID dibentuk seperti task produksi: t_ + alnum huruf besar (ULID).
	// Bentuk itu disengaja -- taskRefPattern hanya menerima [0-9A-Za-z]+,
	// jadi ID yang memuat underscore akan terpotong saat dirujuk.
	id := fmt.Sprintf("t_01HQ%06d", cov2Seq)
	cov2Seq++
	err := db.CreateTask(context.Background(), store.Task{
		ID: id, Tool: "discover_hosts", ToolVersion: "1.0.0",
		Status: status, Params: "{}", Workdir: t.TempDir(), CreatedAt: 1,
	})
	if err != nil {
		t.Fatalf("CreateTask(%s): %v", status, err)
	}
	return id
}

var cov2Once sync.Once

func registerCov2Tools() {
	cov2Once.Do(func() {
		// cov2_capture hanya butuh melihat apa yang gateway kirim sebagai
		// lampiran + extra.
		registry.Register2(&registry.Tool{
			Name: "cov2_capture", Version: "1.0.0", Category: "test",
			Kind: registry.KindUtility, RiskLevel: registry.RiskLow,
			Description: "test tool (menangkap Input)",
			Params:      []registry.Param{},
			Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
				cov2Input = in
				return registry.Output{Summary: registry.SummarySpec{Tool: "cov2_capture", Status: "ok"}}, nil
			},
		})
		// Utility berisiko tinggi tanpa Gate func: harus diparkir, dan saat DB
		// mati SubmitPending-nya gagal.
		registry.Register2(&registry.Tool{
			Name: "cov2_high", Version: "1.0.0", Category: "test",
			Kind: registry.KindUtility, RiskLevel: registry.RiskHigh,
			Description: "test tool (manifest high, tanpa param)",
			Params:      []registry.Param{},
			Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
				return registry.Output{Summary: registry.SummarySpec{Tool: "cov2_high", Status: "ok"}}, nil
			},
		})
	})
}

// cov2Seq memberi nomor unik untuk ID task hasil seedTask.
var cov2Seq = 0

// cov2Input menyimpan Input dari utility terakhir. Execute jalan sinkron
// pada goroutine yang sama dengan test dan tidak ada test paralel di file
// ini, jadi mutex hanya menambah maca tanpa melindungi apa pun.
var cov2Input registry.Input

func takeCov2Input() registry.Input { return cov2Input }

// ---- hostlist: batas ekspansi ----

func TestHostlistLimitsAndHostnameEdges(t *testing.T) {
	// Batas host ditegakkan pada entri biasa: dengan max=1, entri kedua
	// ditolak (bukan diam-diam dipotong).
	if _, err := ParseHostlist("a.example.com,b.example.com", 1); err == nil ||
		!strings.Contains(err.Error(), "melebihi batas") {
		t.Errorf("2 host dengan max=1: err = %v, ingin penolakan batas", err)
	}
	// Guard lebar menolak /16 dan lebih lebar; batas sebenarnya /17, dan
	// pesan errornya harus menyebut /17 -- menyebut /16 membuat user
	// diberi tahu dia melewati batas yang justru ditolak.
	if _, err := ParseHostlist("10.0.0.0/16", 0); err == nil ||
		!strings.Contains(err.Error(), "minimal /17") {
		t.Errorf("CIDR /16: err = %v, ingin pesan batas /17", err)
	}
	// Batas ekspansi diuji terpisah di /20 (4094 host): max=5 memotong
	// lebih dulu, jadi yang menolak adalah batas ekspansi, bukan guard lebar.
	if _, err := ParseHostlist("10.0.0.0/20", 5); err == nil ||
		!strings.Contains(err.Error(), "melebihi batas") {
		t.Errorf("CIDR /20 dengan max=5: err = %v, ingin penolakan batas ekspansi", err)
	}
}

func TestValidHostnameEdges(t *testing.T) {
	tooLong := strings.Repeat("a", 64) + ".example.com"
	cases := []struct {
		in   string
		want bool
		why  string
	}{
		{"", false, "string kosong"},
		{strings.Repeat("a", 254), false, "lebih dari 253 karakter"},
		{"a..b", false, "label kosong di tengah"},
		{"example.com.", false, "label kosong di akhir (trailing dot)"},
		{tooLong, false, "label lebih dari 63 karakter"},
		{"no_here.example.com", true, "underscore sah untuk host internal"},
		{"a-b.example.com", true, "strip sah"},
	}
	for _, tc := range cases {
		if got := validHostname(tc.in); got != tc.want {
			t.Errorf("validHostname(%q) = %v, ingin %v (%s)", tc.in, got, tc.want, tc.why)
		}
	}
}

// TestExpandCIDRWideIPv6IsRejected menguji guard yang BENAR-benarledge
// (/112), karena batas kedua di expandCIDR tidak bisa terjangkau: once
// ones >= 112, 128-ones <= 16 sehingga total <= 65536 danrafted cek
// `total > 65536` tidak pernah benar.
func TestExpandCIDRWideIPv6IsRejected(t *testing.T) {
	for _, c := range []string{"2001:db8::/111", "2001:db8::/64", "2001:db8::/32", "::/0"} {
		if _, err := expandCIDR(c, 0); err == nil || !strings.Contains(err.Error(), "terlalu lebar") {
			t.Errorf("expandCIDR(%q) = %v, ingin penolakan IPv6 lebar", c, err)
		}
	}
	got, err := expandCIDR("2001:db8::/112", 0)
	if err != nil || len(got) != 65536 {
		t.Errorf("/112 = %d host, %v; ingin tepat 65536", len(got), err)
	}
}

// ---- schema: default, min, bool dari string, tipe salah ----

func TestValidateParamsDefaultAndMinBound(t *testing.T) {
	reg := &registry.Tool{
		Name: "cov2_schema", Kind: registry.KindUtility,
		Params: []registry.Param{
			{Name: "mode", Type: registry.ParamString, Default: "quick", Description: "mode"},
			{Name: "n", Type: registry.ParamInt, Min: i64p(10), Description: "n"},
		},
	}
	// Param opsional yang tidak diisi harus dapat DEFAULT-nya, bukan hilang —
	// tool yang rely on default akan dapat string kosong tanpa ini.
	clean, err := ValidateParams(reg, map[string]any{"n": 10})
	if err != nil {
		t.Fatalf("n=10 ditolak: %v", err)
	}
	if clean["mode"] != "quick" {
		t.Errorf("default mode = %v, ingin \"quick\"", clean["mode"])
	}
	if _, err := ValidateParams(reg, map[string]any{"n": 9}); err == nil ||
		!strings.Contains(err.Error(), "batas minimum") {
		t.Errorf("n=9: err = %v, ingin penolakan batas minimum", err)
	}
}

func TestValidateParamsBoolFromString(t *testing.T) {
	reg := &registry.Tool{
		Name: "cov2_bool", Kind: registry.KindUtility,
		Params: []registry.Param{{Name: "flag", Type: registry.ParamBool, Required: true}},
	}
	for _, s := range []string{"false", "0", "no"} {
		clean, err := ValidateParams(reg, map[string]any{"flag": s})
		if err != nil {
			t.Fatalf("flag=%q ditolak: %v", s, err)
		}
		if clean["flag"] != false {
			t.Errorf("flag=%q = %v, ingin false", s, clean["flag"])
		}
	}
	for _, s := range []string{"true", "1", "yes"} {
		clean, err := ValidateParams(reg, map[string]any{"flag": s})
		if err != nil || clean["flag"] != true {
			t.Errorf("flag=%q = %v, %v; ingin true", s, clean["flag"], err)
		}
	}
	if _, err := ValidateParams(reg, map[string]any{"flag": "mungkin"}); err == nil ||
		!strings.Contains(err.Error(), "boolean") {
		t.Errorf("flag=\"mungkin\": err = %v, ingin penolakan boolean", err)
	}
}

func TestValidateParamsRejectsWrongScalarTypes(t *testing.T) {
	// Param string biasa juga menolak nilai non-string dengan pesan yang
	// menyebut namanya -- jalur ini terpisah dari switch ParamHostlist.
	if _, err := ValidateParams(&registry.Tool{Name: "cov2_str", Kind: registry.KindUtility,
		Params: []registry.Param{{Name: "name", Type: registry.ParamString}},
	}, map[string]any{"name": 42}); err == nil || !strings.Contains(err.Error(), "harus string") {
		t.Errorf("param string = 42: err = %v, ingin penolakan tipe", err)
	}
	reg := &registry.Tool{
		Name: "cov2_types", Kind: registry.KindUtility,
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist},
			{Name: "urls", Type: registry.ParamURL},
			{Name: "sample", Type: registry.ParamFile},
		},
	}
	// Tipe non-string untuk hostlist/url/file harus ditolak dengan pesan
	// yang menyebut NAMANYA — model perlu tahu field mana yang salah,
	// bukan mendapat error generik.
	for _, tc := range []struct {
		field string
		want  string
	}{
		{"targets", "harus string hostlist"},
		{"urls", "harus string URL"},
		{"sample", "harus nama file lampiran atau att:<id>"},
	} {
		_, err := ValidateParams(reg, map[string]any{tc.field: 42})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s=42: err = %v, ingin %q", tc.field, err, tc.want)
		}
	}
	// URL yang valid harus diteruskan (dipangkas spasi) — jalur suksesnya
	// bukan hanya jalur errornya yang perlu tercakup.
	clean, err := ValidateParams(reg, map[string]any{
		"targets": "10.0.0.1", "urls": "  https://example.com/x  ", "sample": "att:a_01",
	})
	if err != nil {
		t.Fatalf("semua string valid ditolak: %v", err)
	}
	if clean["urls"] != "https://example.com/x" {
		t.Errorf("urls = %q, ingin URL tanpa spasi tepi", clean["urls"])
	}
}

func TestValidateParamsUnsupportedTypeIsRejected(t *testing.T) {
	// ParamType yang tidak dikenal di switch harus jadi error, bukan
	// diam-diam diteruskan mentah ke tool. Manifest ditulis manusia;
	// typo di situ harus gagal-fast.
	reg := &registry.Tool{
		Name: "cov2_bogus", Kind: registry.KindUtility,
		Params: []registry.Param{{Name: "x", Type: registry.ParamType("hostlst")}},
	}
	if _, err := ValidateParams(reg, map[string]any{"x": "10.0.0.1"}); err == nil ||
		!strings.Contains(err.Error(), "belum didukung") {
		t.Errorf("ParamType tak dikenal: err = %v, ingin penolakan", err)
	}
}

// ---- scope: propagasi error + attachment ----

func TestFinalizeTargetsPropagatesShapeErrors(t *testing.T) {
	g, _ := newBareGateway(t)
	// Jalur sukses juga wajib: setelah validasi, finalizeTargets menulis
	// balik []string URL ke params. Kalau hanya jalur error yang diuji,
	// penulisan balik ini bisa hilang tanpa test mana pun yang gagal.
	ok := &registry.Tool{Name: "cov2_ok", Kind: registry.KindUtility,
		Params: []registry.Param{{Name: "urls", Type: registry.ParamURL}}}
	clean := map[string]any{"urls": "https://a.example.com, https://b.example.com"}
	if err := g.finalizeTargets(context.Background(), ok, clean, nil); err != nil {
		t.Fatalf("URL valid ditolak: %v", err)
	}
	urls, isSlice := clean["urls"].([]string)
	if !isSlice || len(urls) != 2 || urls[0] != "https://a.example.com" {
		t.Errorf("urls = %#v, ingin dua URL sebagai []string", clean["urls"])
	}
	hostTool := &registry.Tool{
		Name: "cov2_hosts", Kind: registry.KindUtility, MaxTargets: 4,
		Params: []registry.Param{{Name: "targets", Type: registry.ParamHostlist}},
	}
	if err := g.finalizeTargets(context.Background(), hostTool,
		map[string]any{"targets": "not a host!!"}, nil); err == nil ||
		!strings.Contains(err.Error(), "entri tidak valid") {
		t.Errorf("hostlist rusak: err = %v, ingin penolakan entri", err)
	}
	urlTool := &registry.Tool{
		Name: "cov2_urls", Kind: registry.KindUtility,
		Params: []registry.Param{{Name: "urls", Type: registry.ParamURL}},
	}
	if err := g.finalizeTargets(context.Background(), urlTool,
		map[string]any{"urls": "ftp://example.com"}, nil); err == nil ||
		!strings.Contains(err.Error(), "tidak diizinkan") {
		t.Errorf("scheme ftp: err = %v, ingin penolakan scheme", err)
	}
	// Batas target juga ditegakkan di lapisan URL.
	if _, err := g.finalizeURLs(context.Background(),
		"https://a.example.com,https://b.example.com", 1); err == nil ||
		!strings.Contains(err.Error(), "melebihi batas") {
		t.Errorf("2 URL dengan max=1: err = %v, ingin penolakan batas", err)
	}
}

func TestExpandAttRefsUnreadableAndEmpty(t *testing.T) {
	g, _ := newBareGateway(t)
	ws := g.context.WorkspacePath

	missing := store.Attachment{ID: "a_gone", Filename: "gone.txt",
		Path: filepath.Join(ws, "gone.txt")}
	if _, err := g.expandAttRefs("att:a_gone", []store.Attachment{missing}); err == nil ||
		!strings.Contains(err.Error(), "baca attachment") {
		t.Errorf("attachment hilang: err = %v, ingin penolakan baca", err)
	}

	empty := filepath.Join(ws, "empty.txt")
	if err := os.WriteFile(empty, []byte("# hanya komentar\n\n   \n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	blank := store.Attachment{ID: "a_blank", Filename: "empty.txt", Path: empty}
	if _, err := g.expandAttRefs("att:a_blank", []store.Attachment{blank}); err == nil ||
		!strings.Contains(err.Error(), "tidak punya entri valid") {
		t.Errorf("attachment kosong: err = %v, ingin penolahan entri kosong", err)
	}
}

func TestResolveSampleRefRejectsUnreadableOversizeAndOutside(t *testing.T) {
	g, _ := newBareGateway(t)
	ws := g.context.WorkspacePath

	// (1) File hilang.
	gone := store.Attachment{ID: "a_gone", Filename: "gone.bin", Path: filepath.Join(ws, "gone.bin")}
	if _, err := g.resolveSampleRef("att:a_gone", []store.Attachment{gone}); err == nil ||
		!strings.Contains(err.Error(), "tidak bisa dibaca") {
		t.Errorf("sampel hilang: err = %v, ingin penolakan baca", err)
	}

	// (2) Di luar workspace. Workspace dikecilkan ke satu subfolder supaya
	// file "milik user" yang ada jelas berada di luarnya.
	sub := filepath.Join(ws, "inner")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	g.SetContext(ContextProvider{WorkspacePath: sub})
	outside := filepath.Join(ws, "outside.bin")
	if err := os.WriteFile(outside, []byte("MZ"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	att := store.Attachment{ID: "a_out", Filename: "outside.bin", Path: outside}
	if _, err := g.resolveSampleRef("att:a_out", []store.Attachment{att}); err == nil ||
		!strings.Contains(err.Error(), "di luar workspace") {
		t.Errorf("sampel luar workspace: err = %v, ingin penolakan path", err)
	}
	g.SetContext(ContextProvider{WorkspacePath: ws})

	// (3) Melebihi batas 256 MB. File SPARSE: Truncate hanya mengubah
	// panjang yang dilaporkan stat(), tidak menulis 256 MB ke disk — jadi
	// batas ini bisa diuji tanpa biaya yang tidak masuk akal.
	big := filepath.Join(ws, "big.bin")
	f, err := os.Create(big)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := f.Truncate(sampleMaxBytes + 1); err != nil {
		f.Close()
		t.Fatalf("truncate: %v", err)
	}
	f.Close()
	bigAtt := store.Attachment{ID: "a_big", Filename: "big.bin", Path: big}
	if _, err := g.resolveSampleRef("att:a_big", []store.Attachment{bigAtt}); err == nil ||
		!strings.Contains(err.Error(), "lebih besar dari batas") {
		t.Errorf("sampel 256MB+: err = %v, ingin penolakan ukuran", err)
	}
}

// ---- scope: chaining task: ----

func TestTaskRefChainingExpandsUsableHosts(t *testing.T) {
	g, db := newBareGateway(t)
	id := seedTask(t, db, "completed")
	if err := db.InsertResults(context.Background(), id, []store.ResultRow{
		{Seq: 1, Target: "10.0.0.2", State: "live"},
		{Seq: 2, Target: "10.0.0.1", State: "open"},
		{Seq: 3, Target: "10.0.0.3", State: "closed"},
	}); err != nil {
		t.Fatalf("InsertResults: %v", err)
	}
	// Hanya state live/open yang usable — 'closed' harus di luar.
	hosts, err := g.taskUsableHosts(context.Background(), id)
	if err != nil {
		t.Fatalf("taskUsableHosts: %v", err)
	}
	if len(hosts) != 2 || hosts[0] != "10.0.0.1" || hosts[1] != "10.0.0.2" {
		t.Fatalf("usable hosts = %v, ingin [10.0.0.1 10.0.0.2]", hosts)
	}

	// task: di dalam hostlist → daftar host (http:// tidak ikut, ini hostlist).
	expanded, err := g.expandTaskRefs(context.Background(), "task:"+id)
	if err != nil {
		t.Fatalf("expandTaskRefs: %v", err)
	}
	if expanded != "10.0.0.1,10.0.0.2" {
		t.Errorf("expandTaskRefs = %q, ingin \"10.0.0.1,10.0.0.2\"", expanded)
	}

	// task: di dalam daftar URL → tiap host jadi http://host.
	urls, err := g.finalizeURLs(context.Background(), "task:"+id, 0)
	if err != nil {
		t.Fatalf("finalizeURLs: %v", err)
	}
	if len(urls) != 2 || urls[0] != "http://10.0.0.1" || urls[1] != "http://10.0.0.2" {
		t.Errorf("finalizeURLs = %v, ingin [http://10.0.0.1 http://10.0.0.2]", urls)
	}
}

func TestTaskRefRejectsUnfinishedAndEmptyTasks(t *testing.T) {
	g, db := newBareGateway(t)

	// Task yang belum terminal TIDAK boleh dirujuk: hasilnya bisa berubah,
	// jadi apa yang masuk ke scan berikutnya tidak bisa dijamin.
	running := seedTask(t, db, "running")
	if _, err := g.taskUsableHosts(context.Background(), running); err == nil ||
		!strings.Contains(err.Error(), "hanya task selesai") {
		t.Errorf("task running: err = %v, ingin penolakan task belum selesai", err)
	}
	if _, err := g.finalizeURLs(context.Background(), "task:"+running, 0); err == nil {
		t.Error("finalizeURLs harus menolak merujuk task berjalan")
	}

	// Task selesai tapi tanpa target live/open.
	empty := seedTask(t, db, "completed_with_errors")
	if _, err := g.expandTaskRefs(context.Background(), "task:"+empty); err == nil ||
		!strings.Contains(err.Error(), "tidak punya target chainable") {
		t.Errorf("task tanpa hasil usable: err = %v, ingin penolakan", err)
	}
}

func TestTaskRefExpansionRejectsUnusableTarget(t *testing.T) {
	g, db := newBareGateway(t)
	id := seedTask(t, db, "completed")
	// Target di tabel hasil tidak divalidasi saat ditulis, jadi isinya
	// bisa apa saja. Kalau host itu tidak bisa jadi URL, chaining harus
	// gagal dengan suara keras -- bukan diam-diam melewati target itu dan
	// menghasilkan daftar URL yang lebih pendek dari hasil task.
	if err := db.InsertResults(context.Background(), id, []store.ResultRow{
		{Seq: 1, Target: "ada spasi", State: "live"},
	}); err != nil {
		t.Fatalf("InsertResults: %v", err)
	}
	if _, err := g.finalizeURLs(context.Background(), "task:"+id, 0); err == nil {
		t.Error("target yang tidak bisa jadi URL harus menolak chaining")
	}
}

// TestTaskUsableHostsReportsDBFailure menguji jalur DB mati yang bisa
// dicapai tanpa seam: GetTask lebih dulu, jadi kegagalan menutup di
// situ. Jalur QueryContext (scope.go) tidak bisa dicapai begini --
// GetTask memakai ctx yang sama dan gagal lebih dulu. Menutup gap itu
// butuh seam pada *sql.DB yang belum ada.
func TestTaskUsableHostsReportsDBFailure(t *testing.T) {
	g, db := newBareGateway(t)
	id := seedTask(t, db, "completed")
	if err := db.Close(); err != nil {
		t.Fatalf("db.Close: %v", err)
	}
	if _, err := g.taskUsableHosts(context.Background(), id); err == nil {
		t.Error("DB tertutup: taskUsableHosts harus error")
	}
}

// ---- gateway: utility menerima attachment + ukuran DB ----

func TestUtilityReceivesAttachmentsAndDBSize(t *testing.T) {
	registerCov2Tools()
	g, _ := newBareGateway(t)
	g.SetContext(ContextProvider{
		WorkspacePath: g.context.WorkspacePath,
		DBSizeBytes:   func() int64 { return 4242 },
	})
	att := store.Attachment{ID: "a_01", Filename: "hosts.txt", Path: "/ws/hosts.txt", LineCount: 7}
	res := g.Execute(context.Background(), "cov2_capture", map[string]any{}, "conv-x", []store.Attachment{att})
	if res.Status != "ok" {
		t.Fatalf("res = %+v, ingin ok", res)
	}
	in := takeCov2Input()
	if len(in.Attachments) != 1 || in.Attachments[0].ID != "a_01" || in.Attachments[0].Entries != 7 {
		t.Errorf("attachments = %+v, ingin 1 lampiran a_01 dengan 7 baris", in.Attachments)
	}
	if in.Extra["db_size_bytes"] != int64(4242) {
		t.Errorf("db_size_bytes = %v, ingin 4242 dari ContextProvider", in.Extra["db_size_bytes"])
	}
	// convID non-kosong → results ikut terisi.
	if _, ok := in.Extra["results"].([]registry.ConversationResults); !ok {
		t.Errorf("results = %T, ingin []registry.ConversationResults", in.Extra["results"])
	}
}

func TestConversationResultsCarryArtifactsAndCounters(t *testing.T) {
	registerCov2Tools()
	g, db := newBareGateway(t)
	conv, err := g.db.CreateConversation(context.Background(), "cr", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	// SetConversationID tidak diekspos sebagai method terpisah, jadi task-nya
	// disemai langsung dengan conversation_id terisi.
	convID := conv.ID
	if err := db.CreateTask(context.Background(), store.Task{
		ID: "t_cov_conv", Tool: "cov2_capture", ToolVersion: "1.0.0",
		Status: "completed", Params: "{}", Workdir: t.TempDir(), CreatedAt: 1,
		ConversationID: &convID,
	}); err != nil {
		t.Fatalf("CreateTask(conv): %v", err)
	}
	if err := db.InsertArtifact(context.Background(), store.Artifact{
		ID: "a_1", TaskID: "t_cov_conv", Name: "laporan.html", Path: "/ws/laporan.html",
		Kind: "report", SizeBytes: 2048, Entries: 3, CreatedAt: 1,
	}); err != nil {
		t.Fatalf("InsertArtifact: %v", err)
	}
	if err := db.UpsertCounters(context.Background(), "t_cov_conv", map[string]int64{"http": 12}); err != nil {
		t.Fatalf("UpsertCounters: %v", err)
	}
	res := g.conversationResults(conv.ID)
	if len(res) != 1 {
		t.Fatalf("results = %d, ingin 1", len(res))
	}
	if len(res[0].Artifacts) != 1 || res[0].Artifacts[0].Name != "laporan.html" ||
		res[0].Artifacts[0].Entries != 3 || res[0].Artifacts[0].SizeBytes != 2048 {
		t.Errorf("artifacts = %+v, ingin satu artifact lengkap", res[0].Artifacts)
	}
	if res[0].Counters["http"] != 12 {
		t.Errorf("counters = %v, ingin http=12", res[0].Counters)
	}
	if res[0].Category != "test" {
		t.Errorf("category = %q, ingin \"test\" dari manifest", res[0].Category)
	}
}

// ---- gateway: agent op tanpa runtime ----

func TestExecuteAgentOpWithoutRuntimeRejects(t *testing.T) {
	// Execute menahan operasi multi-agent lebih awal, jadi jalur penolakan
	// di executeAgentOp sendiri baru tersentuh kalau dipanggil langsung.
	// Dua-duanya harus menjawab hal yang sama.
	g, _ := newBareGateway(t)
	res := g.executeAgentOp(context.Background(), "agent_spawn", map[string]any{"objective": "x"}, "")
	if res.Status != "rejected" || !strings.Contains(res.Error, "runtime tidak aktif") {
		t.Errorf("executeAgentOp = %+v, ingin penolakan runtime tidak aktif", res)
	}
	outer := g.Execute(context.Background(), "agent_spawn", map[string]any{"objective": "x"}, "", nil)
	if outer.Error != res.Error {
		t.Errorf("Execute = %q, executeAgentOp = %q — jawaban harus sama", outer.Error, res.Error)
	}
}

// ---- gateway: DB mati ----

func TestDeadDBIsReportedNotSwallowed(t *testing.T) {
	registerDiscoverHosts()
	registerCov2Tools()
	g := newDeadDBGateway(t)

	// Submit gagal → status error dengan isi pesan, bukan task ID kosong
	// yang membuat UI mengira scan sedang berjalan.
	res := g.Execute(context.Background(), "discover_hosts",
		map[string]any{"targets": "127.0.0.1"}, "conv", nil)
	if res.Status != "error" || !strings.Contains(res.Error, "gagal membuat task") {
		t.Errorf("scanner dengan DB mati = %+v, ingin error submit", res)
	}

	// Jalur gated: SubmitPending gagal → error, TIDAK pending_confirmation
	// (yang berarti user disuruh menyetujui task yang tidak pernah ada).
	pend := g.Execute(context.Background(), "cov2_high", map[string]any{}, "conv", nil)
	if pend.Status != "error" || !strings.Contains(pend.Error, "gagal membuat task tertunda") {
		t.Errorf("tool high dengan DB mati = %+v, ingin error submit pending", pend)
	}

	// Kegagalan settings harus jatuh ke default yang AMAN: native-first
	// tetap aktif (override tidak terbukti menyalakan).
	if g.nativeBypassEnabled(context.Background()) {
		t.Error("DB mati harus berarti override native-bypass TIDAK aktif")
	}

	if got := g.conversationResults("conv"); got != nil {
		t.Errorf("conversationResults dengan DB mati = %v, ingin nil", got)
	}

	if _, _, err := g.TaskSummary(context.Background(), "t_apa_saja"); err == nil {
		t.Error("TaskSummary dengan DB mati harus error, bukan summary kosong")
	}
}

func TestAuditWriteFailureDoesNotStopExecution(t *testing.T) {
	registerCov2Tools()
	g := newDeadDBGateway(t)
	// Prinsip M-2: audit gagal tidak boleh mematikan jalur eksekusi. Utility
	// tidak menyentuh DB sama sekali, jadi harus tetap sukses meski audit
	// dan DB di belakanginya mati.
	res := g.Execute(context.Background(), "cov2_capture", map[string]any{}, "conv", nil)
	if res.Status != "ok" {
		t.Errorf("utility dengan audit mati = %+v, ingin ok — audit tidak boleh memblokir", res)
	}
}

func TestTaskSummaryHonoursContextCancellation(t *testing.T) {
	g, db := newBareGateway(t)
	id := seedTask(t, db, "queued")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Cancel DIJADWALKAN, bukan langsung: TaskSummary membaca task lebih
	// dulu, dan GetTask dengan ctx yang sudah batal akan gagal duluan --
	// keluar di jalur error yang lain, bukan di select. 50ms masih aman
	// di dalam jendela poll 200ms pertama.
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	start := time.Now()
	_, _, err := g.TaskSummary(ctx, id)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, ingin context.Canceled", err)
	}
	// Yang dibuktikan di sini: loop-nya menghormati pembatalan. Tanpa
	// select ctx.Done() di dalam polling, TaskSummary tidak akan pernah
	// kembali untuk task queued dan test ini menggantung sampai timeout.
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("TaskSummary tidak kembali setelah ctx batal (%v)", d)
	}
}
