package tools

// template_scan (ticket #69): fixture fake nuclei — JSONL match, baris
// matcher-status false, baris rusak, filter severity, dedupe temuan,
// dan Notes omitted. Tidak ada nuclei sungguhan di test.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/vrt"
)

// matchLine JSON fixture: SQL injection match dengan proof curl.
const nucleiMatchLine = `{"host":"example.com","url":"http://example.com/login","template-id":"sqli-login","info":{"name":"SQL Injection","severity":"high","tags":["sql-injection","sqli"]},"matcher-status":true,"type":"http","curl":"curl 'http://example.com/login?x=1'"}`

// findingDraftCollector closure finding_save untuk test.
type findingDraftCollector struct {
	drafts []registry.FindingDraft
	failAt int // >=1: gagalkan penyimpanan setelah N temuan
}

func (c *findingDraftCollector) save() registry.FindingSaveFunc {
	return func(d registry.FindingDraft) (registry.FindingSummary, error) {
		if c.failAt > 0 && len(c.drafts) >= c.failAt {
			return registry.FindingSummary{}, errors.New("simulasi gagal simpan")
		}
		c.drafts = append(c.drafts, d)
		return registry.FindingSummary{ID: "f_test", Title: d.Title}, nil
	}
}

func runTemplateScanFixture(t *testing.T, body string, params map[string]any, extra map[string]any) (registry.Output, *wrapCollector, *findingDraftCollector) {
	t.Helper()
	_, path := fakeBinary(t, "nuclei", body)
	t.Setenv("PATH", path)
	workdir := t.TempDir()
	if params == nil {
		params = map[string]any{}
	}
	if _, ok := params["targets"]; !ok {
		params["targets"] = []string{"example.com"}
	}
	ev := &wrapCollector{}
	fc := &findingDraftCollector{}
	merged := map[string]any{"finding_save": fc.save()}
	for k, v := range extra {
		merged[k] = v
	}
	out, err := TemplateScan().Run(context.Background(), registry.Input{
		TaskID:  "t_ts_test",
		Workdir: workdir,
		Params:  params,
		Extra:   merged,
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	_ = workdir
	return out, ev, fc
}

func TestTemplateScanParsesMatchesIntoRowsAndFindings(t *testing.T) {
	out, ev, fc := runTemplateScanFixture(t, `
echo '{"host":"example.com","url":"http://example.com/x","template-id":"no-match-tpl","info":{"name":"No","severity":"low","tags":[]},"matcher-status":false}'
echo 'garbage-not-json'
echo '`+nucleiMatchLine+`'
`, nil, nil)

	// Hanya match yang jadi Row; baris non-match/rusak dilewati.
	if len(ev.rows) != 1 {
		t.Fatalf("rows = %d, ingin 1 (match saja)", len(ev.rows))
	}
	r := ev.rows[0]
	if r.State != "confirmed" || r.Target != "http://example.com/login" {
		t.Errorf("row salah: %+v", r)
	}
	if !strings.Contains(r.Detail, "sqli-login") {
		t.Errorf("detail harus menyebut template-id: %s", r.Detail)
	}
	var extra map[string]any
	if err := json.Unmarshal([]byte(r.Extra), &extra); err != nil {
		t.Fatalf("extra bukan JSON: %v", err)
	}
	if extra["vrt_id"] != "server_side_injection.sql_injection" {
		t.Errorf("vrt_id = %v, ingin sql_injection", extra["vrt_id"])
	}
	if !strings.Contains(extra["proof"].(string), "curl") {
		t.Errorf("proof harus memuat curl: %v", extra["proof"])
	}

	// Temuan otomatis: satu, ber-VRT, evidence task, severity dari engine.
	if len(fc.drafts) != 1 {
		t.Fatalf("findings = %d, ingin 1", len(fc.drafts))
	}
	d := fc.drafts[0]
	if d.VRTID != "server_side_injection.sql_injection" || d.Severity != "high" {
		t.Errorf("finding salah: %+v", d)
	}
	if d.SourceTool != "template_scan" || len(d.Evidence) != 1 || d.Evidence[0] != "task:t_ts_test" {
		t.Errorf("provenance finding salah: %+v", d)
	}
	if out.Summary.Counters["matches"] != 1 || out.Summary.Counters["findings"] != 1 {
		t.Errorf("counter salah: %v", out.Summary.Counters)
	}
}

func TestTemplateScanDeduplicatesSameTemplateTarget(t *testing.T) {
	line := "echo '" + nucleiMatchLine + "'\n"
	_, _, fc := runTemplateScanFixture(t, line+line, nil, nil)
	if len(fc.drafts) != 1 {
		t.Errorf("match dobel pada aset sama harus satu finding: %d", len(fc.drafts))
	}
}

func TestTemplateScanSeverityMinPassesToBinary(t *testing.T) {
	// Fake nuclei menulis argv-nya ke file supaya bisa diaserti.
	_, path := fakeBinary(t, "nuclei", `printf '%s\n' "$@" > args.txt
`)
	t.Setenv("PATH", path)
	workdir := t.TempDir()
	ev := &wrapCollector{}
	fc := &findingDraftCollector{}
	_, err := TemplateScan().Run(context.Background(), registry.Input{
		TaskID:  "t_ts_sev",
		Workdir: workdir,
		Params: map[string]any{
			"targets":      []string{"example.com"},
			"severity_min": "medium",
		},
		Extra: map[string]any{"finding_save": fc.save()},
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "args.txt"))
	if err != nil {
		t.Fatalf("args.txt: %v", err)
	}
	if !strings.Contains(string(raw), "-severity") || !strings.Contains(string(raw), "medium,high,critical") {
		t.Errorf("-severity salah: %s", raw)
	}
}

func TestTemplateScanSurfacesOmittedTargets(t *testing.T) {
	out, _, _ := runTemplateScanFixture(t, "echo '"+nucleiMatchLine+"'"+"\n", nil, map[string]any{
		"scope_omitted": []string{"evil.com", "out.example.net", "a.invalid", "b.invalid"},
	})
	found := false
	for _, n := range out.Summary.Notes {
		if strings.Contains(n, "4 target di luar scope") && strings.Contains(n, "evil.com") {
			found = true
		}
	}
	if !found {
		t.Errorf("omitted harus muncul di Notes: %v", out.Summary.Notes)
	}
	if out.Summary.Counters["omitted"] != 4 {
		t.Errorf("counter omitted = %d, ingin 4", out.Summary.Counters["omitted"])
	}
}

func TestTemplateScanVRTMappingUnknownTagsStaysEmpty(t *testing.T) {
	line := `{"host":"h","url":"http://h/","template-id":"whatever-tpl","info":{"name":"W","severity":"low","tags":["not-a-real-tag"]},"matcher-status":true}`
	out, ev, _ := runTemplateScanFixture(t, "echo '"+line+"'"+"\n", nil, nil)
	if out.Summary.Counters["matches"] != 1 {
		t.Fatalf("match = %d", out.Summary.Counters["matches"])
	}
	var extra map[string]any
	if err := json.Unmarshal([]byte(ev.rows[0].Extra), &extra); err != nil {
		t.Fatalf("extra: %v", err)
	}
	if id, _ := extra["vrt_id"].(string); id != "" {
		t.Errorf("tag tak dikenal harus membiarkan vrt_id kosong: %q", id)
	}
}

func TestTemplateScanTargetsArtifactWritten(t *testing.T) {
	dir := t.TempDir()
	_, path := fakeBinary(t, "nuclei", "")
	t.Setenv("PATH", path)
	ev := &wrapCollector{}
	fc := &findingDraftCollector{}
	if _, err := TemplateScan().Run(context.Background(), registry.Input{
		TaskID:  "t_ts_art",
		Workdir: dir,
		Params:  map[string]any{"targets": []string{"a.com", "b.com"}},
		Extra:   map[string]any{"finding_save": fc.save()},
	}, ev); err != nil {
		t.Fatalf("Run: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "targets.txt"))
	if err != nil {
		t.Fatalf("targets.txt: %v", err)
	}
	if !strings.Contains(string(raw), "a.com") || !strings.Contains(string(raw), "b.com") {
		t.Errorf("targets.txt tidak lengkap: %s", raw)
	}
}

func TestTemplateScanVRTTableValid(t *testing.T) {
	// Tabel dipatenkan test, bukan init runtime: typo id VRT harus
	// gagal di CI, bukan diam-diam menghilang saat startup.
	for tag, id := range templateVRT {
		if !vrt.ValidID(id) {
			t.Errorf("templateVRT[%q] → %q tidak dikenal korpus VRT", tag, id)
		}
	}
	if len(templateVRT) == 0 {
		t.Fatal("tabel VRT kosong")
	}
}

func TestTemplateScanVRTMappingDeterministic(t *testing.T) {
	// template-id memuat dua tag dikenal: yang terpanjang/spesifik harus
	// menang SETIAP kali — iterasi map Go diacak.
	want := templateVRT["stored-xss"]
	for i := 0; i < 50; i++ {
		if got := mapTemplateVRT(nil, "stored-xss-panel-check"); got != want {
			t.Fatalf("iterasi %d: got %q, want %q (fallback tidak deterministik)", i, got, want)
		}
	}
}
