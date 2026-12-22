package main

// Binding temuan terstruktur (issue #22): daftar/simpan/hapus per
// proyek + ekspor markdown per template platform. Semua binding
// memvalidasi proyek terdaftar dan menautkan temuan ke proyek itu —
// id lintas proyek tidak bisa disentuh. Ekspor menulis .md di folder
// Reports/ proyek (pola export HTML) dan tercatat di riwayat report.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agent1337/internal/audit"
	"agent1337/internal/cvss"
	"agent1337/internal/report"
	"agent1337/internal/store"
	"agent1337/internal/vrt"
)

// FindingsList mengembalikan temuan proyek, terbaru dulu.
func (a *App) FindingsList(projectID string) ([]store.Finding, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return nil, err
	}
	return a.db.ListFindingsByProject(a.ctx, projectID, 500)
}

// FindingDetailView is the project-scoped investigation detail payload:
// finding, linked asset, resolved evidence metadata, lifecycle history and
// retest history.
type AffectedAssetView struct {
	Asset  store.Asset `json:"asset"`
	Role   string      `json:"role"`   // primary | affected
	Source string      `json:"source"` // finding | manual | legacy_migration
}

type FindingDetailView struct {
	Finding  store.Finding         `json:"finding"`
	Asset    *store.Asset          `json:"asset,omitempty"`
	Assets   []AffectedAssetView   `json:"assets"`
	Evidence []EvidenceRef         `json:"evidence"`
	Events   []store.FindingEvent  `json:"events"`
	Retests  []store.FindingRetest `json:"retests"`
}

// FindingDetail returns one finding with its cross-references, scoped to the
// registered project. Evidence content is metadata only; explicit detail
// remains a separate user action.
func (a *App) FindingDetail(projectID, id string) (FindingDetailView, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return FindingDetailView{}, err
	}
	f, err := a.db.GetFinding(a.ctx, projectID, id)
	if err != nil {
		return FindingDetailView{}, err
	}
	out := FindingDetailView{
		Finding:  f,
		Assets:   []AffectedAssetView{},
		Evidence: a.resolveEvidenceRefs(projectID, parseEvidenceRefs(f.Evidence)),
		Events:   []store.FindingEvent{},
		Retests:  []store.FindingRetest{},
	}
	if f.AssetID != "" {
		if asset, err := a.db.GetAsset(a.ctx, projectID, f.AssetID); err == nil {
			out.Asset = &asset
		}
	}
	if out.Asset == nil && strings.TrimSpace(f.Asset) != "" {
		if asset, err := a.db.FindAssetByValue(a.ctx, projectID, f.Asset); err == nil {
			out.Asset = &asset
		}
	}
	if links, err := a.db.ListFindingAssets(a.ctx, projectID, id); err == nil {
		for _, l := range links {
			asset, err := a.db.GetAsset(a.ctx, projectID, l.AssetID)
			if err != nil {
				continue
			}
			out.Assets = append(out.Assets, AffectedAssetView{Asset: asset, Role: l.Role, Source: l.Source})
			out.Finding.AffectedAssetIDs = append(out.Finding.AffectedAssetIDs, asset.ID)
		}
	}
	if len(out.Assets) == 0 && out.Asset != nil {
		out.Assets = append(out.Assets, AffectedAssetView{Asset: *out.Asset, Role: store.FindingAssetRolePrimary, Source: "value_match"})
		out.Finding.AffectedAssetIDs = []string{out.Asset.ID}
	}
	if events, err := a.db.FindingEvents(a.ctx, projectID, id); err == nil && events != nil {
		out.Events = events
	}
	if retests, err := a.db.ListFindingRetests(a.ctx, projectID, id); err == nil && retests != nil {
		out.Retests = retests
	}
	return out, nil
}

func parseEvidenceRefs(raw string) []string {
	var refs []string
	if strings.TrimSpace(raw) == "" {
		return refs
	}
	if err := json.Unmarshal([]byte(raw), &refs); err != nil {
		return []string{}
	}
	if refs == nil {
		return []string{}
	}
	return refs
}

