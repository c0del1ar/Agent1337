package main

import (
	"testing"

	"github.com/wailsapp/wails/v2/pkg/options/linux"
)

func TestLinuxOptionsEnablesCompositing(t *testing.T) {
	t.Setenv("AGENT1337_SOFTWARE_RENDER", "")
	if got := linuxOptions().WebviewGpuPolicy; got != linux.WebviewGpuPolicyOnDemand {
		t.Fatalf("WebviewGpuPolicy = %v, want OnDemand (backdrop-filter butuh compositing)", got)
	}
}

func TestLinuxOptionsSoftwareRenderOptOut(t *testing.T) {
	t.Setenv("AGENT1337_SOFTWARE_RENDER", "1")
	if got := linuxOptions().WebviewGpuPolicy; got != linux.WebviewGpuPolicyNever {
		t.Fatalf("WebviewGpuPolicy = %v, want Never saat AGENT1337_SOFTWARE_RENDER diset", got)
	}
}
