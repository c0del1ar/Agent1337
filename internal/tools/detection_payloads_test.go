package tools

// Test detection_payloads (Q4d): validasi rule embedded terhadap fixture
// inert. Fokus kontrak:
//  1. SEMUA rule menangkap fixture sendiri — gagal = regresi konten deteksi;
//  2. sampel kontrol bersih tidak salah-cocok (false positive);
//  3. fixture & rule set sinkron DUA ARAH (fixture yatim ikut ketahuan);
//  4. determinisme (JSON + baris + file sampel identik antar run);
//  5. counter lewat emitter (kontrak taskmgr.finalize);
//  6. jalur fail nyata (fixture hilang → rules_failed + sampel GAGAL).

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func detRun(t *testing.T, workdir string, params map[string]any, em registry.Emitter) registry.Output {
	t.Helper()
	if em == nil {
		em = nopEmitter{}
	}
	out, err := DetectionPayloads().Run(testCtx(), registry.Input{
		Params: params, Workdir: workdir,
	}, em)
	if err != nil {
		t.Fatalf("run detection_payloads: %v", err)
	}
	return out
}

func TestDetectionPayloadsAllRulesPass(t *testing.T) {
	em := &collectEmitter{}
	out := detRun(t, t.TempDir(), map[string]any{}, em)
	c := out.Summary.Counters
	if c["rules_failed"] != 0 {
		t.Fatalf("rules_failed = %d, ingin 0 — rule tidak menangkap fixture sendiri: %v",
			c["rules_failed"], out.Summary.Samples)
	}
	want := int64(len(sigmaRules) + len(embeddedYaraRules))
	if c["rules_passed"] != want {
		t.Errorf("rules_passed = %d, ingin %d", c["rules_passed"], want)
	}
	if c["control_matches"] != 0 {
		t.Errorf("control_matches = %d, ingin 0 (false positive pada trafik bersih)", c["control_matches"])
	}
	// Semua baris hasil harus pass pada run default.
	for _, r := range em.rows {
		if r.State != "pass" {
			t.Errorf("baris %s state %q, ingin pass", r.Target, r.State)
		}
	}
	// Artifact: direktori corpus + JSON.
	var haveSamples, haveJSON bool
	for _, a := range out.Artifacts {
		if a.Name == "samples/" {
			haveSamples = true
			if a.Entries != int64(len(sigmaRules)+len(embeddedYaraRules)+1) {
				t.Errorf("samples/ entries = %d, ingin %d", a.Entries, len(sigmaRules)+len(embeddedYaraRules)+1)
			}
		}
		if a.Name == "detection_payloads.json" {
			haveJSON = true
		}
	}
	if !haveSamples || !haveJSON {
		t.Errorf("artifact tidak lengkap: %v", out.Artifacts)
	}
}

func TestDetectionPayloadsEngineFilter(t *testing.T) {
	dirYara := t.TempDir()
	out := detRun(t, dirYara, map[string]any{"engine": "yara"}, nil)
	if out.Summary.Counters["rules_total"] != int64(len(embeddedYaraRules)) {
		t.Errorf("engine=yara rules_total = %d, ingin %d",
			out.Summary.Counters["rules_total"], len(embeddedYaraRules))
	}
	if _, err := os.Stat(filepath.Join(dirYara, "samples", "sigma")); !os.IsNotExist(err) {
		t.Error("engine=yara tidak boleh menulis fixture sigma")
	}
	if _, err := os.Stat(filepath.Join(dirYara, "samples", "yara", "eicar_test_file.txt")); err != nil {
		t.Errorf("fixture yara tidak ditulis: %v", err)
	}

	out = detRun(t, t.TempDir(), map[string]any{"engine": "sigma"}, nil)
	if out.Summary.Counters["rules_total"] != int64(len(sigmaRules)) {
		t.Errorf("engine=sigma rules_total = %d, ingin %d",
			out.Summary.Counters["rules_total"], len(sigmaRules))
	}
}

