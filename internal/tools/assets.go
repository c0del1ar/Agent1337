package tools

// asset_upsert / asset_list / coverage_mark — graf aset persisten +
// ledger coverage proyek (P1 core-gaps). Tool tidak mengenal store:
// gateway menyuntikkan closure terikat proyek lewat Input.Extra
// (asset_upsert/asset_list/coverage_mark).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"agent1337/internal/registry"
)

var errProjectUnavailable = errors.New(
	"asset graph and coverage ledger are per project — open a conversation inside a project first",
)

var assetKinds = []string{"host", "ip", "url", "domain", "service", "tech", "other"}

var coverageStatuses = []string{"tested", "finding", "skipped", "planned"}

// AssetUpsert mengembalikan definisi tool `asset_upsert`.
func AssetUpsert() *registry.Tool {
	return &registry.Tool{
		Name:      "asset_upsert",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		InputKind: registry.InputNone,
		Description: "Add or update an asset node in this project's persistent asset graph (unique per kind+value; repeated calls update last_seen and fill missing fields). " +
			"Recon tools auto-register what they find, so use this for assets you discover or normalize manually.",
		Params: []registry.Param{
			{Name: "kind", Type: registry.ParamEnum, Required: true, Enum: assetKinds,
				Description: "Asset kind"},
			{Name: "value", Type: registry.ParamString, Required: true,
				Description: "Normalized asset value (e.g. api.example.com, https://api.example.com/login, 10.0.0.5, nginx)"},
			{Name: "host", Type: registry.ParamString, Description: "Optional host this asset belongs to"},
			{Name: "ip", Type: registry.ParamString, Description: "Optional IP address"},
			{Name: "service", Type: registry.ParamString, Description: "Optional service name/port (e.g. 443/https)"},
			{Name: "tech", Type: registry.ParamString, Description: "Optional technologies (comma-separated)"},
			{Name: "meta_json", Type: registry.ParamString, Description: "Optional JSON object with extra metadata"},
		},
		Run: runAssetUpsert,
	}
}

func runAssetUpsert(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	if in.Extra == nil {
		return registry.Output{}, errProjectUnavailable
	}
	fn, _ := in.Extra["asset_upsert"].(registry.AssetUpsertFunc)
	if fn == nil {
		return registry.Output{}, errProjectUnavailable
	}
	kind := strings.ToLower(strings.TrimSpace(strParam(in.Params, "kind", "")))
	value := strings.TrimSpace(strParam(in.Params, "value", ""))
	if kind == "" {
		return registry.Output{}, errParamWajib("kind")
	}
	if value == "" {
		return registry.Output{}, errParamWajib("value")
	}
	meta := strings.TrimSpace(rawStringParam(in.Params, "meta_json"))
	if meta != "" && !json.Valid([]byte(meta)) {
		return registry.Output{}, errors.New("meta_json must be a valid JSON object")
	}
	row, err := fn(registry.AssetDraft{
		Kind: kind, Value: value,
		Host:     strings.TrimSpace(strParam(in.Params, "host", "")),
		IP:       strings.TrimSpace(strParam(in.Params, "ip", "")),
		Service:  strings.TrimSpace(strParam(in.Params, "service", "")),
		Tech:     strings.TrimSpace(strParam(in.Params, "tech", "")),
		MetaJSON: meta,
	})
	if err != nil {
		return registry.Output{}, err
	}
	fields := map[string]any{
		"id": row.ID, "kind": row.Kind, "value": row.Value,
		"host": row.Host, "ip": row.IP, "service": row.Service, "tech": row.Tech,
	}
	notes := []string{fmt.Sprintf("Asset %s %q saved (id=%s).", row.Kind, row.Value, row.ID)}
	return registry.Output{Summary: browserSummarySpec("asset_upsert", fields, map[string]int64{"upserted": 1}, notes)}, nil
}

// AssetList mengembalikan definisi tool `asset_list`.
func AssetList() *registry.Tool {
	return &registry.Tool{
		Name:        "asset_list",
		Version:     "1.0.0",
		Category:    "utility",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		Description: "List assets in this project's asset graph (newest first), optionally filtered by kind.",
		Params: []registry.Param{
			{Name: "kind", Type: registry.ParamEnum, Enum: assetKinds, Description: "Optional kind filter"},
			{Name: "limit", Type: registry.ParamInt, Default: int64(100), Min: i64(1), Max: i64(500),
				Description: "Max assets to return"},
		},
		Run: runAssetList,
	}
}