// FindingsSave menyimpan temuan (id kosong = insert, terisi = update).
// Validasi sama dengan jalur agent (severity/cvss/vrt), jadi UI tidak
// bisa menyimpan nilai yang tool tolak.
func (a *App) FindingsSave(projectID string, f store.Finding) (store.Finding, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return store.Finding{}, err
	}
	f.ProjectID = projectID // terikat pemanggil, bukan payload
	f.ConversationID = strings.TrimSpace(f.ConversationID)
	if f.ConversationID != "" {
		conv, err := a.db.GetConversation(a.ctx, f.ConversationID)
		if err != nil {
			return store.Finding{}, fmt.Errorf("temuan: percakapan %q tidak ditemukan", f.ConversationID)
		}
		if conv.WorkspaceID != projectID {
			return store.Finding{}, fmt.Errorf("temuan: percakapan %q bukan milik proyek ini", f.ConversationID)
		}
	}
	f.Confidence = strings.ToLower(strings.TrimSpace(f.Confidence))
	if f.Evidence == "" {
		f.Evidence = "[]"
	}
	if err := validateFinding(f); err != nil {
		return store.Finding{}, err
	}
	// Validate explicit additional asset relationships before mutating the row;
	// every linked asset must belong to this project.
	if f.AffectedAssetIDs != nil {
		for _, assetID := range f.AffectedAssetIDs {
			assetID = strings.TrimSpace(assetID)
			if assetID == "" {
				continue
			}
			if _, err := a.db.GetAsset(a.ctx, projectID, assetID); err != nil {
				return store.Finding{}, fmt.Errorf("temuan: asset %q bukan milik proyek ini", assetID)
			}
		}
	}
	// Link the finding to its project-scoped asset node. AssetID is always
	// derived from the affected asset value at this trust boundary, never
	// trusted from a caller-supplied cross-project id.
	if strings.TrimSpace(f.Asset) != "" {
		if asset, err := a.db.ResolveAssetByValue(a.ctx, projectID, f.Asset); err == nil {
			f.AssetID = asset.ID
		}
	}
	var saved store.Finding
	if f.ID == "" {
		inserted, err := a.db.InsertFinding(a.ctx, f)
		if err != nil {
			return store.Finding{}, err
		}
		saved = inserted
	} else {
		// Update: field kosong UI dianggap "hapus nilai" (beda kontrak
		// finding_update milik model) — UI mengirim form lengkap.
		if err := a.db.UpdateFinding(a.ctx, f); err != nil {
			return store.Finding{}, err
		}
		got, err := a.db.GetFinding(a.ctx, projectID, f.ID)
		if err != nil {
			return store.Finding{}, err
		}
		saved = got
	}
	if f.AffectedAssetIDs != nil {
		if err := a.db.SetFindingAssets(a.ctx, projectID, saved.ID, f.AffectedAssetIDs); err != nil {
			return store.Finding{}, err
		}
	}
	if links, err := a.db.ListFindingAssets(a.ctx, projectID, saved.ID); err == nil {
		saved.AffectedAssetIDs = make([]string, 0, len(links))
		for _, l := range links {
			saved.AffectedAssetIDs = append(saved.AffectedAssetIDs, l.AssetID)
		}
	}
	if saved.AssetID != "" {
		convID := ""
		if strings.TrimSpace(saved.ConversationID) != "" {
			if conv, err := a.db.GetConversation(a.ctx, saved.ConversationID); err == nil && conv.WorkspaceID == projectID {
				convID = saved.ConversationID
			}
		}
		source := strings.ToLower(strings.TrimSpace(saved.SourceTool))
		if source == "" {
			source = "finding"
		}
		if _, err := a.db.RecordAssetObservation(a.ctx, store.AssetObservation{
			ProjectID: projectID, AssetID: saved.AssetID, ConversationID: convID,
			SourceTool: source, ObservedAt: saved.UpdatedAt,
		}); err != nil {
			a.logger.Warn("findings: record asset observation", "err", err)
		}
	}
	return saved, nil
}

