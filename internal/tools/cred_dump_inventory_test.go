package tools

// cred_dump_inventory (ticket #82): ekstraktor generik — bentuk baris,
// JSON blob, redaksi, bounds. Fuzz untuk parser dump tak terpercaya.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func credDumpRun(t *testing.T, content string) (registry.Output, *wrapCollector, string) {
	t.Helper()
	dir := t.TempDir()
	dump := filepath.Join(dir, "dump.txt")
	if err := os.WriteFile(dump, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	workdir := t.TempDir()
	ev := &wrapCollector{}
	out, err := CredDumpInventory().Run(context.Background(), registry.Input{
		TaskID:  "t_dump",
		Workdir: workdir,
		Params:  map[string]any{"dump": dump},
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out, ev, workdir
}

func TestCredDumpLineShapes(t *testing.T) {
	content := `# comment
admin:$6$salt$abcdef
bob:SuperPlain2024
31d6cfe0d16ae931b73c59d7e0c089c0
user:pass:with:colons
this line is just prose, not a credential
`
	out, ev, _ := credDumpRun(t, content)
	// 4 kredensial; baris prosa TANPA bentuk hash dilewati (bukan
	// di-inventaris salah sebagai plaintext).
	if out.Summary.Counters["entries"] != 4 {
		t.Fatalf("entries = %d, ingin 4: %v", out.Summary.Counters["entries"], out.Summary.Counters)
	}
	for _, r := range ev.rows {
		if strings.Contains(r.Target, "prose") || strings.Contains(r.Extra, "just prose") {
			t.Errorf("baris prosa tidak boleh di-inventaris: %+v", r)
		}
	}
	// admin: sha512crypt (deteksi tabel hash_crack).
	var htAdmin string
	for _, r := range ev.rows {
		if strings.Contains(r.Target, "admin") {
			var extra map[string]any
			_ = json.Unmarshal([]byte(r.Extra), &extra)
			htAdmin, _ = extra["hash_type"].(string)
		}
	}
	if htAdmin != "sha512crypt" {
		t.Errorf("hash_type admin = %q, ingin sha512crypt", htAdmin)
	}
	// Plaintext bob: nilai DIREDAKSI di baris.
	for _, r := range ev.rows {
		if strings.Contains(r.Target, "bob") {
			if strings.Contains(r.Detail, "SuperPlain2024") || strings.Contains(r.Extra, "SuperPlain2024") {
				t.Errorf("plaintext password bocor ke konteks model: %s", r.Detail+r.Extra)
			}
		}
	}
	// Bare hash md5 terdeteksi.
	foundBare := false
	for _, r := range ev.rows {
		if strings.Contains(r.Extra, `"hash_type":"md5"`) {
			foundBare = true
		}
	}
	if !foundBare {
		t.Error("bare md5 harus terdeteksi")
	}
}

func TestCredDumpJSONBlob(t *testing.T) {
	content := `{"username":"admin","password":"secret123","notes":"bukan kredensial","hash":"$2b$12$abcdefghijklmnop"}
{"user":"svc","api_key":"AKIAIOSFODNN7EXAMPLE"}
`
	out, ev, _ := credDumpRun(t, content)
	if out.Summary.Counters["entries"] != 3 {
		t.Fatalf("entries = %d, ingin 3 (password, hash, api_key): %v", out.Summary.Counters["entries"], out.Summary.Counters)
	}
	// Kredensial direaksi; "notes" tidak diambil.
	joined := ""
	for _, r := range ev.rows {
		joined += r.Target + "|" + r.Extra + "\n"
	}
	if !strings.Contains(joined, "password") || !strings.Contains(joined, "api_key") {
		t.Errorf("kunci kredensial harus tercatat: %s", joined)
	}
	if strings.Contains(joined, "secret123") || strings.Contains(joined, "AKIAIOSFODNN7EXAMPLE") {
		t.Errorf("nilai kredensial bocor ke konteks model: %s", joined)
	}
}

func TestCredDumpPrettyJSONAndHandoff(t *testing.T) {
	// Pretty-print JSON multi-baris: tetap terinventaris (whole-content
	// parse), dan hash hand-off muncul di Notes (format:hash).
	content := `{
  "username": "admin",
  "hash": "$6$salt$abcdef",
  "password": "secret123"
}
`
	out, _, _ := credDumpRun(t, content)
	if out.Summary.Counters["entries"] != 2 {
		t.Fatalf("entries = %d, ingin 2 (hash + password): %v", out.Summary.Counters["entries"], out.Summary.Counters)
	}
	joined := strings.Join(out.Summary.Notes, "\n")
	if !strings.Contains(joined, "sha512crypt:$6$salt$abcdef") {
		t.Errorf("hash hand-off (format:hash) harus di Notes: %v", out.Summary.Notes)
	}
	if strings.Contains(joined, "secret123") {
		t.Errorf("plaintext password bocor ke Notes: %v", out.Summary.Notes)
	}
}

func TestCredDumpRowCap(t *testing.T) {
	// > 200 entri: Row dibatasi, sisanya di artifact + note eksplisit.
	var b strings.Builder
	for i := 0; i < 300; i++ {
		b.WriteString("user" + strings.Repeat("x", i%40) + ":" + strings.Repeat("a", 32) + "\n")
	}
	out, ev, _ := credDumpRun(t, b.String())
	if len(ev.rows) > 200 {
		t.Errorf("Row melewati cap 200: %d", len(ev.rows))
	}
	joined := strings.Join(out.Summary.Notes, " ")
	if !strings.Contains(joined, "Row dibatasi 200") {
		t.Errorf("cap harus dilaporkan di Notes: %v", out.Summary.Notes)
	}
}

func TestCredDumpArtifactHasFullValues(t *testing.T) {
	content := "admin:SuperPlain2024\n"
	_, _, workdir := credDumpRun(t, content)
	// Artifact inventaris PENUH (nilai asli) di disk — milik operator.
	inv, err := os.ReadFile(filepath.Join(workdir, "cred-inventory.json"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(inv), "SuperPlain2024") {
		t.Error("artifact harus memuat nilai asli (di disk, bukan konteks model)")
	}
}

func TestCredDumpEmptyRefused(t *testing.T) {
	if _, err := CredDumpInventory().Run(context.Background(), registry.Input{
		TaskID:  "t_dump_empty",
		Workdir: t.TempDir(),
		Params:  map[string]any{"dump": writeTemp(t, "# hanya komentar\n\n")},
	}, &wrapCollector{}); err == nil || !strings.Contains(err.Error(), "tidak ada kredensial") {
		t.Errorf("dump tanpa kredensial harus ditolak jelas: %v", err)
	}
}

func TestCredDumpLineCap(t *testing.T) {
	// 6000 baris valid → inventoried berhenti di 5000.
	var b strings.Builder
	for i := 0; i < 6000; i++ {
		b.WriteString("user$i:31d6cfe0d16ae931b73c59d7e0c089c0\n")
	}
	out, _, _ := credDumpRun(t, strings.ReplaceAll(b.String(), "$i", "x"))
	if out.Summary.Counters["entries"] > 5000 {
		t.Errorf("entries melewati batas: %v", out.Summary.Counters)
	}
}

func FuzzDumpParsers(f *testing.F) {
	// Checklist §6.4: dump adalah teks tak terpercaya — tidak boleh panic.
	f.Add("admin:$6$salt$abc\nbob:plain\n{\"password\":\"x\"}\n")
	f.Add(":::\n::::\n")
	f.Fuzz(func(t *testing.T, dump string) {
		_, _ = extractDumpEntries(dump)
	})
}
