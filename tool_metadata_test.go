package main

import (
	"context"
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
		if info.RiskLevel != string(tool.RiskLevel) || info.InputKind != string(tool.InputKind) || info.ScopeOmit != tool.ScopeOmit {
			t.Errorf("%s extended metadata mismatch: info=%+v registry=%+v", tool.Name, info, tool)
		}
		if len(info.ChainStates) != len(tool.ChainStates) {
			t.Errorf("%s chain states mismatch: info=%v registry=%v", tool.Name, info.ChainStates, tool.ChainStates)
		}
		for i := range tool.ChainStates {
			if info.ChainStates[i] != tool.ChainStates[i] {
				t.Errorf("%s chain state[%d] = %q, want %q", tool.Name, i, info.ChainStates[i], tool.ChainStates[i])
			}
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

	all := app.ToolAvailabilityAll()
	if len(all) != len(registry.All()) {
		t.Fatalf("ToolAvailabilityAll = %d, want %d", len(all), len(registry.All()))
	}
	byNameAvail := map[string]ToolAvailabilityInfo{}
	for _, a := range all {
		byNameAvail[a.Name] = a
	}
	hc, ok := byNameAvail["hash_crack"]
	if !ok || !hc.Available || len(hc.Requirements) != 1 || len(hc.Requirements[0].Alternatives) != 2 {
		t.Fatalf("hash_crack batch availability = %+v", hc)
	}
	if hc.Requirements[0].Alternatives[0].Name != "hashcat" || hc.Requirements[0].Alternatives[0].Found {
		t.Errorf("hashcat alternative should be missing: %+v", hc.Requirements[0].Alternatives)
	}
	if hc.Requirements[0].Alternatives[1].Name != "john" || !hc.Requirements[0].Alternatives[1].Found {
		t.Errorf("john alternative should be found: %+v", hc.Requirements[0].Alternatives)
	}
	if ts, ok := byNameAvail["template_scan"]; !ok || ts.Available || len(ts.Missing) != 1 || ts.Missing[0] != "nuclei" {
		t.Errorf("template_scan batch availability = %+v", ts)
	}
}

func TestToolAvailabilityDoesNotGrantAuthorization(t *testing.T) {
	registerAllToolsOnce()
	app := newWorkspaceTestApp(t)
	dir := t.TempDir()
	name := "nuclei"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	avail, err := app.ToolAvailability("template_scan")
	if err != nil || !avail.Available {
		t.Fatalf("availability = %+v, err=%v; want available binary", avail, err)
	}
	// Availability is metadata only: the gateway still enforces the
	// offensive scope rule before parameter validation or execution.
	if err := app.db.SetSetting(context.Background(), "bugbounty.enabled", `"true"`); err != nil {
		t.Fatal(err)
	}
	res := app.gateway.Execute(app.ctx, "template_scan", map[string]any{"targets": "example.com"}, "", nil)
	if res.Status != "rejected" {
		t.Fatalf("gateway status = %q (%s), want rejected without program scope", res.Status, res.Error)
	}
}
