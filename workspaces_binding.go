package main

// Proyek multi-workspace (PLAN/08 post-MVP). Satu aplikasi, satu DB —
// tapi folder data (Results/Attachments per task) bisa lebih dari satu:
// percakapan yang terikat proyek menulis bukti file-nya di folder
// proyek, percakapan umum ("Tasks") tetap di workspace utama.
//
// Yang TIDAK diisolasi per proyek: DB (percakapan/task = baris dengan
// workspace_id) dan audit log (tetap sentral di workspace utama —
// jejaknya tidak pernah dibawa lari oleh folder proyek). Isolasi file
// bukti + report per klien tetap total.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/oklog/ulid/v2"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"agent1337/internal/audit"
	"agent1337/internal/store"
)

// settingWorkspaceList menyimpan registri proyek sebagai JSON array.
// Settings DB utama adalah satu-satunya tempat yang selalu terbuka,
// apa pun proyek yang aktif.
const settingWorkspaceList = "workspaces.list"

// WorkspaceEntry satu proyek yang terdaftar.
type WorkspaceEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// WorkspaceList mengembalikan daftar proyek terdaftar, urut nama.
func (a *App) WorkspaceList() ([]WorkspaceEntry, error) {
	list, err := a.loadWorkspaces()
	if err != nil {
		return nil, err
	}
	return list, nil
}

// loadWorkspaces membaca registri dari settings. Config rusak = daftar
// kosong (proyek hilang ≠ aplikasi rusak; user tinggal daftarkan lagi).
func (a *App) loadWorkspaces() ([]WorkspaceEntry, error) {
	return loadWorkspaceEntries(a.ctx, a.db)
}

// workspaceEntry mencari satu proyek terdaftar berdasarkan ID. Dipakai
// binding yang menerima projectID dari frontend sebelum menyentuh
// resource milik proyek (riwayat report, file report).
func (a *App) workspaceEntry(id string) (WorkspaceEntry, error) {
	list, err := a.loadWorkspaces()
	if err != nil {
		return WorkspaceEntry{}, err
	}
	for _, w := range list {
		if w.ID == id {
			return w, nil
		}
	}
	return WorkspaceEntry{}, fmt.Errorf("proyek %q tidak ditemukan", id)
}

// gatewayUnquote membuka pembungkus JSON string yang dipaksakan
// SettingsSave (nilai settings selalu JSON).
func gatewayUnquote(raw string) string {
	var s string
	if err := json.Unmarshal([]byte(raw), &s); err == nil {
		return s
	}
	return raw
}

// saveWorkspaces menulis registri kembali.
func (a *App) saveWorkspaces(list []WorkspaceEntry) error {
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return a.db.SetSetting(a.ctx, settingWorkspaceList, marshalSetting(string(b)))
}

// WorkspaceAdd membuka dialog pilih folder, mendaftarkannya sebagai
// proyek, dan menyiapkan layout foldernya. Folder di dalam workspace
// utama atau proyek lain ditolak — proyek bersarang membuat sweep
// housekeeping dan report menghitung bukti dua kali.
func (a *App) WorkspaceAdd() (*WorkspaceEntry, error) {
	path, err := wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Pilih folder proyek (Results & Attachments untuk klien/engagement ini)",
	})
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, nil // user cancel
	}
	entry, err := a.workspaceAddPath(path)
	if err != nil {
		return nil, err
	}
	return entry, nil
}

// workspaceAddPath adalah inti WorkspaceAdd tanpa dialog — jalur yang
// bisa dites. Nama proyek = nama folder.
func (a *App) workspaceAddPath(path string) (*WorkspaceEntry, error) {
	a.workspaceMu.Lock()
	defer a.workspaceMu.Unlock()
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	wsAbs, _ := filepath.Abs(a.workspace)
	if abs == wsAbs {
		return nil, fmt.Errorf("workspace utama tidak bisa didaftarkan sebagai proyek")
	}
	if within(abs, wsAbs) || within(wsAbs, abs) {
		return nil, fmt.Errorf("proyek tidak boleh bersarang dengan workspace utama: %s", abs)
	}
	list, err := a.loadWorkspaces()
	if err != nil {
		return nil, err
	}
	for _, w := range list {
		wAbs, _ := filepath.Abs(w.Path)
		if wAbs == abs {
			return nil, fmt.Errorf("folder ini sudah terdaftar sebagai proyek %q", w.Name)
		}
		if within(abs, wAbs) || within(wAbs, abs) {
			return nil, fmt.Errorf("proyek tidak boleh bersarang dengan proyek %q (%s)", w.Name, w.Path)
		}
	}
	if err := ensureWorkspaceLayoutApp(abs); err != nil {
		return nil, err
	}
	entry := WorkspaceEntry{ID: "ws_" + ulid.Make().String(), Name: filepath.Base(abs), Path: abs}
	list = append(list, entry)
	if err := a.saveWorkspaces(list); err != nil {
		return nil, err
	}
	a.audit.Record(audit.EventWorkspaceAdd, "", "", audit.Detail{
		"name": entry.Name, "path": entry.Path,
	}, audit.OutcomeOk)
	return &entry, nil
}

