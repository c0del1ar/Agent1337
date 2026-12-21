package main

// Read-only Run contract bindings (Phase 0). No runtime wiring yet:
// existing execution remains unchanged; these expose any persisted runs
// for future Runs views and integrations.

import (
	"fmt"

	"agent1337/internal/store"
)

// RunList lists recent runs, optionally scoped to a registered project.
func (a *App) RunList(projectID string, limit int) ([]store.Run, error) {
	if projectID != "" {
		if _, err := a.workspaceEntry(projectID); err != nil {
			return nil, err
		}
	}
	return a.db.ListRuns(a.ctx, projectID, limit)
}

// RunGet returns one run by id.
func (a *App) RunGet(id string) (store.Run, error) {
	if id == "" {
		return store.Run{}, fmt.Errorf("run id is required")
	}
	return a.db.GetRun(a.ctx, id)
}
