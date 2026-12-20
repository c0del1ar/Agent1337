package main

// Binding graf aset + ledger coverage (P1 core-gaps): daftar aset proyek,
// rollup jumlah aset per kind, ledger coverage, dan ringkasan coverage per
// status. Semua binding memvalidasi proyek terdaftar supaya id proyek lain
// tidak bisa disentuh dari UI.

import (
	"agent1337/internal/store"
)

// AssetsList mengembalikan aset proyek, terbaru dulu.
func (a *App) AssetsList(projectID string) ([]store.Asset, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return nil, err
	}
	return a.db.ListAssets(a.ctx, projectID, 500)
}

// AssetCounts rollup jumlah aset per kind (untuk ringkasan panel Surface).
func (a *App) AssetCounts(projectID string) (map[string]int64, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return nil, err
	}
	return a.db.AssetCounts(a.ctx, projectID)
}

// CoverageList mengembalikan ledger coverage proyek, terbaru dulu.
func (a *App) CoverageList(projectID string) ([]store.CoverageEntry, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return nil, err
	}
	return a.db.ListCoverage(a.ctx, projectID, 500)
}

// CoverageCounts ringkasan ledger coverage per status (rollup assessment).
func (a *App) CoverageCounts(projectID string) (map[string]int64, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return nil, err
	}
	return a.db.CoverageCounts(a.ctx, projectID)
}
