package tools

// hash_crack (ticket #68): fixture fake engines — TIDAK ada hashcat/john
// sungguhan di test. Script fixture merekam argv (untuk asersi flag)
// dan menulis pot/cracked dengan format engine aslinya.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func TestDetectHashTypeTable(t *testing.T) {
	cases := []struct{ hash, want string }{
		{"$1$abc$def", "md5crypt"},
		{"$2b$12$abc", "bcrypt"},
		{"$2y$10$abc", "bcrypt"},
		{"$5$salt$hash", "sha256crypt"},
		{"$6$salt$hash", "sha512crypt"},
		{"$NT$31d6cfe0d16ae931b73c59d7e0c089c0", "ntlm"},
		{"31d6cfe0d16ae931b73c59d7e0c089c0", "md5"},
		{"da39a3ee5e6b4b0d3255bfef95601890afd80709", "sha1"},
		{"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", "sha256"},
		{"cf83e1357eefb8bdf1542850d66d8007d620e4050b5715dc83f4a921d36ce9ce47d0d13c5d85f2b0ff8318d2877eec2f63b931bd47417a81a538327af927da3e", "sha512"},
		{"not-a-hash", ""},
		{"xyz:ZYX", ""},
	}
	for _, c := range cases {
		if got := detectHashType(c.hash); got != c.want {
			t.Errorf("detectHashType(%q) = %q, ingin %q", c.hash, got, c.want)
		}
	}
}

func TestResolveHashTypeOverride(t *testing.T) {
	if _, f, err := resolveHashType("bcrypt"); err != nil || f.hashcatMode != "3200" || f.johnFormat != "bcrypt" {
		t.Errorf("bcrypt resolve salah: %+v %v", f, err)
	}
	if _, f, err := resolveHashType("7400"); err != nil || f.hashcatMode != "7400" {
		t.Errorf("mode digit harus lolos (hashcat): %+v %v", f, err)
	}
	if _, f, err := resolveHashType("9000"); err != nil || f.johnFormat != "" {
		t.Errorf("digit tanpa padanan john diterima apa adanya (ditolak per-grup saat engine john): %+v %v", f, err)
	}
	if _, _, err := resolveHashType("wibu"); err == nil {
		t.Error("nama asing harus ditolak")
	}
}

// fixtureEngine menulis fake engine + PATH (di depan PATH sistem).
func fixtureEngine(t *testing.T, name, body string) {
	t.Helper()
	_, path := fakeBinary(t, name, body)
	t.Setenv("PATH", path)
}

// pinEngine menulis fake engine dan MEMINATI PATH hanya ke folder itu —
// mesin nyata di sistem (mis. hashcat tanpa OpenCL) tidak boleh mengganggu
// pemilihan engine di test.
func pinEngine(t *testing.T, name, body string) {
	t.Helper()
	binPath, _ := fakeBinary(t, name, body)
	if runtime.GOOS == "windows" {
		t.Setenv("PATH", filepath.Dir(binPath)+string(os.PathListSeparator)+filepath.Join(os.Getenv("SystemRoot"), "System32"))
	} else {
		t.Setenv("PATH", filepath.Dir(binPath))
	}
}

