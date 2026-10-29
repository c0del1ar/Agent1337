package nativefirst

// Register (ticket #64, binary wrapper pattern): wrapper tool yang akan
// datang (hash cracking #68, template scan #69) mendaftarkan binary
// eksternalnya ke tabel §2b supaya `shell_run hashcat …` diarahkan ke
// tool wrapper-nya — hasil terstruktur, bukan teks terminal. Test di
// package ini (bukan tools) supaya tabel global tidak mengikat
// TestNativeFirstToolsExist di package tools, yang menuntut setiap tool
// target benar-benar terdaftar di registry.

import (
	"strings"
	"testing"
)

func TestRegisterWrapsBinaryToTool(t *testing.T) {
	Register("wrapper_probe_tool", "fixture wrapper untuk test",
		"wrapper_probe_bin", "wrapper_probe_bin_alt")

	s, ok := Match("wrapper_probe_bin -u http://example.com")
	if !ok {
		t.Fatal("binary terdaftar tidak di-match")
	}
	if s.Tool != "wrapper_probe_tool" {
		t.Errorf("saran tool = %q, ingin wrapper_probe_tool", s.Tool)
	}
	if s.Binary != "wrapper_probe_bin" {
		t.Errorf("binary = %q, ingin wrapper_probe_bin", s.Binary)
	}
	if !strings.Contains(Message(s), "wrapper_probe_tool") {
		t.Errorf("pesan harus menyebut tool tujuan: %s", Message(s))
	}

	// Trigger kedua ikut.
	if s, ok := Match("wrapper_probe_bin_alt --mode x"); !ok || s.Tool != "wrapper_probe_tool" {
		t.Errorf("trigger alt tidak di-match: %+v ok=%v", s, ok)
	}

	// Binary asing tetap lolos — Register tidak boleh memperlebar tabel.
	if _, ok := Match("totally_unknown_bin -x"); ok {
		t.Error("binary asing tidak boleh di-match")
	}
}

func TestRegisterTargetToolsIncludesRegistered(t *testing.T) {
	Register("wrapper_probe_tool2", "fixture kedua", "wrapper_probe_bin2")
	found := false
	for _, name := range TargetTools() {
		if name == "wrapper_probe_tool2" {
			found = true
		}
	}
	if !found {
		t.Error("TargetTools harus memuat tool hasil Register")
	}
}