// within melapor apakah child berada di dalam (atau sama dengan) dir.
func within(child, dir string) bool {
	rel, err := filepath.Rel(dir, child)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, "..") && rel != "")
}

// WorkspaceRemove melepas proyek dari registri. Foldernya dan seluruh
// isinya TIDAK disentuh — percakapan yang masih menunjuk proyek ini
// kembali menulis di workspace utama (resolver tidak menemukan ID).
func (a *App) WorkspaceRemove(id string) error {
	a.workspaceMu.Lock()
	defer a.workspaceMu.Unlock()
	list, err := a.loadWorkspaces()
	if err != nil {
		return err
	}
	out := list[:0]
	var removed *WorkspaceEntry
	for _, w := range list {
		if w.ID == id {
			w := w
			removed = &w
			continue
		}
		out = append(out, w)
	}
	if removed == nil {
		return fmt.Errorf("proyek %q tidak ditemukan", id)
	}
	if err := a.saveWorkspaces(out); err != nil {
		return err
	}
	// Managed project folders keep their marker so startup reconciliation
	// can distinguish intentional detachment from interrupted creation.
	if m, ok := readManagedMarker(removed.Path); ok && m.ID == removed.ID {
		m.Status = managedMarkerDetached
		if err := writeManagedMarker(removed.Path, m); err != nil {
			a.logger.Warn("app: mark detached project", "project", id, "err", err)
		}
	}
	// Riwayat report milik proyek ini tidak akan pernah bisa diakses
	// lagi (binding memvalidasi proyek terdaftar), jadi hapus barisnya.
	// File report di disk TIDAK disentuh: WorkspaceRemove hanya melepas
	// registri, isi folder tetap milik user.
	pruned, err := a.db.DeleteReportsByProject(a.ctx, id)
	if err != nil {
		// Registri sudah berubah; kegagalan bersih-bersih tidak boleh
		// membuat proyek "gagal dihapus" padahal sudah tidak terdaftar.
		a.logger.Warn("app: delete report history", "project", id, "err", err)
	}
	// Scope program proyek (issue #21) ikut dibuang — tanpa proyek
	// terdaftar, scope itu tidak akan pernah bisa dimuat lagi.
	if err := a.db.DeleteSetting(a.ctx, "programs.scope."+id); err != nil {
		a.logger.Warn("app: delete project scope", "project", id, "err", err)
	}
	a.audit.Record(audit.EventWorkspaceRemove, "", "", audit.Detail{
		"name": removed.Name, "path": removed.Path, "reports": pruned,
	}, audit.OutcomeOk)
	return nil
}

// ensureWorkspaceLayoutApp menyiapkan struktur folder proyek — sama
// dengan layout workspace utama (main.go ensureWorkspaceLayout).
func ensureWorkspaceLayoutApp(root string) error {
	for _, dir := range []string{"", "audit", "Attachments", "Results", "logs"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			return fmt.Errorf("workspace: create %s: %w", dir, err)
		}
	}
	return nil
}

// workspaceForConversation me-resolve folder root proyek untuk satu
// percakapan. ok=false = percakapan umum / proyek tidak dikenal →
// pemanggil memakai workspace utama.
func (a *App) workspaceForConversation(convID string) (string, bool) {
	return workspaceRootForConversation(a.ctx, a.db, convID)
}

// projectWorkspaceFor resolves a project ID to its folder root (Playbook
// Runs without a conversation).
func (a *App) projectWorkspaceFor(projectID string) (string, bool) {
	return workspaceRootForProject(a.ctx, a.db, projectID)
}

