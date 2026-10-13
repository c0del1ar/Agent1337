package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// Test ini mengunci invarian yang dilanggar oleh iterasi map Go: urutan
// iterasi map diacak setiap run, jadi loop atas map yang (a) memakai kuota
// bersama, (b) memotong hasilnya, atau (c) menapis output yang dilihat
// user akan menghasilkan output berbeda untuk input yang sama persis.
// Bug yang sama sudah merusak web_vuln_probe (lihat mc_test.go).

// recordEmitter menyimpan urutan emisi supaya urutan bisa diuji.
type recordEmitter struct {
	counters []string
	rows     []registry.Row
}

func (e *recordEmitter) Log(level, msg string)      {}
func (e *recordEmitter) Progress(done, total int64) {}
func (e *recordEmitter) Row(r registry.Row)         { e.rows = append(e.rows, r) }
func (e *recordEmitter) Counter(key string, delta int64) {
	e.counters = append(e.counters, key)
}

// ---------------------------------------------------------------- yara_lite

// TestYaraConditionMetCountsDistinctStrings mengunci bahwa "N of them"
// menghitung ID string yang BERBEDA, bukan jumlah kemunculan. Dengan
// len(hits), satu string yang cocok 40 kali memenuhi "2 of them" padahal
// string kedua tidak pernah cocok (false positive), dan "all of them"
// nyaris mustahil terpenuhi karena satu string saja sudah melewati
// len(strs).
func TestYaraConditionMetCountsDistinctStrings(t *testing.T) {
	strs := map[string]yaraPattern{"a": {}, "b": {}, "c": {}}

	repeated := []string{"$a @ 0x1", "$a @ 0x2", "$a @ 0x3", "$a @ 0x4", "$a @ 0x5"}
	cases := []struct {
		name string
		cond string
		hits []string
		want bool
	}{
		// 5 kemunculan $a saja — hanya SATU id yang cocok.
		{"repeat does not satisfy 2 of them", "2 of them", repeated, false},
		{"repeat does not satisfy all of them", "all of them", repeated, false},
		{"repeat satisfies 1 of them", "1 of them", repeated, true},
		// 5 kemunculan $a + 1 kemunculan $b — dua id berbeda.
		{"two ids satisfy 2 of them", "2 of them",
			[]string{"$a @ 0x1", "$a @ 0x2", "$a @ 0x3", "$a @ 0x4", "$a @ 0x5", "$b @ 0x9"}, true},
		{"two ids still miss all of them (3 strings)", "all of them",
			[]string{"$a @ 0x1", "$a @ 0x2", "$b @ 0x9"}, false},
		{"all three ids satisfy all of them", "all of them",
			[]string{"$a @ 0x1", "$a @ 0x2", "$b @ 0x9", "$c @ 0xf"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := yaraConditionMet(tc.cond, strs, tc.hits); got != tc.want {
				t.Errorf("yaraConditionMet(%q, %d hits) = %v, ingin %v",
					tc.cond, len(tc.hits), got, tc.want)
			}
		})
	}
}

