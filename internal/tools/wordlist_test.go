package tools

// wordlist_info + referensi wl:<name> (ticket #66): katalog aset
// wordlist proyek dan pemuatan end-to-end lewat web_fuzz.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func TestResolveWordlistRef(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(wordlistDir(ws), 0o755); err != nil {
		t.Fatal(err)
	}

	// Bukan wl: → bukan urusan resolver ini.
	if _, handled, err := ResolveWordlistRef(ws, "small"); handled || err != nil {
		t.Errorf("non-wl ref harus handled=false: %v %v", handled, err)
	}
	// Valid: di dalam folder wordlists.
	p, handled, err := ResolveWordlistRef(ws, "wl:rockyou.txt")
	if !handled || err != nil {
		t.Fatalf("wl: valid gagal: %v %v", handled, err)
	}
	if !strings.HasPrefix(p, wordlistDir(ws)) {
		t.Errorf("path di luar folder wordlists: %s", p)
	}
	// Traversal ditolak.
	for _, bad := range []string{"wl:../secrets.txt", "wl:sub/../../x", "wl:/etc/passwd"} {
		if _, _, err := ResolveWordlistRef(ws, bad); err == nil {
			t.Errorf("%s harus ditolak", bad)
		}
	}
	// Workspace tak diketahui: error jelas.
	if _, _, err := ResolveWordlistRef("", "wl:x"); err == nil {
		t.Error("tanpa workspace harus error")
	}
}

