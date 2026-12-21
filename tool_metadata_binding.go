package main

// Tool metadata/availability contract (UX Phase 0). Availability is a
// read-only capability check over the same external-binary declarations
// the tool wrappers enforce; it never bypasses gateway validation,
// approval gates, deny lists, or scope checks.

import (
	"fmt"
	"os/exec"
	"strings"

	"agent1337/internal/registry"
)

// ToolAvailabilityInfo reports whether a registered tool's external
// binary requirements are currently satisfiable. Missing holds the
// original requirement entry (for example "hashcat|john") when none of
// its alternatives is on PATH.
type ToolAvailabilityInfo struct {
	Name              string   `json:"name"`
	Available         bool     `json:"available"`
	Binaries          []string `json:"binaries,omitempty"`
	Missing           []string `json:"missing,omitempty"`
	RequiresPrivilege bool     `json:"requiresPrivilege"`
}

// ToolAvailability evaluates one registered tool's binary requirements.
func (a *App) ToolAvailability(toolName string) (ToolAvailabilityInfo, error) {
	t, ok := registry.Get(toolName)
	if !ok {
		return ToolAvailabilityInfo{}, fmt.Errorf("tool %q not found", toolName)
	}
	info := ToolAvailabilityInfo{
		Name:              t.Name,
		Available:         true,
		Binaries:          append([]string(nil), t.Binaries...),
		RequiresPrivilege: t.RequiresPrivilege,
	}
	for _, entry := range t.Binaries {
		found := false
		for _, alt := range strings.Split(entry, "|") {
			alt = strings.TrimSpace(alt)
			if alt == "" {
				continue
			}
			if _, err := exec.LookPath(alt); err == nil {
				found = true
				break
			}
		}
		if !found {
			info.Missing = append(info.Missing, entry)
		}
	}
	info.Available = len(info.Missing) == 0
	return info, nil
}
