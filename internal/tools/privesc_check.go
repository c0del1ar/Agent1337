package tools

import (
	"strings"
)

// privescCheck satu baris hasil enumerasi eskalasi — TIPE BERSAMA lintas
// platform (tag-free): privesc_linux.go punya constraint implisit _linux
// dari nama filenya, jadi tipe yang dipakai privesc_windows_shared.go
// (tag-free) harus hidup di file tanpa tag juga (gotcha _GOOS suffix).

// privescCheck satu baris hasil: siap di-sort deterministik.
type privescCheck struct {
	Target    string
	State     string // discovered | exploitable | skip
	Detail    string
	Technique string
	Evidence  string
}

// sortPrivescRows urutan deterministik (aturan §6).
func sortPrivescRows(rows []privescCheck) {
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0 && privescRowLess(rows[j], rows[j-1]); j-- {
			rows[j], rows[j-1] = rows[j-1], rows[j]
		}
	}
}

func privescRowLess(a, b privescCheck) bool {
	if a.Target != b.Target {
		return a.Target < b.Target
	}
	if a.State != b.State {
		return a.State < b.State
	}
	return a.Detail < b.Detail
}

// parseSudoersNOPasswd fungsi MURNI: ekstrak user/alias dengan
// NOPASSWD dari isi sudoers — komentar dan baris kosong dilewati.
func parseSudoersNOPasswd(content string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.Contains(line, "NOPASSWD") {
			continue
		}
		// Bentuk: user host=(runas) NOPASSWD: cmds — ambil token pertama.
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		who := strings.TrimPrefix(fields[0], "%")
		if who == "" || seen[who] {
			continue
		}
		seen[who] = true
		out = append(out, who)
	}
	return out
}