func TestWordlistInfoListAndInspect(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(wordlistDir(ws), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wordlistDir(ws), "custom.txt"),
		[]byte("# komentar\nadmin\nlogin\napi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wordlistDir(ws), ".hidden"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	extra := map[string]any{"workspace_path": ws}

	// List: custom.txt terlihat, .hidden tidak, entri 3 (komentar dibuang).
	out, err := WordlistInfo().Run(context.Background(), registry.Input{
		TaskID: "u_wl", Params: map[string]any{}, Extra: extra,
	}, &wrapCollector{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if out.Summary.Counters["wordlists"] != 1 {
		t.Fatalf("wordlists = %d, ingin 1: %v", out.Summary.Counters["wordlists"], out.Summary.Notes)
	}
	if !strings.Contains(out.Summary.Notes[0], "wl:custom.txt") || !strings.Contains(out.Summary.Notes[0], "3 entri") {
		t.Errorf("note katalog salah: %v", out.Summary.Notes)
	}

	// Inspect: entri + sampel + identitas sha256 + saran referensi.
	out, err = WordlistInfo().Run(context.Background(), registry.Input{
		TaskID: "u_wl", Params: map[string]any{"name": "custom.txt"}, Extra: extra,
	}, &wrapCollector{})
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if out.Summary.Counters["entries"] != 3 {
		t.Errorf("entries = %d, ingin 3", out.Summary.Counters["entries"])
	}
	if got, _ := out.Summary.Fields["ref"].(string); got != "wl:custom.txt" {
		t.Errorf("ref = %q", got)
	}
	samples, _ := out.Summary.Fields["samples"].([]string)
	if len(samples) != 3 || samples[0] != "admin" {
		t.Errorf("samples salah: %v", samples)
	}
	joined := strings.Join(out.Summary.Notes, " ")
	if !strings.Contains(joined, "sha256:") || !strings.Contains(joined, "wl:custom.txt") {
		t.Errorf("notes inspect salah: %v", out.Summary.Notes)
	}
}

func TestWordlistInfoEmptyAndNoWorkspace(t *testing.T) {
	// Folder belum ada: sukses dengan catatan, bukan error.
	ws := t.TempDir()
	out, err := WordlistInfo().Run(context.Background(), registry.Input{
		TaskID: "u_wl", Params: map[string]any{}, Extra: map[string]any{"workspace_path": ws},
	}, &wrapCollector{})
	if err != nil {
		t.Fatalf("list kosong: %v", err)
	}
	if out.Summary.Counters["wordlists"] != 0 || len(out.Summary.Notes) == 0 {
		t.Errorf("katalog kosong harus jelas: %+v", out.Summary)
	}
	// Tanpa workspace: ditolak dengan penjelasan.
	if _, err := WordlistInfo().Run(context.Background(), registry.Input{
		TaskID: "u_wl", Params: map[string]any{},
	}, &wrapCollector{}); err == nil || !strings.Contains(err.Error(), "workspace") {
		t.Errorf("tanpa workspace harus error jelas: %v", err)
	}
	// Nama yang tidak ada: ditolak dengan arahan katalog.
	if _, err := WordlistInfo().Run(context.Background(), registry.Input{
		TaskID: "u_wl", Params: map[string]any{"name": "ghost.txt"},
		Extra: map[string]any{"workspace_path": ws},
	}, &wrapCollector{}); err == nil {
		t.Error("wordlist hantu harus ditolak")
	}
}

func TestWebFuzzAcceptsManagedWordlistReference(t *testing.T) {
	// End-to-end AC #66: wl:<name> melewati web_fuzz — hanya path dari
	// wordlist proyek yang di-fuzz, bukan wordlist bawaan.
	srv := fuzzFixture(t)
	ws := t.TempDir()
	if err := os.MkdirAll(wordlistDir(ws), 0o755); err != nil {
		t.Fatal(err)
	}
	// "admin" ada di fixture server; "totally-absent-path" 404.
	if err := os.WriteFile(filepath.Join(wordlistDir(ws), "mini.txt"),
		[]byte("# k\nadmin\ntotally-absent-path\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	workdir := t.TempDir()
	em := &collectEmitter{}
	out, err := WebFuzz().Run(context.Background(), registry.Input{
		TaskID:  "t_fuzz_wl",
		Workdir: workdir,
		Params: map[string]any{
			"targets": []string{srv.URL}, "wordlist": "wl:mini.txt",
			"timeout_ms": int64(3000), "concurrency": int64(4),
		},
		Extra: map[string]any{"workspace_path": ws},
	}, em)
	if err != nil {
		t.Fatalf("run web_fuzz wl:: %v", err)
	}
	found := false
	for _, r := range em.rows {
		if strings.HasSuffix(r.Target, "/admin") && r.State == "found" {
			found = true
		}
		if strings.Contains(r.Target, "totally-absent-path") {
			t.Errorf("path 404 tidak boleh jadi found: %+v", r)
		}
	}
	if !found {
		t.Errorf("/admin dari wordlist proyek tidak ditemukan: %+v", out.Summary.Counters)
	}
	// Tanpa workspace, wl: ditolak dengan pesan jelas (bukan fallback
	// diam-diam ke wordlist bawaan).
	_, err = WebFuzz().Run(context.Background(), registry.Input{
		TaskID:  "t_fuzz_wl2",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"targets": []string{srv.URL}, "wordlist": "wl:mini.txt",
			"timeout_ms": int64(3000), "concurrency": int64(4),
		},
	}, &collectEmitter{})
	if err == nil || !strings.Contains(err.Error(), "workspace") {
		t.Errorf("wl: tanpa workspace harus ditolak jelas: %v", err)
	}
}

func FuzzWordlistRef(f *testing.F) {
	// Checklist §6.4: resolver referensi adalah parser path dari input
	// model — tidak boleh panic dan tidak boleh keluar jail.
	f.Add("wl:rockyou.txt")
	f.Add("wl:../../etc/passwd")
	f.Add("wl:/etc/passwd")
	f.Add("wl:")
	f.Add("small")
	f.Fuzz(func(t *testing.T, ref string) {
		ws := t.TempDir()
		path, handled, err := ResolveWordlistRef(ws, ref)
		if !handled || err != nil {
			return
		}
		base := wordlistDir(ws)
		if !strings.HasPrefix(path, base+string(os.PathSeparator)) {
			t.Fatalf("path keluar jail: %q → %q", ref, path)
		}
	})
}
