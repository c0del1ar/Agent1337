package tools

// finding_create / finding_update / finding_list — temuan terstruktur
// (issue #22). Model mengarsipkan hasil TERKONFIRMASI sebagai kandidat
// laporan bug bounty; hunter mengekspor markdown per platform dari UI.
//
// Utility + RiskInfo: hanya menulis baris DB lokal. Persistensi
// di-inject gateway lewat Input.Extra (pola todo/ask_user) — tool
// tetap tidak mengenal store. Validasi vrt_id/cvss_vector memakai
// korpus internal (offline).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"agent1337/internal/cvss"
	"agent1337/internal/registry"
	"agent1337/internal/vrt"
)

const (
	// findingBodyMax batas body markdown — kandidat laporan, bukan
	// buku; bukti mentah tetap hidup di task/artifact yang dirujuk
	// evidence.
	findingBodyMax = 20_000
	findingEchoMax = 8 << 10
)

// FindingsCreate mengembalikan definisi tool `finding_create`.
func FindingsCreate() *registry.Tool {
	return &registry.Tool{
		Name:      "finding_create",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		InputKind: registry.InputNone,
		Description: "File a structured vulnerability finding for this project from a CONFIRMED tool result (sql_inject confirmed, web_vuln_probe candidate worth reporting, grafana file_read, ...). " +
			"body_md holds description, numbered steps to reproduce, and impact in markdown; evidence references the task as \"task:<id>\". " +
			"vrt_id is a Bugcrowd VRT id (dot path); when unsure, omit it — the result lists suggested ids for the source_tool. " +
			"Findings are exported as platform markdown (HackerOne/Bugcrowd) from the project's Findings panel; you never submit anywhere.",
		Params: []registry.Param{
			{Name: "title", Type: registry.ParamString, Required: true,
				Description: "Short finding title, e.g. \"SQL injection in /login user parameter\""},
			{Name: "severity", Type: registry.ParamEnum, Required: true,
				Enum:        []string{"critical", "high", "medium", "low", "info"},
				Description: "Finding severity"},
			{Name: "asset", Type: registry.ParamString, Required: true,
				Description: "Affected asset: URL/endpoint/parameter"},
			{Name: "body_md", Type: registry.ParamString, Required: true,
				Description: "Markdown: description, steps to reproduce (numbered), impact"},
			{Name: "cvss_vector", Type: registry.ParamString,
				Description: "CVSS 3.1 vector, e.g. CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"},
			{Name: "vrt_id", Type: registry.ParamString,
				Description: "Bugcrowd VRT id, e.g. server_side_injection.sql_injection (validated; omit for suggestions)"},
			{Name: "cwe", Type: registry.ParamString, Description: "e.g. CWE-89"},
			{Name: "platform", Type: registry.ParamEnum, Enum: []string{"hackerone", "bugcrowd", "other"},
				Description: "Platform this finding will be reported to"},
			{Name: "remediation_md", Type: registry.ParamString, Description: "Markdown: how to fix"},
			{Name: "evidence", Type: registry.ParamString,
				Description: "Comma-separated references, e.g. task:t_01HX..., att:a_01HX..."},
			{Name: "source_tool", Type: registry.ParamString,
				Description: "Tool that produced the confirmed result (drives VRT suggestions)"},
		},
		Run: runFindingCreate,
	}
}

