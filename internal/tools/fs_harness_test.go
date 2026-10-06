package tools

// fs_harness tests — list_files / read_file / write_file di atas folder
// milik user (attachment live-reference): file tidak pernah disalin.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func TestListFilesOnAttachedFolder(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.c"), []byte("int main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := ListFiles().Run(context.Background(),
		registry.Input{Params: map[string]any{"root": root}}, nopEmitter{})
	if err != nil {
		t.Fatalf("list_files: %v", err)
	}
	if out.Summary.Counters["files"] != 2 || out.Summary.Counters["dirs"] != 1 {
		t.Errorf("counters = %v, mau files=2 dirs=1", out.Summary.Counters)
	}

	// Glob memfilter relatif terhadap root.
	out, err = ListFiles().Run(context.Background(),
		registry.Input{Params: map[string]any{"root": root, "glob": "src/*"}}, nopEmitter{})
	if err != nil {
		t.Fatalf("list_files glob: %v", err)
	}
	if out.Summary.Counters["files"] != 1 {
		t.Errorf("glob files = %d, mau 1", out.Summary.Counters["files"])
	}

	// File attachment (bukan folder): satu entri, bukan error.
	file := filepath.Join(root, "notes.txt")
	if _, err := ListFiles().Run(context.Background(),
		registry.Input{Params: map[string]any{"root": file}}, nopEmitter{}); err != nil {
		t.Errorf("list_files pada file: %v", err)
	}
}