// workspaceRootForConversation adalah inti resolver tanpa ketergantungan
// pada App: dipakai juga saat startup (main.go) sebelum bridge punya ctx.
func workspaceRootForConversation(ctx context.Context, db *store.DB, convID string) (string, bool) {
	if convID == "" {
		return "", false
	}
	conv, err := db.GetConversation(ctx, convID)
	if err != nil || conv.WorkspaceID == "" {
		return "", false
	}
	list, err := loadWorkspaceEntries(ctx, db)
	if err != nil {
		return "", false
	}
	for _, w := range list {
		if w.ID == conv.WorkspaceID {
			if _, err := os.Stat(w.Path); err == nil {
				return w.Path, true
			}
			return "", false
		}
	}
	return "", false
}

// workspaceRootForProject is the project-id form used by Run-backed tasks
// that have no conversation.
func workspaceRootForProject(ctx context.Context, db *store.DB, projectID string) (string, bool) {
	if projectID == "" {
		return "", false
	}
	list, err := loadWorkspaceEntries(ctx, db)
	if err != nil {
		return "", false
	}
	for _, w := range list {
		if w.ID == projectID {
			if _, err := os.Stat(w.Path); err == nil {
				return w.Path, true
			}
			return "", false
		}
	}
	return "", false
}

// loadWorkspaceEntries membaca registri proyek dari settings tanpa App
// (dipakai jalur startup dan resolver).
func loadWorkspaceEntries(ctx context.Context, db *store.DB) ([]WorkspaceEntry, error) {
	raw, ok, err := db.GetSetting(ctx, settingWorkspaceList)
	if err != nil {
		return nil, err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return []WorkspaceEntry{}, nil
	}
	var out []WorkspaceEntry
	if err := json.Unmarshal([]byte(gatewayUnquote(raw)), &out); err != nil {
		return []WorkspaceEntry{}, nil
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ============ workspace ============

// WorkspaceInfo mengembalikan info workspace untuk ditampilkan UI.
func (a *App) WorkspaceInfo() WorkspaceInfo {
	info := WorkspaceInfo{Path: a.workspace}
	if st, err := os.Stat(filepath.Join(a.workspace, "app.db")); err == nil {
		info.DbSizeBytes = st.Size()
	}
	return info
}

// WorkspaceInfo payload untuk WorkspaceInfo().
type WorkspaceInfo struct {
	Path        string `json:"path"`
	DbSizeBytes int64  `json:"dbSizeBytes"`
}

// WorkspaceOpen membuka path hasil artifact di file manager OS. Hanya
// path di dalam workspace utama yang boleh — file manager menerima
// argumen apa pun, jadi gerbangnya di sini. Untuk folder ROOT proyek
// (di luar workspace utama) pakai WorkspaceOpenRoot, yang memvalidasi
// lewat registri proyek, bukan lewat path bebas.
func (a *App) WorkspaceOpen(path string) error {
	rootReal, real, err := resolveCanonicalInsideRoot(a.workspace, path)
	if err != nil {
		return err
	}
	if samePath(real, rootReal) {
		return openInFileManager(real)
	}
	if real == "" {
		return fmt.Errorf("path tidak ada")
	}
	if _, err := os.Stat(real); err != nil {
		return fmt.Errorf("path tidak ada: %s", real)
	}
	return openInFileManager(real)
}

// WorkspaceOpenRoot membuka folder root proyek di file manager. ID-nya
// divalidasi terhadap registri — path tidak pernah diterima bebas dari
// frontend.
func (a *App) WorkspaceOpenRoot(id string) error {
	list, err := a.loadWorkspaces()
	if err != nil {
		return err
	}
	for _, w := range list {
		if w.ID == id {
			if _, err := os.Stat(w.Path); err != nil {
				return fmt.Errorf("folder proyek tidak ada: %s", w.Path)
			}
			return openInFileManager(w.Path)
		}
	}
	return fmt.Errorf("proyek %q tidak ditemukan", id)
}

// openInFileManager membuka folder di file manager OS.
func openInFileManager(abs string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", abs)
	case "darwin":
		cmd = exec.Command("open", abs)
	default:
		cmd = exec.Command("xdg-open", abs)
	}
	return cmd.Start()
}