func runAssetList(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	if in.Extra == nil {
		return registry.Output{}, errProjectUnavailable
	}
	fn, _ := in.Extra["asset_list"].(registry.AssetListFunc)
	if fn == nil {
		return registry.Output{}, errProjectUnavailable
	}
	kind := strings.ToLower(strings.TrimSpace(strParam(in.Params, "kind", "")))
	limit := int(intParam(in.Params, "limit", 100))
	rows, err := fn(kind, limit)
	if err != nil {
		return registry.Output{}, err
	}
	samples := make([]string, 0, len(rows))
	for _, a := range rows {
		line := fmt.Sprintf("%s %s id=%s", a.Kind, a.Value, a.ID)
		if a.Host != "" {
			line += " host=" + a.Host
		}
		if a.IP != "" {
			line += " ip=" + a.IP
		}
		if a.Service != "" {
			line += " service=" + a.Service
		}
		samples = append(samples, line)
	}
	fields := map[string]any{"count": len(rows), "assets": rows}
	notes := []string{fmt.Sprintf("%d asset(s) listed.", len(rows))}
	spec := browserSummarySpec("asset_list", fields, map[string]int64{"assets": int64(len(rows))}, notes)
	spec.Samples = samples
	return registry.Output{Summary: spec}, nil
}

// CoverageMark mengembalikan definisi tool `coverage_mark`.
func CoverageMark() *registry.Tool {
	return &registry.Tool{
		Name:      "coverage_mark",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		InputKind: registry.InputNone,
		Description: "Record coverage in this project's ledger: what technique was tried against which asset and the outcome (tested, finding, skipped, planned). " +
			"One row per (asset, technique); repeated calls update status/note. Keeps a durable record of what was checked and what was not.",
		Params: []registry.Param{
			{Name: "asset", Type: registry.ParamString, Required: true, Description: "Asset value (e.g. api.example.com or a URL)"},
			{Name: "technique", Type: registry.ParamString, Required: true, Description: "Technique/check performed (e.g. sqli, xss, idor, tls_audit)"},
			{Name: "status", Type: registry.ParamEnum, Default: "tested", Enum: coverageStatuses,
				Description: "Outcome: tested (no finding), finding (confirmed), skipped, planned"},
			{Name: "note", Type: registry.ParamString, Description: "Optional note"},
			{Name: "source_tool", Type: registry.ParamString, Description: "Optional tool that performed the check"},
			{Name: "task_id", Type: registry.ParamString, Description: "Optional task id (t_…)"},
		},
		Run: runCoverageMark,
	}
}

func runCoverageMark(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	if in.Extra == nil {
		return registry.Output{}, errProjectUnavailable
	}
	fn, _ := in.Extra["coverage_mark"].(registry.CoverageMarkFunc)
	if fn == nil {
		return registry.Output{}, errProjectUnavailable
	}
	asset := strings.TrimSpace(strParam(in.Params, "asset", ""))
	technique := strings.TrimSpace(strParam(in.Params, "technique", ""))
	if asset == "" {
		return registry.Output{}, errParamWajib("asset")
	}
	if technique == "" {
		return registry.Output{}, errParamWajib("technique")
	}
	status := strings.ToLower(strings.TrimSpace(strParam(in.Params, "status", "tested")))
	valid := false
	for _, s := range coverageStatuses {
		if status == s {
			valid = true
			break
		}
	}
	if !valid {
		return registry.Output{}, fmt.Errorf("status %q is unknown — use: tested, finding, skipped, planned", status)
	}
	row, err := fn(registry.CoverageDraft{
		Asset:      asset,
		Technique:  technique,
		Status:     status,
		Note:       strings.TrimSpace(strParam(in.Params, "note", "")),
		SourceTool: strings.TrimSpace(strParam(in.Params, "source_tool", "")),
		TaskID:     strings.TrimSpace(strParam(in.Params, "task_id", "")),
	})
	if err != nil {
		return registry.Output{}, err
	}
	fields := map[string]any{
		"id": row.ID, "asset": row.Asset, "technique": row.Technique, "status": row.Status,
	}
	notes := []string{fmt.Sprintf("Coverage recorded: %s against %s -> %s.", row.Technique, row.Asset, row.Status)}
	return registry.Output{Summary: browserSummarySpec("coverage_mark", fields, map[string]int64{"marked": 1}, notes)}, nil
}