func TestReadFileTextBinaryAndLimits(t *testing.T) {
	dir := t.TempDir()
	text := filepath.Join(dir, "main.c")
	if err := os.WriteFile(text, []byte("int main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "blob.bin")
	if err := os.WriteFile(bin, []byte{'M', 'Z', 0, 1, 2}, 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := ReadFile().Run(context.Background(),
		registry.Input{Params: map[string]any{"file": text}}, nopEmitter{})
	if err != nil {
		t.Fatalf("read_file: %v", err)
	}
	var payload struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(out.Summary.Notes[0]), &payload); err != nil {
		t.Fatalf("payload: %v", err)
	}
	if !strings.Contains(payload.Content, "int main()") {
		t.Errorf("content = %q", payload.Content)
	}

	// Biner tidak dikembalikan sebagai teks — diarahkan ke tool lain.
	out, err = ReadFile().Run(context.Background(),
		registry.Input{Params: map[string]any{"file": bin}}, nopEmitter{})
	if err != nil {
		t.Fatalf("read_file binary: %v", err)
	}
	if !strings.Contains(out.Summary.Notes[0], "binary") {
		t.Errorf("binary note = %q", out.Summary.Notes[0])
	}

	// max_bytes memotong dan menandai truncated.
	out, err = ReadFile().Run(context.Background(),
		registry.Input{Params: map[string]any{"file": text, "max_bytes": int64(4)}}, nopEmitter{})
	if err != nil {
		t.Fatalf("read_file max: %v", err)
	}
	if !strings.Contains(out.Summary.Notes[0], `"truncated":true`) {
		t.Errorf("truncated note = %q", out.Summary.Notes[0])
	}

	// File hilang → error.
	if _, err := ReadFile().Run(context.Background(),
		registry.Input{Params: map[string]any{"file": filepath.Join(dir, "missing.txt")}}, nopEmitter{}); err == nil {
		t.Error("file hilang diterima")
	}
}

func TestWriteFileModesAndGuards(t *testing.T) {
	root := t.TempDir()

	// Buat baru: root + rel_path.
	out, err := WriteFile().Run(context.Background(), registry.Input{Params: map[string]any{
		"root": root, "rel_path": "src/exploit.py", "content": "print(1)\n",
	}}, nopEmitter{})
	if err != nil {
		t.Fatalf("write_file create: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(root, "src", "exploit.py"))
	if err != nil || string(b) != "print(1)\n" {
		t.Fatalf("isi file = %q, %v", b, err)
	}
	if out.Summary.Counters["bytes_written"] != 9 {
		t.Errorf("bytes_written = %d", out.Summary.Counters["bytes_written"])
	}

	// Overwrite: file terdaftar (path hasil resolve gateway).
	target := filepath.Join(root, "src", "exploit.py")
	if _, err := WriteFile().Run(context.Background(), registry.Input{Params: map[string]any{
		"file": target, "content": "print(2)\n",
	}}, nopEmitter{}); err != nil {
		t.Fatalf("write_file overwrite: %v", err)
	}
	if b, _ := os.ReadFile(target); string(b) != "print(2)\n" {
		t.Errorf("overwrite = %q", b)
	}

	// Traversal keluar root ditolak.
	if _, err := WriteFile().Run(context.Background(), registry.Input{Params: map[string]any{
		"root": root, "rel_path": "../escape.txt", "content": "x",
	}}, nopEmitter{}); err == nil {
		t.Error("rel_path traversal diterima")
	}
	// rel_path absolut ditolak.
	if _, err := WriteFile().Run(context.Background(), registry.Input{Params: map[string]any{
		"root": root, "rel_path": "/etc/evil", "content": "x",
	}}, nopEmitter{}); err == nil {
		t.Error("rel_path absolut diterima")
	}
	// file + root sekaligus ditolak.
	if _, err := WriteFile().Run(context.Background(), registry.Input{Params: map[string]any{
		"file": target, "root": root, "rel_path": "x", "content": "x",
	}}, nopEmitter{}); err == nil {
		t.Error("file+root campur diterima")
	}
	// Tanpa target ditolak.
	if _, err := WriteFile().Run(context.Background(), registry.Input{Params: map[string]any{
		"content": "x",
	}}, nopEmitter{}); err == nil {
		t.Error("tanpa target diterima")
	}
}

func TestEditFileReplaceModesAndGuards(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "chal.go")
	if err := os.WriteFile(target, []byte("package main\n\nfunc a() {}\nfunc a() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Occurrence ganda tanpa replace_all ditolak.
	if _, err := EditFile().Run(context.Background(), registry.Input{Params: map[string]any{
		"file": target, "old_string": "func a() {}", "new_string": "func b() {}",
	}}, nopEmitter{}); err == nil || !strings.Contains(err.Error(), "2 kali") {
		t.Errorf("occurrence ganda: err = %v, ingin penolakan", err)
	}

	// Ganti occurrence pertama — old_string dibuat unik dengan konteks.
	if _, err := EditFile().Run(context.Background(), registry.Input{Params: map[string]any{
		"file": target, "old_string": "package main\n\nfunc a() {}", "new_string": "package main\n\nfunc b() {}",
	}}, nopEmitter{}); err != nil {
		t.Fatalf("edit first: %v", err)
	}
	b, _ := os.ReadFile(target)
	if !strings.HasPrefix(string(b), "package main\n\nfunc b() {}\nfunc a() {}\n") {
		t.Errorf("hasil first-replace = %q", b)
	}

	// replace_all.
	if _, err := EditFile().Run(context.Background(), registry.Input{Params: map[string]any{
		"file": target, "old_string": "func a() {}", "new_string": "func c() {}", "replace_all": true,
	}}, nopEmitter{}); err != nil {
		t.Fatalf("edit all: %v", err)
	}
	b, _ = os.ReadFile(target)
	if strings.Contains(string(b), "func a()") {
		t.Errorf("replace_all menyisakan lama: %q", b)
	}

	// new_string kosong = penghapusan — sah.
	before := string(b)
	if _, err := EditFile().Run(context.Background(), registry.Input{Params: map[string]any{
		"file": target, "old_string": "func c() {}\n", "new_string": "",
	}}, nopEmitter{}); err != nil {
		t.Fatalf("edit delete: %v", err)
	}
	b, _ = os.ReadFile(target)
	if strings.Contains(string(b), "func c()") || len(b) >= len(before) {
		t.Errorf("penghapusan gagal: %q", b)
	}

	// old_string tidak ditemukan → error jujur.
	if _, err := EditFile().Run(context.Background(), registry.Input{Params: map[string]any{
		"file": target, "old_string": "NOPE", "new_string": "x",
	}}, nopEmitter{}); err == nil || !strings.Contains(err.Error(), "tidak ditemukan") {
		t.Errorf("old_string absen: err = %v", err)
	}

	// Biner ditolak.
	bin := filepath.Join(dir, "blob.bin")
	if err := os.WriteFile(bin, []byte{'M', 'Z', 0, 1}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := EditFile().Run(context.Background(), registry.Input{Params: map[string]any{
		"file": bin, "old_string": "x", "new_string": "y",
	}}, nopEmitter{}); err == nil || !strings.Contains(err.Error(), "biner") {
		t.Errorf("file biner: err = %v, ingin penolakan", err)
	}
}
