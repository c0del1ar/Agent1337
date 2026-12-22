package main

// Tool metadata/availability contract (UX Phase 0 + Phase 4 Library).
// Availability is a read-only capability check over the same external-binary
// declarations the tool wrappers enforce; it never bypasses gateway validation,
// approval gates, deny lists, or scope checks. Availability != authorization.

import (
	"fmt"
	"os/exec"
	"strings"

	"agent1337/internal/registry"
)

// BinaryAlternative is one candidate for a binary requirement entry.
type BinaryAlternative struct {
	Name  string `json:"name"`
	Found bool   `json:"found"`
}

// BinaryRequirement describes one registry Binaries entry. Entries may list
// alternatives with "|"; the requirement is satisfied when any alternative is
// on PATH.
type BinaryRequirement struct {
	Requirement  string              `json:"requirement"`
	Alternatives []BinaryAlternative `json:"alternatives"`
	Satisfied    bool                `json:"satisfied"`
}

// ToolAvailabilityInfo reports whether a registered tool's external
// binary requirements are currently satisfiable. Missing holds the
// original requirement entry (for example "hashcat|john") when none of
// its alternatives is on PATH.
type ToolAvailabilityInfo struct {
	Name              string              `json:"name"`
	Available         bool                `json:"available"`
	Binaries          []string            `json:"binaries,omitempty"`
	Missing           []string            `json:"missing,omitempty"`
	Requirements      []BinaryRequirement `json:"requirements,omitempty"`
	RequiresPrivilege bool                `json:"requiresPrivilege"`
}

func evaluateToolAvailability(t *registry.Tool) ToolAvailabilityInfo {
	info := ToolAvailabilityInfo{
		Name:              t.Name,
		Available:         true,
		Binaries:          append([]string(nil), t.Binaries...),
		RequiresPrivilege: t.RequiresPrivilege,
	}
	for _, entry := range t.Binaries {
		req := BinaryRequirement{Requirement: entry}
		for _, alt := range strings.Split(entry, "|") {
			alt = strings.TrimSpace(alt)
			if alt == "" {
				continue
			}
			_, err := exec.LookPath(alt)
			req.Alternatives = append(req.Alternatives, BinaryAlternative{
				Name:  alt,
				Found: err == nil,
			})
			if err == nil {
				req.Satisfied = true
			}
		}
		if !req.Satisfied {
			info.Missing = append(info.Missing, entry)
		}
		info.Requirements = append(info.Requirements, req)
	}
	info.Available = len(info.Missing) == 0
	return info
}

// ToolAvailability evaluates one registered tool's binary requirements.
func (a *App) ToolAvailability(toolName string) (ToolAvailabilityInfo, error) {
	t, ok := registry.Get(toolName)
	if !ok {
		return ToolAvailabilityInfo{}, fmt.Errorf("tool %q not found", toolName)
	}
	return evaluateToolAvailability(t), nil
}

// ToolAvailabilityAll evaluates every registered tool against the current
// PATH. The inventory is sorted by registry name (registry.All order).
func (a *App) ToolAvailabilityAll() []ToolAvailabilityInfo {
	all := registry.All()
	out := make([]ToolAvailabilityInfo, 0, len(all))
	for _, t := range all {
		out = append(out, evaluateToolAvailability(t))
	}
	return out
}
