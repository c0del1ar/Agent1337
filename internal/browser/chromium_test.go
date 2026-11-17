package browser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindChromiumEnvOverride(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-chrome")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENT1337_CHROMIUM", bin)
	got, err := FindChromium()
	if err != nil || got != bin {
		t.Fatalf("override = %q, %v", got, err)
	}
}

func TestFindChromiumEnvOverrideBad(t *testing.T) {
	t.Setenv("AGENT1337_CHROMIUM", "/nonexistent/chrome")
	if _, err := FindChromium(); err == nil {
		t.Fatal("path override invalid harus error")
	}
}

func TestFindChromiumFindsPlaywrightCache(t *testing.T) {
	home := t.TempDir()
	// Buat cache playwright tiruan: chromium-9999/chrome-linux64/chrome.
	bin := filepath.Join(home, ".cache", "ms-playwright", "chromium-9999", "chrome-linux64", "chrome")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	// os.UserHomeDir() membaca USERPROFILE di Windows, HOME di Unix.
	t.Setenv("USERPROFILE", home)
	t.Setenv("AGENT1337_CHROMIUM", "")
	// Pastikan tidak ada chrome di PATH yang mengalahkan cache.
	old := lookPath
	lookPath = func(string) (string, error) { return "", os.ErrNotExist }
	defer func() { lookPath = old }()

	got, err := FindChromium()
	if err != nil {
		t.Fatalf("FindChromium: %v", err)
	}
	if !strings.Contains(got, "chromium-9999") {
		t.Fatalf("got %q, want playwright cache path", got)
	}
}

func TestFindChromiumNotFoundMessage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	// os.UserHomeDir() membaca USERPROFILE di Windows, HOME di Unix.
	t.Setenv("USERPROFILE", home)
	t.Setenv("AGENT1337_CHROMIUM", "")
	old := lookPath
	lookPath = func(string) (string, error) { return "", os.ErrNotExist }
	defer func() { lookPath = old }()
	// Pada macOS/Windows ada kandidat khas OS; test ini fokus pesan error
	// hanya bila benar-benar tidak ketemu.
	_, err := FindChromium()
	if err == nil {
		t.Skip("Chromium sistem tersedia — pesan error tidak diuji")
	}
	if !strings.Contains(err.Error(), "AGENT1337_CHROMIUM") {
		t.Fatalf("pesan error harus menyarankan env override: %v", err)
	}
}