// FindingsUpdate mengembalikan definisi tool `finding_update`.
func FindingsUpdate() *registry.Tool {
	return &registry.Tool{
		Name:        "finding_update",
		Version:     "1.0.0",
		Category:    "utility",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		Description: "Edit an existing finding by id (any subset of the finding_create fields; omitted fields keep their value). Use finding_list to see ids.",
		Params: []registry.Param{
			{Name: "id", Type: registry.ParamString, Required: true, Description: "Finding id (f_…)"},
			// Sisa param opsional sama dengan finding_create; kosong = tidak diubah.
			{Name: "title", Type: registry.ParamString, Description: "New title (optional)"},
			{Name: "severity", Type: registry.ParamEnum, Enum: []string{"critical", "high", "medium", "low", "info"},
				Description: "New severity (optional)"},
			{Name: "asset", Type: registry.ParamString, Description: "New asset (optional)"},
			{Name: "body_md", Type: registry.ParamString, Description: "New body markdown (optional)"},
			{Name: "cvss_vector", Type: registry.ParamString, Description: "New CVSS vector (optional)"},
			{Name: "vrt_id", Type: registry.ParamString, Description: "New VRT id (optional)"},
			{Name: "remediation_md", Type: registry.ParamString, Description: "New remediation (optional)"},
		},
		Run: runFindingUpdate,
	}
}

// FindingsList mengembalikan definisi tool `finding_list`.
func FindingsList() *registry.Tool {
	return &registry.Tool{
		Name:        "finding_list",
		Version:     "1.0.0",
		Category:    "utility",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		Description: "List this project's findings (newest first): id, title, severity, VRT, asset. Use before creating to avoid duplicates.",
		Params: []registry.Param{
			{Name: "limit", Type: registry.ParamInt, Default: int64(25), Min: i64(1), Max: i64(100),
				Description: "Max findings to return"}},
		Run: runFindingList,
	}
}

// runFindingCreate memvalidasi draft lalu menyimpan lewat closure.
func runFindingCreate(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	d := draftFromParams(in.Params)
	d.ID = ""
	if err := validateDraft(d); err != nil {
		return registry.Output{}, err
	}
	sum, notes, err := saveFinding(in, d)
	if err != nil {
		return registry.Output{}, err
	}
	return findingOutput("finding_create", sum, notes), nil
}

// runFindingUpdate menggabungkan perubahan di atas temuan lama.
func runFindingUpdate(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	id := strings.TrimSpace(rawStringParam(in.Params, "id"))
	if !strings.HasPrefix(id, "f_") {
		return registry.Output{}, errors.New("id harus id temuan (f_…)")
	}
	merge := draftFromParams(in.Params)
	merge.ID = id
	// Param kosong pada update = "tidak diubah": closure gateway yang
	// menggabungkan dengan nilai lama; validasi severity tetap di sini
	// bila diisi.
	if merge.Severity != "" {
		if err := validateSeverity(merge.Severity); err != nil {
			return registry.Output{}, err
		}
	}
	if merge.CVSSVector != "" {
		if err := validateCVSS(merge.CVSSVector); err != nil {
			return registry.Output{}, err
		}
	}
	if merge.VRTID != "" {
		if err := validateVRT(merge.VRTID); err != nil {
			return registry.Output{}, err
		}
	}
	sum, notes, err := saveFinding(in, merge)
	if err != nil {
		return registry.Output{}, err
	}
	return findingOutput("finding_update", sum, notes), nil
}

func runFindingList(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	fn, err := findingListFn(in)
	if err != nil {
		return registry.Output{}, err
	}
	limit := int(intParam(in.Params, "limit", 25))
	items, err := fn(limit)
	if err != nil {
		return registry.Output{}, err
	}
	return registry.Output{Summary: registry.SummarySpec{
		Tool: "finding_list", Status: "ok",
		Counters: map[string]int64{"findings": int64(len(items))},
		Notes:    summariesToNotes(items),
	}}, nil
}

