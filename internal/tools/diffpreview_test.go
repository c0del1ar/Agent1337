package tools

// DiffPreview + ApprovalDiff tests — preview diff di kartu persetujuan
// harus mencerminkan persis semantik applyEdit (satu sumber kebenaran).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiffPreviewModification(t *testing.T) {
	oldContent := "line1\nline2\nline3\nline4\nline5\nline6\nline7\nline8\n"
	newContent := "line1\nline2\nlineX\nline4\nline5\nline6\nline7\nline8\n"

	got := DiffPreview("f.txt", oldContent, newContent)
	if !strings.Contains(got, "-line3") {
		t.Errorf("diff tanpa penghapusan: %q", got)
	}
	if !strings.Contains(got, "+lineX") {
		t.Errorf("diff tanpa penambahan: %q", got)
	}
	if !strings.Contains(got, "@@ -") {
		t.Errorf("diff tanpa hunk header: %q", got)
	}
	// Konteks 3 baris di kedua sisi.
	if !strings.Contains(got, " line5") {
		t.Errorf("diff tanpa konteks bawah: %q", got)
	}
}

func TestDiffPreviewIdenticalIsEmpty(t *testing.T) {
	if got := DiffPreview("f.txt", "a\nb\n", "a\nb\n"); got != "" {
		t.Errorf("isi identik harus tanpa diff, dapat %q", got)
	}
}

func TestDiffPreviewNewFile(t *testing.T) {
	got := DiffPreview("new.txt", "", "hello\n")
	if !strings.Contains(got, "+hello") || strings.Contains(got, "-") && !strings.Contains(got, "---") {
		t.Errorf("diff file baru = %q", got)
	}
	if !strings.Contains(got, "-0,0") {
		t.Errorf("header file baru = %q (mau -0,0)", got)
	}
}

func TestDiffPreviewTruncation(t *testing.T) {
	// Seluruh isi berbeda → wilayah perubahan = seluruh file → terpangkas.
	var oldB, newB strings.Builder
	for i := 0; i < MaxDiffPreviewLines+50; i++ {
		oldB.WriteString("old" + string(rune('a'+i%26)) + "\n")
		newB.WriteString("new" + string(rune('a'+i%26)) + "\n")
	}
	got := DiffPreview("big.txt", oldB.String(), newB.String())
	if !strings.Contains(got, "diff dipangkas") {
		t.Errorf("diff panjang tidak dipangkas (%d baris)", strings.Count(got, "\n"))
	}
}

func TestApprovalDiffEditFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "chal.go")
	if err := os.WriteFile(target, []byte("package main\n\nfunc old() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := ApprovalDiff("edit_file", map[string]any{
		"file":       target,
		"old_string": "func old() {}",
		"new_string": "func new() {}",
	})
	if !strings.Contains(got, "-func old() {}") || !strings.Contains(got, "+func new() {}") {
		t.Errorf("diff edit = %q", got)
	}

	// Bukan tool file harness → "".
	if got := ApprovalDiff("port_scan", map[string]any{"command": "x"}); got != "" {
		t.Errorf("diff tool lain = %q", got)
	}
}

func TestApprovalDiffWriteFileOverwriteAndCreate(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "conf.txt")
	if err := os.WriteFile(existing, []byte("old line\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Overwrite: diff menampilkan baris lama diganti baru.
	got := ApprovalDiff("write_file", map[string]any{
		"file": existing, "content": "new line\n",
	})
	if !strings.Contains(got, "-old line") || !strings.Contains(got, "+new line") {
		t.Errorf("diff overwrite = %q", got)
	}

	// File baru: semua +.
	got = ApprovalDiff("write_file", map[string]any{
		"root": dir, "rel_path": "src/exploit.py", "content": "print(1)\n",
	})
	if !strings.Contains(got, "+print(1)") {
		t.Errorf("diff create = %q", got)
	}

	// Traversal → tanpa preview (dan gateway tetap menolak di tool).
	if got := ApprovalDiff("write_file", map[string]any{
		"root": dir, "rel_path": "../escape", "content": "x",
	}); got != "" {
		t.Errorf("diff traversal = %q, mau kosong", got)
	}
}
