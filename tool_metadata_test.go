package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"agent1337/internal/registry"
)

func TestToolListIncludesRegistryMetadata(t *testing.T) {
	registerAllToolsOnce()
	app := newWorkspaceTestApp(t)
	byName := map[string]ToolInfo{}
	for _, info := range app.ToolList() {
		byName[info.Name] = info
	}
	foundBinary := false
	binaries := 0
	for _, tool := range registry.All() {
		info, ok := byName[tool.Name]
		if !ok {
			t.Fatalf("ToolList missing %s", tool.Name)
		}
		if len(info.Binaries) != len(tool.Binaries) || info.RequiresPrivilege != tool.RequiresPrivilege {
			t.Errorf("%s metadata mismatch: info=%+v registry=%+v", tool.Name, info, tool)
		}
		if len(tool.Binaries) > 0 {
			binaries++
			if tool.Name == "hash_crack" {
				foundBinary = tool.Binaries[0] == "hashcat|john"
			}
		}
	}
	if binaries == 0 || !foundBinary {
		t.Fatalf("expected binary metadata including hash_crack alternative; binaries=%d found=%v", binaries, foundBinary)
	}
}

func TestToolAvailabilityUsesBinaryAlternatives(t *testing.T) {
	registerAllToolsOnce()
	app := newWorkspaceTestApp(t)
	dir := t.TempDir()
	name := "john"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	info, err := app.ToolAvailability("hash_crack")
	if err != nil {
		t.Fatalf("ToolAvailability: %v", err)
	}
	if !info.Available || len(info.Missing) != 0 {
		t.Fatalf("hash_crack availability = %+v, want available via john alternative", info)
	}

	// template_scan requires nuclei, which is absent from the isolated PATH.
	missing, err := app.ToolAvailability("template_scan")
	if err != nil {
		t.Fatal(err)
	}
	if missing.Available || len(missing.Missing) != 1 || missing.Missing[0] != "nuclei" {
		t.Fatalf("template_scan availability = %+v, want missing nuclei", missing)
	}
	if _, err := app.ToolAvailability("no_such_tool"); err == nil {
		t.Error("ToolAvailability accepted unknown tool")
	}
}
