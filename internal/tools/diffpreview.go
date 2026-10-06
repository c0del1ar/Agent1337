package tools

// diffpreview — diff baris sederhana untuk kartu persetujuan (bukan patch
// yang bisa di-apply): potong prefix/suffix baris yang identik, sisanya
// menjadi blok penghapusan (+ konteks 3 baris) dan penambahan. Untuk edit
// string tunggal bentuk ini eksak; untuk replace_all yang menyebar, tetap
// jujur sebagai preview (tool result yang membawa hash final).
//
// Baris dihitung dari isi yang SUDAH di-trim trailing newline: diff kosong
// untuk isi identik.

import (
	"fmt"
	"strings"
)

const (
	// diffContextLines baris konteks di sekeliling perubahan.
	diffContextLines = 3
	// MaxDiffPreviewLines membatasi ukuran diff di kartu persetujuan (dan
	// di params task yang dipersist) — file besar tidak boleh membanjiri
	// modal maupun audit.
	MaxDiffPreviewLines = 120
)

func splitDiffLines(s string) []string {
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// hunkStart mengikuti konvensi unified diff: sisi berisi 0 baris ditulis
// dengan nomor baris sebelumnya (0 untuk file baru), bukan +1.
func hunkStart(start, count int) int {
	if count == 0 {
		return start
	}
	return start + 1
}

// DiffPreview menyusun preview unified-style diff antara dua isi file.
// Mengembalikan "" bila tidak ada perubahan.
func DiffPreview(name, oldContent, newContent string) string {
	if oldContent == newContent {
		return ""
	}
	oldLines := splitDiffLines(oldContent)
	newLines := splitDiffLines(newContent)

	// Prefix/suffix identik dipotong — sisanya wilayah perubahan.
	pre := 0
	for pre < len(oldLines) && pre < len(newLines) && oldLines[pre] == newLines[pre] {
		pre++
	}
	suf := 0
	for suf < len(oldLines)-pre && suf < len(newLines)-pre &&
		oldLines[len(oldLines)-1-suf] == newLines[len(newLines)-1-suf] {
		suf++
	}

	removed := oldLines[pre : len(oldLines)-suf]
	added := newLines[pre : len(newLines)-suf]

	oldStart := pre - diffContextLines
	if oldStart < 0 {
		oldStart = 0
	}
	newStart := pre - diffContextLines
	if newStart < 0 {
		newStart = 0
	}
	oldRegionEnd := len(oldLines) - suf
	newRegionEnd := len(newLines) - suf
	oldEnd := oldRegionEnd + diffContextLines
	if oldEnd > len(oldLines) {
		oldEnd = len(oldLines)
	}
	newEnd := newRegionEnd + diffContextLines
	if newEnd > len(newLines) {
		newEnd = len(newLines)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n", name, name)
	fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n",
		hunkStart(oldStart, oldEnd-oldStart), oldEnd-oldStart,
		hunkStart(newStart, newEnd-newStart), newEnd-newStart)
	for _, l := range oldLines[oldStart:pre] {
		b.WriteString(" " + l + "\n")
	}
	for _, l := range removed {
		b.WriteString("-" + l + "\n")
	}
	for _, l := range added {
		b.WriteString("+" + l + "\n")
	}
	for _, l := range oldLines[oldRegionEnd:oldEnd] {
		b.WriteString(" " + l + "\n")
	}

	lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
	if len(lines) > MaxDiffPreviewLines {
		lines = append(lines[:MaxDiffPreviewLines],
			fmt.Sprintf("… diff dipangkas pada %d baris (preview persetujuan, bukan patch)", MaxDiffPreviewLines))
	}
	return strings.Join(lines, "\n")
}