// draftFromParams memetakan param (semua string) ke draft.
func draftFromParams(p map[string]any) registry.FindingDraft {
	return registry.FindingDraft{
		Title:         strings.TrimSpace(rawStringParam(p, "title")),
		Severity:      strings.TrimSpace(rawStringParam(p, "severity")),
		CVSSVector:    strings.TrimSpace(rawStringParam(p, "cvss_vector")),
		VRTID:         strings.TrimSpace(rawStringParam(p, "vrt_id")),
		CWE:           strings.TrimSpace(rawStringParam(p, "cwe")),
		Asset:         strings.TrimSpace(rawStringParam(p, "asset")),
		Platform:      strings.TrimSpace(rawStringParam(p, "platform")),
		BodyMD:        rawStringParam(p, "body_md"),
		RemediationMD: rawStringParam(p, "remediation_md"),
		Evidence:      splitEvidence(rawStringParam(p, "evidence")),
		SourceTool:    strings.TrimSpace(rawStringParam(p, "source_tool")),
	}
}

func validateDraft(d registry.FindingDraft) error {
	if d.Title == "" || d.Asset == "" || d.BodyMD == "" {
		return errors.New("title, asset, dan body_md wajib diisi")
	}
	if err := validateSeverity(d.Severity); err != nil {
		return err
	}
	if len(d.BodyMD) > findingBodyMax {
		return fmt.Errorf("body_md melebihi %d karakter", findingBodyMax)
	}
	if d.CVSSVector != "" {
		if err := validateCVSS(d.CVSSVector); err != nil {
			return err
		}
	}
	if d.VRTID != "" {
		if err := validateVRT(d.VRTID); err != nil {
			return err
		}
	}
	return nil
}

func validateSeverity(s string) error {
	switch s {
	case "critical", "high", "medium", "low", "info":
		return nil
	}
	return fmt.Errorf("severity %q tidak dikenal (critical|high|medium|low|info)", s)
}

func validateCVSS(v string) error {
	_, err := cvss.Parse(v)
	return err
}

func validateVRT(id string) error {
	if !vrt.ValidID(id) {
		return fmt.Errorf("vrt_id %q tidak ada di korpus VRT (Bugcrowd)", id)
	}
	return nil
}

// splitEvidence memecah referensi dipisah koma.
func splitEvidence(raw string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' }) {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// saveFinding memanggil closure gateway dan menyiapkan saran VRT bila
// vrt_id kosong.
func saveFinding(in registry.Input, d registry.FindingDraft) (registry.FindingSummary, []string, error) {
	fn, _ := in.Extra["finding_save"].(registry.FindingSaveFunc)
	if fn == nil {
		return registry.FindingSummary{}, nil, errors.New("finding tools hanya tersedia di percakapan proyek")
	}
	sum, err := fn(d)
	if err != nil {
		return registry.FindingSummary{}, nil, err
	}
	var notes []string
	if d.VRTID == "" && d.SourceTool != "" {
		for _, n := range vrt.Suggest(d.SourceTool, "") {
			notes = append(notes, fmt.Sprintf("suggested vrt_id: %s (P%d, %s)", n.ID, n.Priority, n.Name))
		}
	}
	return sum, notes, nil
}

func findingListFn(in registry.Input) (registry.FindingListFunc, error) {
	if in.Extra == nil {
		return nil, errors.New("finding tools hanya tersedia di percakapan proyek")
	}
	fn, _ := in.Extra["finding_list"].(registry.FindingListFunc)
	if fn == nil {
		return nil, errors.New("finding tools hanya tersedia di percakapan proyek")
	}
	return fn, nil
}

func findingOutput(tool string, sum registry.FindingSummary, notes []string) registry.Output {
	out := registry.Output{Summary: registry.SummarySpec{
		Tool: tool, Status: "ok",
		Fields: map[string]any{"id": sum.ID, "severity": sum.Severity},
		Notes:  notes,
	}}
	if b, err := json.Marshal(sum); err == nil && len(b) <= findingEchoMax {
		out.Summary.Notes = append(out.Summary.Notes, string(b))
	}
	return out
}

func summariesToNotes(items []registry.FindingSummary) []string {
	notes := make([]string, 0, len(items))
	for _, f := range items {
		notes = append(notes, fmt.Sprintf("%s [%s] %s — %s", f.ID, f.Severity, f.Title, f.Asset))
	}
	return notes
}
