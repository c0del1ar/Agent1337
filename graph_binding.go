package main

// Binding graf aset + ledger coverage (P1 core-gaps): daftar aset proyek,
// rollup jumlah aset per kind, ledger coverage, dan ringkasan coverage per
// status. Semua binding memvalidasi proyek terdaftar supaya id proyek lain
// tidak bisa disentuh dari UI.

import (
	"strings"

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

// AssetEdgeView one related asset edge in an asset detail response.
type AssetEdgeView struct {
	Relation  string      `json:"relation"`
	Direction string      `json:"direction"` // outgoing | incoming
	Asset     store.Asset `json:"asset"`
}

// AssetFindingView one related finding and its resolved evidence metadata.
type AssetFindingView struct {
	Finding  store.Finding `json:"finding"`
	Evidence []EvidenceRef `json:"evidence"`
}

// AssetDetailView is the project-scoped investigation payload for one asset.
type AssetDetailView struct {
	Asset           store.Asset              `json:"asset"`
	RelatedFindings []AssetFindingView       `json:"relatedFindings"`
	Coverage        []store.CoverageEntry    `json:"coverage"`
	Observations    []store.AssetObservation `json:"observations"`
	Edges           []AssetEdgeView          `json:"edges"`
}

// AssetDetail returns one asset with related findings (and evidence
// metadata), coverage, observation provenance, and graph relationships.
// Every lookup is constrained to the registered project.
func (a *App) AssetDetail(projectID, assetID string) (AssetDetailView, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return AssetDetailView{}, err
	}
	asset, err := a.db.GetAsset(a.ctx, projectID, strings.TrimSpace(assetID))
	if err != nil {
		return AssetDetailView{}, err
	}
	out := AssetDetailView{
		Asset:           asset,
		RelatedFindings: []AssetFindingView{},
		Coverage:        []store.CoverageEntry{},
		Observations:    []store.AssetObservation{},
		Edges:           []AssetEdgeView{},
	}
	findings, err := a.db.ListFindingsByAsset(a.ctx, projectID, asset, 100)
	if err != nil {
		return AssetDetailView{}, err
	}
	for _, f := range findings {
		out.RelatedFindings = append(out.RelatedFindings, AssetFindingView{
			Finding:  f,
			Evidence: a.resolveEvidenceRefs(projectID, parseEvidenceRefs(f.Evidence)),
		})
	}
	coverage, err := a.db.ListCoverageForAsset(a.ctx, projectID, asset, 100)
	if err != nil {
		return AssetDetailView{}, err
	}
	if coverage != nil {
		out.Coverage = coverage
	}
	observations, err := a.db.ListAssetObservations(a.ctx, projectID, asset.ID, 100)
	if err != nil {
		return AssetDetailView{}, err
	}
	if observations != nil {
		out.Observations = observations
	}
	edges, err := a.db.ListAssetEdges(a.ctx, projectID, 500)
	if err != nil {
		return AssetDetailView{}, err
	}
	for _, e := range edges {
		if e.FromAsset != asset.ID && e.ToAsset != asset.ID {
			continue
		}
		otherID, direction := e.ToAsset, "outgoing"
		if e.ToAsset == asset.ID {
			otherID, direction = e.FromAsset, "incoming"
		}
		if otherID == asset.ID {
			continue
		}
		other, err := a.db.GetAsset(a.ctx, projectID, otherID)
		if err != nil {
			continue
		}
		out.Edges = append(out.Edges, AssetEdgeView{
			Relation: e.Relation, Direction: direction, Asset: other,
		})
	}
	return out, nil
}
