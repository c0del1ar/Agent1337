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

// FindingsSave menyimpan temuan (id kosong = insert, terisi = update).
// Validasi sama dengan jalur agent (severity/cvss/vrt), jadi UI tidak
// bisa menyimpan nilai yang tool tolak.
func (a *App) FindingsSave(projectID string, f store.Finding) (store.Finding, error) {
	if _, err := a.workspaceEntry(projectID); err != nil {
		return store.Finding{}, err
	}
	f.ProjectID = projectID // terikat pemanggil, bukan payload
	if f.Evidence == "" {
		f.Evidence = "[]"
	}
	if err := validateFinding(f); err != nil {
		return store.Finding{}, err
	}
	if f.ID == "" {
		return a.db.InsertFinding(a.ctx, f)
	}
	// Update: field kosong UI dianggap "hapus nilai" (beda kontrak
	// finding_update milik model) — UI mengirim form lengkap.
	if err := a.db.UpdateFinding(a.ctx, f); err != nil {
		return store.Finding{}, err
	}
	return a.db.GetFinding(a.ctx, projectID, f.ID)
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
