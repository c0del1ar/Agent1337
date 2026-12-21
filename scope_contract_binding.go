package main

// Read-only scope contracts for the UI. Authorized Scope (the project's
// configured authorization policy) is deliberately separate from Scope
// Enforcement (whether Bug Hunting mode and the gateway guard are active).
// Target status is always computed by programs.Evaluate in the backend;
// the frontend must never re-implement or override scope matching.

import (
	"fmt"
	"strings"

	"agent1337/internal/programs"
)

// ScopeDefinition describes configured authorization policy only.
type ScopeDefinition struct {
	Configured     bool   `json:"configured"`
	Loaded         bool   `json:"loaded"`
	Included       int    `json:"included"`
	Excluded       int    `json:"excluded"`
	Platform       string `json:"platform,omitempty"`
	Handle         string `json:"handle,omitempty"`
	Name           string `json:"name,omitempty"`
	PolicyURL      string `json:"policyUrl,omitempty"`
	SyncedAt       int64  `json:"syncedAt,omitempty"`
	BugHuntingMode string `json:"bugHuntingMode,omitempty"`
}

// ScopeEnforcement describes whether scope enforcement is currently on.
type ScopeEnforcement struct {
	ModeEnabled bool   `json:"modeEnabled"`
	Active      bool   `json:"active"`
	Reason      string `json:"reason"` // active | mode_off | no_scope | no_project
}

// AuthorizedScopeStatus is the combined read-only posture projection.
type AuthorizedScopeStatus struct {
	ProjectID   string           `json:"projectId"`
	Definition  ScopeDefinition  `json:"definition"`
	Enforcement ScopeEnforcement `json:"enforcement"`
}

// AuthorizedScopeStatus returns the project's scope definition and
// enforcement posture without mutating or authorizing anything.
// projectID "" describes the global/default posture (no project scope).
func (a *App) AuthorizedScopeStatus(projectID string) (AuthorizedScopeStatus, error) {
	if projectID != "" {
		if _, err := a.workspaceEntry(projectID); err != nil {
			return AuthorizedScopeStatus{}, err
		}
	}
	cfg, configured := programs.Load(a.ctx, a.db, projectID)
	def := ScopeDefinition{Configured: configured}
	if configured {
		for _, e := range cfg.Entries {
			if e.Excluded {
				def.Excluded++
			} else {
				def.Included++
			}
		}
		def.Loaded = len(cfg.Entries) > 0
		def.Platform = cfg.Platform
		def.Handle = cfg.Handle
		def.Name = cfg.Name
		def.PolicyURL = cfg.PolicyURL
		def.SyncedAt = cfg.SyncedAt
		def.BugHuntingMode = cfg.BugHunting
	}
	modeEnabled := programs.BugHuntingEnabled(a.ctx, a.db, projectID)
	enf := ScopeEnforcement{ModeEnabled: modeEnabled}
	switch {
	case !modeEnabled:
		enf.Reason = "mode_off"
	case projectID == "":
		enf.Reason = "no_project"
	case !def.Loaded:
		enf.Reason = "no_scope"
	default:
		enf.Active = true
		enf.Reason = "active"
	}
	return AuthorizedScopeStatus{ProjectID: projectID, Definition: def, Enforcement: enf}, nil
}

// ScopeTargetStatus is one backend-evaluated target against Authorized
// Scope. Status values: in_scope | excluded | out_of_scope | no_scope.
type ScopeTargetStatus struct {
	Target   string `json:"target"`
	Status   string `json:"status"`
	InScope  bool   `json:"inScope"`
	Excluded bool   `json:"excluded"`
}

// ScopeEvaluateResult is the result of evaluating targets against the
// project's configured scope, independent of enforcement mode.
type ScopeEvaluateResult struct {
	ProjectID   string              `json:"projectId"`
	ScopeLoaded bool                `json:"scopeLoaded"`
	Targets     []ScopeTargetStatus `json:"targets"`
}

const maxScopeEvaluateTargets = 1000

// ScopeEvaluate evaluates targets through programs.Evaluate (the same
// matcher the gateway uses). It never mutates scope and never decides
// whether a tool may execute; enforcement stays in the gateway.
func (a *App) ScopeEvaluate(projectID string, targets []string) (ScopeEvaluateResult, error) {
	if projectID == "" {
		return ScopeEvaluateResult{}, fmt.Errorf("project is required for scope evaluation")
	}
	if _, err := a.workspaceEntry(projectID); err != nil {
		return ScopeEvaluateResult{}, err
	}
	if len(targets) > maxScopeEvaluateTargets {
		return ScopeEvaluateResult{}, fmt.Errorf("too many targets (max %d)", maxScopeEvaluateTargets)
	}
	cfg, configured := programs.Load(a.ctx, a.db, projectID)
	loaded := configured && len(cfg.Entries) > 0
	out := ScopeEvaluateResult{
		ProjectID:   projectID,
		ScopeLoaded: loaded,
		Targets:     make([]ScopeTargetStatus, 0, len(targets)),
	}
	for _, target := range targets {
		status := ScopeTargetStatus{Target: target}
		if !loaded || strings.TrimSpace(target) == "" {
			status.Status = "no_scope"
			if loaded {
				status.Status = "out_of_scope"
			}
			out.Targets = append(out.Targets, status)
			continue
		}
		inScope, excluded := programs.Evaluate(target, cfg.Entries)
		status.InScope, status.Excluded = inScope, excluded
		switch {
		case excluded:
			status.Status = "excluded"
		case inScope:
			status.Status = "in_scope"
		default:
			status.Status = "out_of_scope"
		}
		out.Targets = append(out.Targets, status)
	}
	return out, nil
}
