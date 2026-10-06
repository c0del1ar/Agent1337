package tools

// grep_files tests — pencarian konten di atas folder milik user. Fokusnya
// pada hal yang mudah salah: file biner ikut terhitung, glob yang hanya
// cocok di basename, batas hasil, dan subtree yang ditolak deny list.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// grepFixture membangun folder uji: src/main.c (satu baris flag), notes.txt
// ("Hello" kapital), secret.bin (biner yang isinya cocok), dan secrets/
// yang isinya TIDAK cocok — supaya test lain tidak tergoda ikut mem-matching.
func grepFixture(t *testing.T) (root string, secretDir string) {
	t.Helper()
	root = t.TempDir()
	secretDir = filepath.Join(root, "secrets")
	for _, d := range []string{filepath.Join(root, "src"), secretDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel, content string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, rel), []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("src/main.c", "int main(){}\n// flag{one}\n", 0o644)
	write("notes.txt", "Hello world\nno match here\n", 0o644)
	write("secret.bin", string(append([]byte("flag{bin}\n"), 0x00, 0x01, 0x02, 0x03)), 0o644)
	write("secrets/key.pem", "PRIVATE KEY\n", 0o600)
	return root, secretDir
}

func TestGrepFilesMatchGlobAndCase(t *testing.T) {
	root, _ := grepFixture(t)

	// Regex: hanya src/main.c yang punya flag{...}. secret.bin sengaja
	// cocok isinya tapi harus dilewati sebagai biner.
	out, err := GrepFiles().Run(context.Background(), registry.Input{
		Params: map[string]any{"root": root, "pattern": `flag\{[^}]*\}`},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("grep_files: %v", err)
	}
	if n := out.Summary.Counters["files_with_match"]; n != 1 {
		t.Errorf("files_with_match = %d, mau 1 (hanya src/main.c)", n)
	}
	if n := out.Summary.Counters["matches"]; n != 1 {
		t.Errorf("matches = %d, mau 1", n)
	}

	// Default-nya case-sensitive: "hello" tidak cocok dengan "Hello".
	out, err = GrepFiles().Run(context.Background(), registry.Input{
		Params: map[string]any{"root": root, "pattern": "hello"},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("grep_files case: %v", err)
	}
	if n := out.Summary.Counters["matches"]; n != 0 {
		t.Errorf("matches case-sensitive = %d, mau 0", n)
	}

	// ignore_case menyalakannya.
	out, err = GrepFiles().Run(context.Background(), registry.Input{
		Params: map[string]any{"root": root, "pattern": "hello", "ignore_case": true},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("grep_files ignore_case: %v", err)
	}
	if n := out.Summary.Counters["matches"]; n != 1 {
		t.Errorf("matches ignore_case = %d, mau 1", n)
	}

	// Glob dicocokkan ke path relatif ("src/main.c" != "*.c") DAN ke
	// basename ("main.c" == "*.c") — salah satu cukup.
	out, err = GrepFiles().Run(context.Background(), registry.Input{
		Params: map[string]any{"root": root, "pattern": "flag", "glob": "*.c"},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("grep_files glob: %v", err)
	}
	if n := out.Summary.Counters["files_scanned"]; n != 1 {
		t.Errorf("glob *.c files_scanned = %d, mau 1", n)
	}
	if n := out.Summary.Counters["files_with_match"]; n != 1 {
		t.Errorf("glob *.c files_with_match = %d, mau 1", n)
	}

	// Glob yang tidak cocok apa pun bukan error — hasil kosong.
	out, err = GrepFiles().Run(context.Background(), registry.Input{
		Params: map[string]any{"root": root, "pattern": "flag", "glob": "*.rs"},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("grep_files glob kosong: %v", err)
	}
	if n := out.Summary.Counters["matches"]; n != 0 {
		t.Errorf("glob *.rs matches = %d, mau 0", n)
	}
}

func TestGrepFilesSkipsBinary(t *testing.T) {
	root, _ := grepFixture(t)
	em := &collectEmitter{}
	out, err := GrepFiles().Run(context.Background(), registry.Input{
		Params: map[string]any{"root": root, "pattern": "flag"},
	}, em)
	if err != nil {
		t.Fatalf("grep_files: %v", err)
	}
	if n := out.Summary.Counters["files_skipped"]; n != 1 {
		t.Errorf("files_skipped = %d, mau 1 (secret.bin)", n)
	}
	// Baris hasil tidak boleh menunjuk ke file biner meski isinya cocok.
	for _, r := range em.rows {
		if strings.Contains(r.Target, "secret.bin") {
			t.Errorf("file biner bocor ke baris hasil: %q", r.Target)
		}
	}
}

func TestGrepFilesRespectsMaxResults(t *testing.T) {
	root, _ := grepFixture(t)
	out, err := GrepFiles().Run(context.Background(), registry.Input{
		Params: map[string]any{"root": root, "pattern": "flag", "max_results": int64(1)},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("grep_files max_results: %v", err)
	}
	if n := out.Summary.Counters["matches"]; n != 1 {
		t.Errorf("matches = %d, mau 1 (dibatasi max_results)", n)
	}
}

func TestGrepFilesOnSingleFileRoot(t *testing.T) {
	root, _ := grepFixture(t)
	out, err := GrepFiles().Run(context.Background(), registry.Input{
		Params: map[string]any{"root": filepath.Join(root, "src", "main.c"), "pattern": "flag"},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("grep_files file root: %v", err)
	}
	if n := out.Summary.Counters["matches"]; n != 1 {
		t.Errorf("matches = %d, mau 1 (root berupa file)", n)
	}
	if n := out.Summary.Counters["files_scanned"]; n != 1 {
		t.Errorf("files_scanned = %d, mau 1 (root berupa file)", n)
	}
}

func TestGrepFilesRejectsBadPattern(t *testing.T) {
	root, _ := grepFixture(t)
	// Kurung yang tidak ditutup: RE2 menolaknya, jadi tool harus melaporkan
	// error. Diam-diam mengembalikan 0 hasil akan menyesatkan model.
	if _, err := GrepFiles().Run(context.Background(), registry.Input{
		Params: map[string]any{"root": root, "pattern": "flag(ecret"},
	}, nopEmitter{}); err == nil || !strings.Contains(err.Error(), "tidak sah") {
		t.Errorf("regex rusak: err = %v, mau error pattern tidak sah", err)
	}
}

// TestGrepFilesSkipsDeniedSubtree membuktikan traversal tidak bisa memakai
// root yang diizinkan sebagai jalan pintas ke subtree terlarang. key.pem
// sengaja dibuat cocok dengan pattern supaya test ini benar-benar gagal
// kalau deny list tidak dihitung.
func TestGrepFilesSkipsDeniedSubtree(t *testing.T) {
	root, secretDir := grepFixture(t)
	key := filepath.Join(secretDir, "key.pem")
	if err := os.WriteFile(key, []byte("flag{secret}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Kontrol: tanpa kebijakan, key.pem memang ikut terbawa. Kalau angka
	// ini berubah, test di bawah kehilangan makna.
	out, err := GrepFiles().Run(context.Background(), registry.Input{
		Params: map[string]any{"root": root, "pattern": "flag"},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("grep_files kontrol: %v", err)
	}
	if n := out.Summary.Counters["files_with_match"]; n != 2 {
		t.Fatalf("kontrol files_with_match = %d, mau 2 (fixture rusak)", n)
	}

	em := &collectEmitter{}
	out, err = GrepFiles().Run(context.Background(), registry.Input{
		Params: map[string]any{"root": root, "pattern": "flag"},
		Extra:  map[string]any{"deny_prefixes": []string{secretDir}},
	}, em)
	if err != nil {
		t.Fatalf("grep_files deny: %v", err)
	}
	if n := out.Summary.Counters["files_with_match"]; n != 1 {
		t.Errorf("files_with_match = %d, mau 1 (secrets/ terlarang)", n)
	}
	// key.pem tidak boleh dibaca sama sekali — bukan cuma disembunyikan.
	if n := out.Summary.Counters["files_scanned"]; n != 3 {
		t.Errorf("files_scanned = %d, mau 3 (key.pem tidak boleh dipindai)", n)
	}
	for _, r := range em.rows {
		if strings.Contains(r.Target, "key.pem") {
			t.Errorf("file terlarang bocor ke baris hasil: %q", r.Target)
		}
	}
}
