package main

// tools_binding.go — katalog manifest tool untuk UI dan eksekusi tool
// direct-mode dev lewat gateway yang sama dengan produksi. Availability
// binary tetap di tool_metadata_binding.go.

import (
	"agent1337/internal/gateway"
	"agent1337/internal/registry"
)

// ============ tools (manifest untuk UI) ============

// ToolList mengembalikan manifest publik seluruh tool (form UI).
func (a *App) ToolList() []ToolInfo {
	out := make([]ToolInfo, 0, 8)
	for _, t := range registry.All() {
		out = append(out, ToolInfo{
			Name: t.Name, Version: t.Version, Category: t.Category,
			Kind: string(t.Kind), Description: t.Description,
			Params: t.Params, MaxTargets: t.MaxTargets,
			MitreID: t.MitreID, MitreName: t.MitreName,
			Tactic: string(registry.TacticFor(t.MitreID)), TacticRank: registry.TacticRankOf(t.MitreID),
			Offensive: t.Offensive, Binaries: t.Binaries, RequiresPrivilege: t.RequiresPrivilege,
			RiskLevel: string(t.RiskLevel), InputKind: string(t.InputKind),
			ChainStates: append([]string(nil), t.ChainStates...), ScopeOmit: t.ScopeOmit,
		})
	}
	return out
}

// ToolInfo payload ToolList.
type ToolInfo struct {
	Name        string           `json:"name"`
	Version     string           `json:"version"`
	Category    string           `json:"category"`
	Kind        string           `json:"kind"`
	Description string           `json:"description"`
	Params      []registry.Param `json:"params"`
	MaxTargets  int              `json:"maxTargets"`
	MitreID     string           `json:"mitreId,omitempty"`
	MitreName   string           `json:"mitreName,omitempty"`
	// Tactic dan TacticRank berasal dari registry, bukan dari manifest tool:
	// taktik diturunkan dari MitreID sehingga tidak ada 65 salinan yang
	// bisa salah ketik. TacticRank adalah urutan kolom ATT&CK (-1 bila
	// tekniknya tidak dikenal), supaya UI tidak menyimpan daftar urutan
	// sendiri lalu menyimpang dari backend.
	Tactic     string `json:"tactic,omitempty"`
	TacticRank int    `json:"tacticRank"`
	// Offensive menandai kelas offensive (ADR 0001): UI menampilkan
	// butuh-scope sebelum submit — panggilannya ditolak gateway sampai
	// proyek memuat program scope.
	Offensive bool `json:"offensive"`
	// Binaries adalah persyaratan binary eksternal dari registry; entri
	// boleh berisi alternatif "a|b" (cukup satu terpasang).
	Binaries []string `json:"binaries,omitempty"`
	// RequiresPrivilege menandai tool yang butuh hak akses lebih tinggi
	// pada platform target (metadata manifest, bukan gate eksekusi).
	RequiresPrivilege bool `json:"requiresPrivilege"`
	// RiskLevel is the registry manifest risk classification (info|low|medium|high).
	RiskLevel string `json:"riskLevel,omitempty"`
	// InputKind is the registry primary input class (network|file|none).
	InputKind string `json:"inputKind,omitempty"`
	// ChainStates lists result states that may be referenced by task:<id> chaining.
	ChainStates []string `json:"chainStates,omitempty"`
	// ScopeOmit is registry metadata: out-of-scope targets are omitted per-target.
	ScopeOmit bool `json:"scopeOmit,omitempty"`
}

// DevRunTool adalah "direct mode" dev (PLAN/08 Phase 1): menjalankan tool
// tanpa chat, memakai jalur gateway→taskmgr yang sama dengan produksi.
// UI hanya menampilkan ini pada build dev (import.meta.env.DEV).
func (a *App) DevRunTool(toolName string, args map[string]any) gateway.Result {
	a.logger.Info("dev: run tool", "tool", toolName)
	return a.gateway.Execute(a.ctx, toolName, args, "", nil)
}
