package registry

import "context"

// Kontrak graf aset persisten + ledger coverage + retest temuan (P1
// core-gaps). Pola sama dengan FindingSaveFunc: closure terikat proyek
// percakapan di-inject gateway ke Input.Extra; tool tidak menyentuh store.

// Asset kinds dikenal — mirror store.Asset*.
const (
	AssetHost    = "host"
	AssetIP      = "ip"
	AssetURL     = "url"
	AssetDomain  = "domain"
	AssetService = "service"
	AssetTech    = "tech"
	AssetOther   = "other"
)

// AssetDraft aset yang diajukan model (asset_upsert).
type AssetDraft struct {
	Kind     string `json:"kind"`
	Value    string `json:"value"`
	Host     string `json:"host,omitempty"`
	IP       string `json:"ip,omitempty"`
	Service  string `json:"service,omitempty"`
	Tech     string `json:"tech,omitempty"`
	MetaJSON string `json:"metaJson,omitempty"`
}

// AssetSummary ringkasan aset untuk echo model dan asset_list.
type AssetSummary struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Value     string `json:"value"`
	Host      string `json:"host,omitempty"`
	IP        string `json:"ip,omitempty"`
	Service   string `json:"service,omitempty"`
	Tech      string `json:"tech,omitempty"`
	FirstSeen int64  `json:"firstSeen"`
	LastSeen  int64  `json:"lastSeen"`
}

// AssetUpsertFunc di-inject ke Extra["asset_upsert"].
type AssetUpsertFunc func(a AssetDraft) (AssetSummary, error)

// AssetListFunc di-inject ke Extra["asset_list"]: aset proyek (opsional
// difilter kind), terbaru dulu.
type AssetListFunc func(kind string, limit int) ([]AssetSummary, error)

// CoverageDraft entri ledger coverage (coverage_mark).
type CoverageDraft struct {
	Asset      string `json:"asset"`
	Technique  string `json:"technique"`
	Status     string `json:"status,omitempty"`
	Note       string `json:"note,omitempty"`
	SourceTool string `json:"sourceTool,omitempty"`
	TaskID     string `json:"taskId,omitempty"`
}

// CoverageSummary entri ledger hasil simpan.
type CoverageSummary struct {
	ID         string `json:"id"`
	Asset      string `json:"asset"`
	Technique  string `json:"technique"`
	Status     string `json:"status"`
	Note       string `json:"note,omitempty"`
	SourceTool string `json:"sourceTool,omitempty"`
	UpdatedAt  int64  `json:"updatedAt"`
}

// CoverageMarkFunc di-inject ke Extra["coverage_mark"].
type CoverageMarkFunc func(c CoverageDraft) (CoverageSummary, error)

// RetestOutcome hasil finding_retest.
type RetestOutcome struct {
	FindingID string `json:"findingId"`
	Tool      string `json:"tool,omitempty"`
	TaskID    string `json:"taskId,omitempty"`
	Result    string `json:"result"`
	Note      string `json:"note,omitempty"`
	State     string `json:"state,omitempty"`
}

// FindingRetestFunc di-inject ke Extra["finding_retest"]: menjalankan
// ulang source_tool dengan params task asli lewat gateway, mencatat hasil
// di finding_retests. toState opsional (""=tidak diubah) — transisi
// lifecycle lewat store.UpdateFindingState hanya bila edge-nya sah.
type FindingRetestFunc func(ctx context.Context, findingID, note, toState string) (RetestOutcome, error)
