// Package testutil holds the shared helpers for Agent1337 E2E, gateway,
// taskmgr, and tool tests.
//
// New end-to-end tests should reuse these house helpers instead of
// hand-rolling polling or audit parsing:
//   - WaitTerminal waits on the task row in SQLite (not in-memory state),
//     fails loudly on failed/canceled with the real failure reason, and
//     treats completed_with_errors as a normal terminal outcome.
//   - WaitTerminalAny is the explicit opt-in for tests that intentionally
//     assert a failed/canceled task; it still returns the terminal row.
//   - AuditHasEvent/AuditHasEventForTool parse each JSONL audit line and
//     match fields exactly, never by substring across the whole file.
package testutil

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent1337/internal/store"
)

// DefaultTerminalTimeout bounds every terminal-state wait.
const DefaultTerminalTimeout = 45 * time.Second

// WaitTerminal waits until taskID reaches a terminal status in the DB and
// fails the test if the task ended failed/canceled. It returns the final
// row for tests that need status/counters. Database polling is intentional:
// in-memory status changes before artifacts/counters/DB status commit.
func WaitTerminal(t testing.TB, db *store.DB, taskID string) store.Task {
	t.Helper()
	row := WaitTerminalAny(t, db, taskID)
	switch row.Status {
	case "completed", "completed_with_errors":
		return row
	default:
		t.Fatalf("task %s ended %s (%s)", taskID, row.Status, failureReason(row))
		return row
	}
}

// WaitTerminalAny waits for any terminal status (including failed and
// canceled) and returns the final row. Use it only when the test asserts
// a failure; use WaitTerminal for the normal success path.
func WaitTerminalAny(t testing.TB, db *store.DB, taskID string) store.Task {
	t.Helper()
	deadline := time.NewTimer(DefaultTerminalTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		row, err := db.GetTask(context.Background(), taskID)
		if err != nil {
			t.Fatalf("GetTask %s: %v", taskID, err)
		}
		switch row.Status {
		case "completed", "completed_with_errors", "failed", "canceled":
			return row
		}
		select {
		case <-deadline.C:
			t.Fatalf("task %s not terminal within %s (status %s)", taskID, DefaultTerminalTimeout, row.Status)
		case <-ticker.C:
		}
	}
}

func failureReason(row store.Task) string {
	if row.FailReason == nil || strings.TrimSpace(*row.FailReason) == "" {
		return "no failure reason recorded"
	}
	return *row.FailReason
}

// AuditHasEvent reports whether the exact "event" field appears in any
// JSONL line under dir/audit/audit-*.jsonl.
func AuditHasEvent(t testing.TB, dir, event string) bool {
	t.Helper()
	return auditHasFields(t, dir, map[string]string{"event": event})
}

// AuditHasEventForTool reports whether an audit line matches both the
// exact "event" and "tool" fields.
func AuditHasEventForTool(t testing.TB, dir, event, tool string) bool {
	t.Helper()
	return auditHasFields(t, dir, map[string]string{"event": event, "tool": tool})
}

func auditHasFields(t testing.TB, dir string, fields map[string]string) bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "audit", "audit-*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("file audit tidak ditemukan di %s: %v", dir, err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("baca %s: %v", f, err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var rec map[string]any
			if err := json.Unmarshal([]byte(line), &rec); err != nil {
				continue // malformed/partial JSONL line: ignore safely
			}
			match := true
			for key, want := range fields {
				got, ok := rec[key].(string)
				if !ok || got != want {
					match = false
					break
				}
			}
			if match {
				return true
			}
		}
	}
	return false
}
