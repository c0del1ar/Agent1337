package tools

// Tes tool finding_*: validasi (severity/cvss/vrt), jalur tanpa
// closure (percakapan umum), dan round-trip lewat closure tiruan —
// persistensi asli (gateway) diuji terpisah lewat store.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func runFindingsTool(t *testing.T, tool *registry.Tool, extra map[string]any, params map[string]any) (registry.Output, error) {
	t.Helper()
	return tool.Run(context.Background(), registry.Input{Params: params, Extra: extra}, nopEmitterForFindings{})
}

type nopEmitterForFindings struct{}

func (nopEmitterForFindings) Log(string, string)    {}
func (nopEmitterForFindings) Counter(string, int64) {}
func (nopEmitterForFindings) Progress(int64, int64) {}
func (nopEmitterForFindings) Row(registry.Row)      {}

func fakeFindingSave(saved *[]registry.FindingDraft) registry.FindingSaveFunc {
	return func(d registry.FindingDraft) (registry.FindingSummary, error) {
		if d.ID != "" {
			return registry.FindingSummary{}, errors.New("tidak ada temuan lama di fake")
		}
		*saved = append(*saved, d)
		return registry.FindingSummary{ID: "f_1", Title: d.Title, Severity: d.Severity, UpdatedAt: 1}, nil
	}
}

func TestFindingCreateValidates(t *testing.T) {
	extra := map[string]any{}
	bad := []map[string]any{
		{"title": "x", "severity": "critical"},                                                  // asset+body kosong
		{"title": "x", "severity": "severe", "asset": "a", "body_md": "b"},                      // severity asing
		{"title": "x", "severity": "low", "asset": "a", "body_md": "b", "cvss_vector": "AV:N"},  // cvss rusak
		{"title": "x", "severity": "low", "asset": "a", "body_md": "b", "vrt_id": "made.up.id"}, // vrt asing
	}
	for _, p := range bad {
		if _, err := runFindingsTool(t, FindingsCreate(), extra, p); err == nil {
			t.Errorf("param tidak sah harus ditolak: %v", p)
		}
	}
}

func TestFindingCreateWithoutProjectFails(t *testing.T) {
	_, err := runFindingsTool(t, FindingsCreate(), nil, map[string]any{
		"title": "x", "severity": "low", "asset": "a", "body_md": "b",
	})
	if err == nil || !strings.Contains(err.Error(), "percakapan proyek") {
		t.Fatalf("tanpa closure harus jelas menolak: %v", err)
	}
}

func TestFindingCreateRoundTripAndSuggestions(t *testing.T) {
	var saved []registry.FindingDraft
	extra := map[string]any{"finding_save": fakeFindingSave(&saved)}
	out, err := runFindingsTool(t, FindingsCreate(), extra, map[string]any{
		"title": "SQLi /login", "severity": "critical",
		"asset": "https://example.com/login?u=", "body_md": "steps",
		"cvss_vector": "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H",
		"evidence":    "task:t_1, att:a_1",
		"source_tool": "sql_inject",
	})
	if err != nil {
		t.Fatalf("finding_create: %v", err)
	}
	if len(saved) != 1 {
		t.Fatalf("satu draft harus tersimpan: %d", len(saved))
	}
	d := saved[0]
	if len(d.Evidence) != 2 || d.Evidence[0] != "task:t_1" {
		t.Errorf("evidence salah: %v", d.Evidence)
	}
	if out.Summary.Fields["id"] != "f_1" {
		t.Errorf("id echo salah: %v", out.Summary.Fields)
	}
	// vrt_id kosong + source_tool sql_inject → saran muncul di notes.
	found := false
	for _, n := range out.Summary.Notes {
		if strings.Contains(n, "server_side_injection.sql_injection") {
			found = true
		}
	}
	if !found {
		t.Errorf("saran VRT sql_inject hilang: %v", out.Summary.Notes)
	}
}
