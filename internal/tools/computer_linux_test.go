//go:build linux

package tools

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFakeBin(t *testing.T, dir, name, script string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
}

func TestLinuxBackendUsesXdotoolHelpers(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls.log")
	writeFakeBin(t, dir, "xdotool", "#!/bin/sh\necho \"$@\" >> \""+logPath+"\"\n")
	t.Setenv("PATH", dir)
	t.Setenv("DISPLAY", ":99")
	t.Setenv("WAYLAND_DISPLAY", "")

	b, err := newComputerBackend()
	if err != nil {
		t.Fatalf("newComputerBackend: %v", err)
	}
	ctx := context.Background()
	if err := b.Move(ctx, 11, 22); err != nil {
		t.Fatalf("Move: %v", err)
	}
	if err := b.Click(ctx, 3, 4, "right", true); err != nil {
		t.Fatalf("Click: %v", err)
	}
	if err := b.Type(ctx, "hello"); err != nil {
		t.Fatalf("Type: %v", err)
	}
	if err := b.Key(ctx, "ctrl+c"); err != nil {
		t.Fatalf("Key: %v", err)
	}
	if err := b.Scroll(ctx, 0, 2); err != nil {
		t.Fatalf("Scroll: %v", err)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	log := string(raw)
	for _, want := range []string{
		"mousemove 11 22",
		"mousemove 3 4 click --repeat 2 --delay 100 3",
		"type --delay 12 -- hello",
		"key --clearmodifiers ctrl+c",
		"click 5",
		"click 5",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log xdotool tidak memuat %q:\n%s", want, log)
		}
	}
}

func TestLinuxBackendScreenshotWithImport(t *testing.T) {
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	fix := filepath.Join(dir, "fixture.png")
	if err := os.WriteFile(fix, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	writeFakeBin(t, dir, "import", "#!/bin/sh\n/bin/cat \""+fix+"\"\n")
	t.Setenv("PATH", dir)
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", ":99")

	b, _ := newComputerBackend()
	got, err := b.Screenshot(context.Background())
	if err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	if !bytes.Equal(got, buf.Bytes()) {
		t.Error("screenshot bytes tidak sesuai fixture")
	}
}