// TestYaraLiteCapIsPerStringRegression adalah bukti end-to-end untuk bug
// kuota: dengan batas 32 yang dipakai bersama per rule, $a yang cocok 100
// kali menghabiskan kuota dan $b tidak pernah muncul di evidence —
// sekalian membuat kondisi "all of them" gagal. Jalankan berkali-kali:
// dengan map, hasilnya berpindah antara run.
func TestYaraLiteCapIsPerStringRegression(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "sample.bin")
	body := strings.Repeat("AAAA", 100) + "NEEDLE"
	if err := os.WriteFile(sample, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	rules := `rule cap_regression {
  strings:
    $a = "AAAA"
    $b = "NEEDLE"
  condition:
    all of them
}`
	for run := 0; run < 12; run++ {
		wd := t.TempDir()
		out, err := runYaraLite(testCtx(), registry.Input{
			Params:  map[string]any{"sample": sample, "rules": rules},
			Workdir: wd,
		}, nopEmitter{})
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if out.Summary.Counters["matches"] != 1 {
			t.Fatalf("run %d: matches = %d, ingin 1 (kondisi \"all of them\" harus terpenuhi)",
				run, out.Summary.Counters["matches"])
		}
		raw, err := os.ReadFile(filepath.Join(wd, "yara.json"))
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		var doc struct {
			Matches []yaraMatch `json:"matches"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("run %d: yara.json: %v", run, err)
		}
		if len(doc.Matches) != 1 {
			t.Fatalf("run %d: yara.json matches = %d, ingin 1", run, len(doc.Matches))
		}
		var sawB, sawA bool
		for _, h := range doc.Matches[0].Hits {
			if strings.HasPrefix(h, "$b ") {
				sawB = true
			}
			if strings.HasPrefix(h, "$a ") {
				sawA = true
			}
		}
		if !sawA || !sawB {
			t.Fatalf("run %d: hits = %v, ingin memuat $a dan $b — $b hilang saat $a menghabiskan kuota",
				run, doc.Matches[0].Hits)
		}
		if len(doc.Matches[0].Hits) != yaraMaxHitsPerString+1 {
			t.Fatalf("run %d: jumlah hits = %d, ingin %d ($a) + 1 ($b)",
				run, len(doc.Matches[0].Hits), yaraMaxHitsPerString)
		}
	}
}

// TestYaraLiteDeterministicAcrossRun menjalankan tool yang sama pada sampel
// yang sama beberapa kali dan meminta byte yara.json identik.
func TestYaraLiteDeterministicAcrossRuns(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "sample.bin")
	// Gabungan beberapa rule embedded supaya beberapa string id ikut bermain.
	body := strings.Repeat("powershell", 3) + "sekurlsa::logonpasswords" +
		"cmd.exe /c whoami" + strings.Repeat("cmd.exe", 40)
	if err := os.WriteFile(sample, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	first := ""
	for run := 0; run < 12; run++ {
		wd := t.TempDir()
		if _, err := runYaraLite(testCtx(), registry.Input{
			Params:  map[string]any{"sample": sample},
			Workdir: wd,
		}, nopEmitter{}); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		raw, err := os.ReadFile(filepath.Join(wd, "yara.json"))
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if run == 0 {
			first = string(raw)
			continue
		}
		if string(raw) != first {
			t.Fatalf("run %d: yara.json berbeda dari run 0\nrun 0: %s\nrun %d: %s",
				run, first, run, string(raw))
		}
	}
}

// ------------------------------------------------------------- pcap_summary

// TestTopNBreaksValueTies mengunci tie-break topN. Tanpa tie-break, entri
// dengan nilai sama diurutkan acak dan pemotongan ke n mengambil yang
// berbeda tiap run — angka utama pcap_summary jadi tidak reproducible.
func TestTopNBreaksValueTies(t *testing.T) {
	// Semua nilai SERAGAM: tanpa tie-break, urutan sepenuhnya acak.
	m := map[string]int64{"a": 5, "b": 5, "c": 5, "d": 5, "e": 5, "f": 5, "g": 5}
	want := ""
	for run := 0; run < 20; run++ {
		got := topN(m, 3)
		s := ""
		for _, kv := range got {
			s += kv.K + "=" + strconv.FormatInt(kv.V, 10) + ";"
		}
		if run == 0 {
			want = s
			if len(got) != 3 {
				t.Fatalf("topN(_, 3) = %d entri, ingin 3", len(got))
			}
			continue
		}
		if s != want {
			t.Fatalf("run %d: topN = %s, ingin %s (tie-break pada nilai harus ditambah)", run, s, want)
		}
	}
	// Tie-break harus benar-benar mengurutkan: 5 == 5 == 5 → a, b, c.
	if want != "a=5;b=5;c=5;" {
		t.Errorf("topN pada semua nilai sama = %q, ingin %q", want, "a=5;b=5;c=5;")
	}
	// Nilai berbeda tetap domina tie-break.
	if got := topN(map[string]int64{"a": 1, "b": 9, "c": 5}, 2); len(got) != 2 ||
		got[0].K != "b" || got[1].K != "c" {
		t.Errorf("topN nilai berbeda = %v, ingin [b c]", got)
	}
}

// --------------------------------------------------------------- log_analyze

// TestSortFindingsIsTotalOrder mengunci bahwa sortFindings tidak hanya
// mengurutkan menurut bobot kind. Urutan masuknya finding berasal dari
// iterasi map, jadi SliceStable saja mempertahankan urutan acak itu.
func TestSortFindingsIsTotalOrder(t *testing.T) {
	build := func(order []string) []logFinding {
		bySubject := map[string]logFinding{
			"10.0.0.3":    {Kind: "bruteforce", Subject: "10.0.0.3", Count: 5},
			"10.0.0.1":    {Kind: "bruteforce", Subject: "10.0.0.1", Count: 9},
			"10.0.0.2":    {Kind: "bruteforce", Subject: "10.0.0.2", Count: 5},
			"10.0.0.9":    {Kind: "user_enumeration", Subject: "10.0.0.9", Count: 12},
			"/etc/shadow": {Kind: "sensitive_path", Subject: "/etc/shadow", Count: 4},
		}
		out := make([]logFinding, 0, len(order))
		for _, s := range order {
			out = append(out, bySubject[s])
		}
		return out
	}
	want := ""
	// Beberapa urutan masuk berbeda (meniru apa yang bisa dilakukan iterasi map).
	for _, order := range [][]string{
		{"10.0.0.3", "10.0.0.1", "10.0.0.2", "10.0.0.9", "/etc/shadow"},
		{"10.0.0.2", "10.0.0.9", "10.0.0.1", "/etc/shadow", "10.0.0.3"},
		{"/etc/shadow", "10.0.0.1", "10.0.0.3", "10.0.0.9", "10.0.0.2"},
	} {
		fs := build(order)
		sortFindings(fs)
		s := ""
		for _, f := range fs {
			s += f.Kind + "/" + f.Subject + ";"
		}
		if want == "" {
			want = s
			continue
		}
		if s != want {
			t.Errorf("urutan masuk %v menghasilkan %s, ingin %s", order, s, want)
		}
	}
	// Bobot kind tetap dominan: bruteforce_success < bruteforce < enum < path.
	wantOrder := "bruteforce/10.0.0.1;bruteforce/10.0.0.2;bruteforce/10.0.0.3;" +
		"user_enumeration/10.0.0.9;sensitive_path//etc/shadow;"
	if want != wantOrder {
		t.Errorf("sortFindings = %q, ingin %q", want, wantOrder)
	}
}

// TestTimelineSpikesBreaksCountTies mengunci tie-break ts pada
// timelineSpikes: sort.Slice tidak stabil dan hasil dipotong ke 5, jadi
// spike dengan count sama akan terpilih bergantian tiap run.
func TestTimelineSpikesBreaksCountTies(t *testing.T) {
	tl := map[string]int{}
	// 12 menit supaya median > 0 dan ambang spike aktif.
	for i := 0; i < 12; i++ {
		tl[minuteKey(i)] = 1
	}
	// 7 menit dengan count SAMA — semuanya di atas ambang, dan hanya 5
	// yang boleh lolos. Tanpa tie-break, lima yang terpilih acak.
	for i := 20; i < 27; i++ {
		tl[minuteKey(i)] = 40
	}
	want := ""
	for run := 0; run < 20; run++ {
		sp := timelineSpikes(tl)
		s := ""
		for _, x := range sp {
			s += x.ts + ":" + strconv.Itoa(x.count) + ";"
		}
		if run == 0 {
			want = s
			if len(sp) != 5 {
				t.Fatalf("timelineSpikes = %d spike, ingin 5 (dipotong dari 7)", len(sp))
			}
			continue
		}
		if s != want {
			t.Fatalf("run %d: timelineSpikes = %s, ingin %s", run, s, want)
		}
	}
	// Tie-break ts: lima_ts terkecil di antara yang count-nya sama.
	wantOrder := ""
	for i := 20; i < 25; i++ {
		wantOrder += minuteKey(i) + ":40;"
	}
	if want != wantOrder {
		t.Errorf("timelineSpikes pada count seragam = %q, ingin %q", want, wantOrder)
	}
}

func minuteKey(i int) string {
	return "10-03 14:" + pad2(i) + ":00"
}

func pad2(i int) string {
	if i < 10 {
		return "0" + strconv.Itoa(i)
	}
	return strconv.Itoa(i)
}

// --------------------------------------------------------------- pe_analyze

// TestDecodeFlagsDeterministic mengunci urutan flag pada pe.json: `names`
// map, jadi tanpa pengurutan mask daftar flag berubah tiap run.
func TestDecodeFlagsDeterministic(t *testing.T) {
	names := map[uint16]string{0x0020: "HIGH_ENTROPY_VA", 0x0040: "DLL", 0x2000: "DLL"}
	delete(names, 0x2000)
	names[0x2000] = "NX_COMPAT"
	names[0x0100] = "32BIT_MACHINE"
	names[0x0004] = "LINE_NUMS_STRIPPED"
	all := uint16(0x0020 | 0x0100 | 0x2000 | 0x0004)

	want := ""
	for run := 0; run < 20; run++ {
		got := decodeFlags(all, names)
		s := strings.Join(got, ",")
		if run == 0 {
			want = s
			if len(got) != 4 {
				t.Fatalf("decodeFlags = %v, ingin 4 flag", got)
			}
			continue
		}
		if s != want {
			t.Fatalf("run %d: decodeFlags = %s, ingin %s", run, s, want)
		}
	}
	// Urutan mengikuti nilai mask menaik.
	wantOrder := "LINE_NUMS_STRIPPED,HIGH_ENTROPY_VA,32BIT_MACHINE,NX_COMPAT"
	if want != wantOrder {
		t.Errorf("decodeFlags = %q, ingin %q", want, wantOrder)
	}
	if got := decodeFlags(0, names); got != nil {
		t.Errorf("decodeFlags(0) = %v, ingin nil", got)
	}
}

// ----------------------------------------------------------- password_audit

// TestAuditAlgosSorted mengunci urutan algo. Password yang sama yang
// tersimpan sebagai md5 DAN sha256 menghasilkan dua entri hits; tanpa
// pengurutan, urutannya berganti tiap run.
func TestAuditAlgosSorted(t *testing.T) {
	sets := map[string]map[string]bool{
		"sha256": {}, "md5": {}, "sha1": {},
	}
	want := ""
	for run := 0; run < 20; run++ {
		got := auditAlgos(sets)
		s := strings.Join(got, ",")
		if run == 0 {
			want = s
			continue
		}
		if s != want {
			t.Fatalf("run %d: auditAlgos = %s, ingin %s", run, s, want)
		}
	}
	if want != "md5,sha1,sha256" {
		t.Errorf("auditAlgos = %q, ingin %q", want, "md5,sha1,sha256")
	}
	if got := auditAlgos(nil); len(got) != 0 {
		t.Errorf("auditAlgos(nil) = %v, ingin kosong", got)
	}
}

// ---------------------------------------------------------------- hardening

// TestHardeningCounterOrderIsFixed mengunci urutan baris counter pada
// hardening_linux / hardening_windows: `counts` map, jadi `for k := range
// counts` mengacak urutan emisi tiap run.
func TestHardeningCounterOrderIsFixed(t *testing.T) {
	want := []string{"pass", "fail", "warn", "skip"}
	if len(hardeningCounterOrder) != len(want) {
		t.Fatalf("hardeningCounterOrder = %v, ingin %v", hardeningCounterOrder, want)
	}
	for i, k := range want {
		if hardeningCounterOrder[i] != k {
			t.Fatalf("hardeningCounterOrder[%d] = %q, ingin %q", i, hardeningCounterOrder[i], k)
		}
	}
	if got := hardeningCounts(); len(got) != len(want) {
		t.Errorf("hardeningCounts() punya %d key, ingin %d", len(got), len(want))
	}

	// runHardeningLinux menolak host non-Linux (guard runtime) — di macOS/
	// Windows invarian urutan counter tetap dikunci lewat bagian di atas,
	// tapi eksekusi penuh hanya bermakna di Linux.
	if runtime.GOOS != "linux" {
		t.Skip("runHardeningLinux butuh host Linux")
	}

	ev := &recordEmitter{}
	out, err := runHardeningLinux(testCtx(), registry.Input{}, ev)
	if err != nil {
		t.Fatalf("runHardeningLinux: %v", err)
	}
	if len(ev.counters) != len(want) {
		t.Fatalf("counter emit %d baris (%v), ingin %d dalam urutan %v",
			len(ev.counters), ev.counters, len(want), want)
	}
	for i, k := range want {
		if ev.counters[i] != k {
			t.Fatalf("counter[%d] = %q, ingin %q (urutan full: %v)", i, ev.counters[i], k, ev.counters)
		}
	}
	if len(out.Summary.Counters) != len(want) {
		t.Errorf("Summary.Counters = %v, ingin %d key", out.Summary.Counters, len(want))
	}
}
