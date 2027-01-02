package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestLinuxOptionsEnablesCompositing(t *testing.T) {
	t.Setenv("AGENT1337_SOFTWARE_RENDER", "")
	if got := linuxOptions().WebviewGpuPolicy; got != application.WebviewGpuPolicyOnDemand {
		t.Fatalf("WebviewGpuPolicy = %v, want OnDemand (backdrop-filter butuh compositing)", got)
	}
}

func TestLinuxOptionsSoftwareRenderOptOut(t *testing.T) {
	t.Setenv("AGENT1337_SOFTWARE_RENDER", "1")
	if got := linuxOptions().WebviewGpuPolicy; got != application.WebviewGpuPolicyNever {
		t.Fatalf("WebviewGpuPolicy = %v, want Never saat AGENT1337_SOFTWARE_RENDER diset", got)
	}
}