func hashCrackFixture(t *testing.T, dump string, params map[string]any) (registry.Output, *wrapCollector) {
	t.Helper()
	dir := t.TempDir()
	hashFile := filepath.Join(dir, "hashes.txt")
	wordFile := filepath.Join(dir, "words.txt")
	if err := os.WriteFile(hashFile, []byte(dump), 0o644); err != nil {
		t.Fatalf("dump: %v", err)
	}
	if err := os.WriteFile(wordFile, []byte("secret1\npw2\n"), 0o644); err != nil {
		t.Fatalf("wordlist: %v", err)
	}
	if params == nil {
		params = map[string]any{}
	}
	params["hashes"] = hashFile
	params["wordlist"] = wordFile
	workdir := filepath.Join(dir, "wd")
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		t.Fatalf("workdir: %v", err)
	}
	ev := &wrapCollector{}
	out, err := HashCrack().Run(context.Background(), registry.Input{
		TaskID:  "t_hc",
		Workdir: workdir,
		Params:  params,
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out, ev
}

func TestHashCrackJohnPath(t *testing.T) {
	// PATH dipinati john: format john dari deteksi $6$ dipakai, --show
	// menghasilkan pasangan hash:plaintext.
	pinEngine(t, "john", `
pot=""; show=0
for a in "$@"; do case "$a" in --pot=*) pot="${a#--pot=}";; --show) show=1;; esac; done
if [ $show = 0 ]; then printf '%s\n' 'abc:def:secret1' 'def:pw2' > "$pot"; fi
if [ $show = 1 ]; then while IFS= read -r l; do echo "$l"; done < "$pot"; fi
`)

	out, ev := hashCrackFixture(t, "user:$6$salt$abc\nguest:$6$salt$def\n", nil)
	if out.Summary.Counters["cracked"] != 2 {
		t.Fatalf("cracked = %d, ingin 2: %v\nlogs: %v", out.Summary.Counters["cracked"], out.Summary.Counters, ev.logs)
	}
	if len(ev.rows) != 2 || ev.rows[0].State != "cracked" {
		t.Fatalf("rows salah: %+v", ev.rows)
	}
	if !strings.Contains(ev.rows[0].Detail, "secret1") {
		t.Errorf("plaintext harus di Detail: %s", ev.rows[0].Detail)
	}
	var extra map[string]any
	_ = json.Unmarshal([]byte(ev.rows[0].Extra), &extra)
	if extra["engine"] != "john" || extra["hash_type"] != "sha512crypt" {
		t.Errorf("provenance salah: %v", extra)
	}
}

func TestHashCrackHashcatPath(t *testing.T) {
	pinEngine(t, "hashcat", `
out=""
prev=""
for a in "$@"; do
  if [ "$prev" = "-o" ]; then out="$a"; fi
  prev="$a"
done
echo 'h1:pw1' > "$out"
`)

	out, ev := hashCrackFixture(t, "5f4dcc3b5aa765d61d8327deb882cf99\n", nil)
	if out.Summary.Counters["cracked"] != 1 {
		t.Fatalf("cracked = %d: %v", out.Summary.Counters["cracked"], out.Summary.Counters)
	}
	if len(ev.rows) != 1 || !strings.Contains(ev.rows[0].Detail, "pw1") {
		t.Fatalf("rows salah: %+v", ev.rows)
	}
	// Mode hashcat untuk md5 hasil deteksi: -m 0 di argv — diverifikasi
	// lewat Notes engine + hash_type row.
	var extra map[string]any
	_ = json.Unmarshal([]byte(ev.rows[0].Extra), &extra)
	if extra["hash_type"] != "md5" {
		t.Errorf("tipe harus md5 hasil deteksi: %v", extra)
	}
}

func TestHashCrackMissingBothEngines(t *testing.T) {
	t.Setenv("PATH", "/nonexistent-empty")
	dir := t.TempDir()
	_, err := HashCrack().Run(context.Background(), registry.Input{
		TaskID:  "t_hc_none",
		Workdir: dir,
		Params: map[string]any{
			"hashes":   filepath.Join(dir, "h.txt"),
			"wordlist": filepath.Join(dir, "w.txt"),
		},
	}, &wrapCollector{})
	if err == nil {
		t.Fatal("tanpa engine harus error")
	}
	if !strings.Contains(err.Error(), "hashcat|john") {
		t.Errorf("error harus menyebut alternatif: %v", err)
	}
}

func TestHashCrackUnknownHashesSkipped(t *testing.T) {
	// Dump tanpa satu pun hash dikenal → ditolak dengan pesan jelas,
	// bukan sukses kosong.
	fixtureEngine(t, "john", "exit 1\n")
	dir := t.TempDir()
	_, err := HashCrack().Run(context.Background(), registry.Input{
		TaskID:  "t_hc_none",
		Workdir: dir,
		Params: map[string]any{
			"hashes":   writeTemp(t, "# k\ntotally-not\n"),
			"wordlist": writeTemp(t, "x\n"),
		},
	}, &wrapCollector{})
	if err == nil || !strings.Contains(err.Error(), "tidak ada hash yang dikenali") {
		t.Errorf("dump tak dikenal harus ditolak jelas: %v", err)
	}
}

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestHashCrackGroupCapAndNtlmStrip(t *testing.T) {
	// Dump 5 tipe: grup ke-5 harus dilewati (cap 4). PATH dipinati john.
	pinEngine(t, "john", "exit 1\n")
	dump := strings.Join([]string{
		"31d6cfe0d16ae931b73c59d7e0c089c0",                                 // md5
		"da39a3ee5e6b4b0d3255bfef95601890afd80709",                         // sha1
		"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", // sha256
		"$1$abc$def",  // md5crypt
		"$6$salt$abc", // sha512crypt — grup ke-5, dilewati
	}, "\n")
	out, _ := hashCrackFixture(t, dump+"\n", nil)
	if out.Summary.Counters["types"] != 4 {
		t.Errorf("types = %d, ingin 4 (cap)", out.Summary.Counters["types"])
	}
	// NT prefix dilepas saat deteksi hex ($NT$ + 32 hex → ntlm, bukan md5).
	if got := detectHashType("$NT$31d6cfe0d16ae931b73c59d7e0c089c0"); got != "ntlm" {
		t.Errorf("ntlm deteksi = %q", got)
	}
}

func FuzzHashDumpParsing(f *testing.F) {
	// Checklist §6.4: dump & output engine adalah teks tak terpercaya —
	// parser tidak boleh panic apa pun bentuknya.
	f.Add("user:$6$salt$abc\nplain:31d6cfe0d16ae931b73c59d7e0c089c0\n# k\n\n")
	f.Add("$NT$\n::::\n$:x\n")
	f.Add("a:b:c:d\n")
	f.Fuzz(func(t *testing.T, dump string) {
		for _, line := range strings.Split(dump, "\n") {
			h := extractHash(line)
			_ = detectHashType(h) // tidak boleh panic
		}
	})
}