func TestDetectionPayloadsInvalidEngineRejected(t *testing.T) {
	_, err := DetectionPayloads().Run(testCtx(), registry.Input{
		Params: map[string]any{"engine": "bogus"}, Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil {
		t.Fatal("engine tidak dikenal harus ditolak")
	}
}

// Fixture dan rule set harus sinkron dua arah: rule tanpa fixture =
// tak teruji (tool melaporkan fail, test ini menangkap lebih awal);
// fixture tanpa rule = yatim (sisa rule yang dihapus/di-rename).
func TestDetectionPayloadsFixtureCoverage(t *testing.T) {
	ruleIDs := make([]string, 0, len(sigmaRules))
	for _, r := range sigmaRules {
		ruleIDs = append(ruleIDs, r.ID)
	}
	fixtureIDs := make([]string, 0, len(detSigmaFixtures))
	for id := range detSigmaFixtures {
		fixtureIDs = append(fixtureIDs, id)
	}
	sort.Strings(ruleIDs)
	sort.Strings(fixtureIDs)
	if !reflect.DeepEqual(ruleIDs, fixtureIDs) {
		t.Errorf("ID rule %v != kunci fixture %v (fixture yatim / rule tak teruji)", ruleIDs, fixtureIDs)
	}

	yaraNames := make([]string, 0, len(embeddedYaraRules))
	for _, r := range embeddedYaraRules {
		yaraNames = append(yaraNames, r.Name)
	}
	fixtureNames := make([]string, 0, len(detYaraFixtures))
	for n := range detYaraFixtures {
		fixtureNames = append(fixtureNames, n)
	}
	sort.Strings(yaraNames)
	sort.Strings(fixtureNames)
	if !reflect.DeepEqual(yaraNames, fixtureNames) {
		t.Errorf("nama rule yara %v != kunci fixture %v", yaraNames, fixtureNames)
	}
}

func TestDetectionPayloadsDeterministic(t *testing.T) {
	dir1, dir2 := t.TempDir(), t.TempDir()
	em1, em2 := &collectEmitter{}, &collectEmitter{}
	detRun(t, dir1, map[string]any{}, em1)
	detRun(t, dir2, map[string]any{}, em2)

	b1, err := os.ReadFile(filepath.Join(dir1, "detection_payloads.json"))
	if err != nil {
		t.Fatalf("baca json run-1: %v", err)
	}
	b2, err := os.ReadFile(filepath.Join(dir2, "detection_payloads.json"))
	if err != nil {
		t.Fatalf("baca json run-2: %v", err)
	}
	if !bytes.Equal(b1, b2) {
		t.Error("detection_payloads.json berbeda antar run")
	}
	if !reflect.DeepEqual(em1.rows, em2.rows) {
		t.Error("baris hasil berbeda antar run (urutan/isi)")
	}
	for _, rel := range []string{
		"samples/sigma/SIGMA-001.log",
		"samples/sigma/control_clean.log",
		"samples/yara/eicar_test_file.txt",
	} {
		a, err := os.ReadFile(filepath.Join(dir1, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("baca %s run-1: %v", rel, err)
		}
		b, err := os.ReadFile(filepath.Join(dir2, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("baca %s run-2: %v", rel, err)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("%s berbeda antar run", rel)
		}
	}
}

// Kontrak counter: finalize menimpa Summary.Counters dengan snapshot
// emitter, jadi setiap counter wajib juga lewat ev.Counter.
func TestDetectionPayloadsCountersViaEmitter(t *testing.T) {
	em := &collectEmitter{}
	detRun(t, t.TempDir(), map[string]any{}, em)
	for _, k := range []string{"rules_total", "rules_passed", "rules_failed", "control_matches", "samples_written", "sample_bytes"} {
		if _, ok := em.counter[k]; !ok {
			t.Errorf("counter %q tidak dilaporkan lewat emitter", k)
		}
	}
}

// Jalur fail nyata: hapus satu fixture → tool melaporkan fail + sampel GAGAL
// menyebut rule-nya (bukan panic / bukan lewat diam-diam).
func TestDetectionPayloadsMissingFixtureFails(t *testing.T) {
	const id = "SIGMA-003"
	saved := detSigmaFixtures[id]
	delete(detSigmaFixtures, id)
	defer func() { detSigmaFixtures[id] = saved }()

	out := detRun(t, t.TempDir(), map[string]any{}, nil)
	if out.Summary.Counters["rules_failed"] != 1 {
		t.Fatalf("rules_failed = %d, ingin 1", out.Summary.Counters["rules_failed"])
	}
	found := false
	for _, s := range out.Summary.Samples {
		if strings.Contains(s, "GAGAL") && strings.Contains(s, id) {
			found = true
		}
	}
	if !found {
		t.Errorf("sampel tidak menyebut %s gagal: %v", id, out.Summary.Samples)
	}
}

// Invarian manifest: generator murni — tanpa input eksternal, medium risk
// (konten inert, tanpa jaringan/eksekusi; preseden hardening_web).
func TestDetectionPayloadsManifest(t *testing.T) {
	tool := DetectionPayloads()
	if tool.InputKind != registry.InputNone {
		t.Errorf("InputKind = %q, ingin none (generator murni)", tool.InputKind)
	}
	if tool.RiskLevel != registry.RiskMedium {
		t.Errorf("RiskLevel = %q, ingin medium", tool.RiskLevel)
	}
	if tool.Category != "hardening" {
		t.Errorf("Category = %q, ingin hardening", tool.Category)
	}
	if tool.MaxTargets != 0 {
		t.Errorf("MaxTargets = %d, ingin 0 (tanpa target)", tool.MaxTargets)
	}
}