// FindingsDelete menghapus temuan proyek.
func (a *App) FindingsDelete(projectID, id string) error {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return err
	}
	return a.db.DeleteFinding(a.ctx, projectID, id)
}

// FindingsRender merender markdown template platform TANPA menulis
// file — untuk copy-to-clipboard UI.
func (a *App) FindingsRender(projectID, id, template string) (string, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return "", err
	}
	f, err := a.db.GetFinding(a.ctx, projectID, id)
	if err != nil {
		return "", err
	}
	return report.RenderFindingMarkdown(f, template)
}

// FindingsExport merender temuan ke markdown template platform dan
// menyimpannya di <proyek>/Reports/findings/; mengembalikan path.
func (a *App) FindingsExport(projectID, id, template string) (string, error) {
	entry, err := a.workspaceEntry(projectID)
	if err != nil {
		return "", err
	}
	f, err := a.db.GetFinding(a.ctx, projectID, id)
	if err != nil {
		return "", err
	}
	md, err := report.RenderFindingMarkdown(f, template)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(entry.Path, "Reports", "findings")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("findings: %w", err)
	}
	path := filepath.Join(dir,
		fmt.Sprintf("%s-%s-%s.md", time.Now().Format("20060102-150405"),
			sanitizeReportName(f.Title), f.ID))
	if err := os.WriteFile(path, []byte(md), 0o644); err != nil {
		return "", fmt.Errorf("findings: tulis %s: %w", path, err)
	}
	a.audit.Record(audit.EventReportExport, "findings_export", "", audit.Detail{
		"finding": f.ID, "template": template, "path": path,
	}, audit.OutcomeOk)
	return path, nil
}

// validateFinding validasi bentuk temuan di batas kepercayaan UI/agent.
func validateFinding(f store.Finding) error {
	if strings.TrimSpace(f.Title) == "" || strings.TrimSpace(f.Asset) == "" ||
		strings.TrimSpace(f.BodyMD) == "" {
		return fmt.Errorf("temuan: title, asset, dan body wajib diisi")
	}
	if !store.ValidFindingSeverity(f.Severity) {
		return fmt.Errorf("temuan: severity %q tidak dikenal", f.Severity)
	}
	if !store.ValidFindingConfidence(f.Confidence) {
		return fmt.Errorf("temuan: confidence %q tidak dikenal (low|medium|high)", f.Confidence)
	}
	if f.CVSSVector != "" && !cvss.Valid(f.CVSSVector) {
		return fmt.Errorf("temuan: cvss_vector tidak valid")
	}
	if f.VRTID != "" && !vrt.ValidID(f.VRTID) {
		return fmt.Errorf("temuan: vrt_id %q tidak ada di korpus VRT", f.VRTID)
	}
	if !json.Valid([]byte(f.Evidence)) {
		return fmt.Errorf("temuan: evidence harus JSON array")
	}
	return nil
}

// FindingSetState memindahkan state temuan sepanjang graf transisi sah
// (issue #23) — draft → submitted → triaged → resolved/duplicate/
// not_applicable, plus informative. Meta laporan (URL/id, bounty)
// ikut tersimpan. Transisi terminal tidak bisa dibatalkan.
func (a *App) FindingSetState(projectID, id, state, reportURL, reportID string, bounty int64, currency string) (store.Finding, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return store.Finding{}, err
	}
	f, err := a.db.UpdateFindingState(a.ctx, projectID, id, state,
		strings.TrimSpace(reportURL), strings.TrimSpace(reportID), bounty, strings.TrimSpace(currency))
	if err != nil {
		return store.Finding{}, err
	}
	a.audit.Record(audit.EventFindingState, "", "", audit.Detail{
		"finding": f.ID, "to": f.State, // isi laporan tidak direkam
	}, audit.OutcomeOk)
	return f, nil
}
