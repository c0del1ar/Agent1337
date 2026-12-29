package main

// Binding Skills (opt-in/out + usage): daftar skill yang ditemukan di
// root workspace + proyek terdaftar, saklar enable/disable per nama
// (settings skills.disabled — kebijakan user, tidak bisa ditulis
// model), jumlah pemakaian dari audit (tool.invoke skill_load), dan
// aksi buka folder skill di file manager OS.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent1337/internal/agent"
	"agent1337/internal/audit"
	"agent1337/internal/skills"
)

// SkillInfo satu baris daftar skill untuk UI.
type SkillInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Source: "workspace" atau nama proyek pemilik root tempat skill
	// ditemukan.
	Source  string `json:"source"`
	Path    string `json:"path"`
	Enabled bool   `json:"enabled"`
	// LoadCount berapa kali skill_load memuat skill ini (dari audit).
	LoadCount int64 `json:"loadCount"`
}

type ChatSkillInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ChatSkills lists enabled skill references available to the composer.
func (a *App) ChatSkills(conversationID, workspaceID string) ([]ChatSkillInfo, error) {
	roots := a.gateway.RootsFor(conversationID)
	if conversationID == "" && workspaceID != "" {
		workspaces, err := a.loadWorkspaces()
		if err != nil {
			return nil, err
		}
		for _, workspace := range workspaces {
			if workspace.ID == workspaceID {
				roots = append([]string{workspace.Path}, roots...)
				break
			}
		}
	}
	catalog, err := agent.AvailableChatSkills(a.ctx, a.db, conversationID, roots)
	if err != nil {
		return nil, err
	}
	result := make([]ChatSkillInfo, 0, len(catalog))
	for _, skill := range catalog {
		result = append(result, ChatSkillInfo{Name: skill.Name, Description: skill.Description})
	}
	return result, nil
}

// skillRootsAll menyusun root prioritas untuk listing: setiap proyek
// dulu (urut nama), workspace utama terakhir — sama dengan semantik
// RootsFor percakapan proyek; nama duplikat = root terdahulu menang.
func (a *App) skillRootsAll() ([]skills.Skill, error) {
	list, err := a.loadWorkspaces()
	if err != nil {
		return nil, err
	}
	roots := make([]string, 0, len(list)+1)
	labels := map[string]string{}
	for _, w := range list {
		roots = append(roots, w.Path)
		labels[w.Path] = w.Name
	}
	if a.workspace != "" {
		roots = append(roots, a.workspace)
		labels[a.workspace] = "workspace"
	}
	var all []skills.Skill
	seen := map[string]bool{}
	for _, r := range roots {
		for _, sk := range skills.Discover([]string{r}) {
			if seen[sk.Name] {
				continue
			}
			seen[sk.Name] = true
			src := labels[sk.Dir]
			if src == "" {
				src = filepath.Base(sk.Dir)
			}
			sk.Dir = src // Dir dipakai sebagai label sumber di UI
			all = append(all, sk)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	return all, nil
}

// skillsLoadCount membaca audit sekali dan menghitung pemakaian per
// nama skill (detail args.skill). Bound 10k baris terakhir — cukup
// untuk indikator, bukan statistik resmi.
func (a *App) skillsLoadCount() (map[string]int64, error) {
	rows, err := a.db.QueryContext(a.ctx, `
		SELECT detail FROM audit
		WHERE event = 'tool.invoke' AND tool = 'skill_load'
		ORDER BY rowid DESC LIMIT 10000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var detail string
		if err := rows.Scan(&detail); err != nil {
			return nil, err
		}
		// Kolom detail menyimpan baris audit utuh ({"ts",...,"detail":
		// {"args":{...}}}) — args ada di dalamnya, bukan di root.
		var d struct {
			Detail struct {
				Args struct {
					Name string `json:"name"`
				} `json:"args"`
			} `json:"detail"`
		}
		if json.Unmarshal([]byte(detail), &d) == nil && d.Detail.Args.Name != "" {
			out[d.Detail.Args.Name]++
		}
	}
	return out, rows.Err()
}

// SkillsList daftar skill + status enable + pemakaian.
func (a *App) SkillsList() ([]SkillInfo, error) {
	all, err := a.skillRootsAll()
	if err != nil {
		return nil, err
	}
	raw, ok, err := a.db.GetSetting(a.ctx, skills.SettingDisabled)
	if err != nil {
		return nil, err
	}
	disabled := map[string]bool{}
	if ok {
		disabled = skills.ParseDisabled(raw)
	}
	counts, err := a.skillsLoadCount()
	if err != nil {
		return nil, err
	}
	out := make([]SkillInfo, 0, len(all))
	for _, sk := range all {
		out = append(out, SkillInfo{
			Name:        sk.Name,
			Description: sk.Description,
			Source:      sk.Dir,
			Path:        sk.Path,
			Enabled:     !disabled[sk.Name],
			LoadCount:   counts[sk.Name],
		})
	}
	return out, nil
}

// SkillsToggle mengubah status satu skill. Nilai settings ditulis
// lewat SettingsSave (audit settings.change otomatis).
func (a *App) SkillsToggle(name string, enabled bool) ([]SkillInfo, error) {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		return nil, fmt.Errorf("nama skill kosong")
	}
	all, err := a.skillRootsAll()
	if err != nil {
		return nil, err
	}
	known := false
	for _, sk := range all {
		if sk.Name == name {
			known = true
			break
		}
	}
	if !known {
		return nil, fmt.Errorf("skill %q tidak ditemukan", name)
	}
	raw, _, err := a.db.GetSetting(a.ctx, skills.SettingDisabled)
	if err != nil {
		return nil, err
	}
	disabled := skills.ParseDisabled(raw)
	if enabled {
		delete(disabled, name)
	} else {
		disabled[name] = true
	}
	list := make([]string, 0, len(disabled))
	for n := range disabled {
		list = append(list, n)
	}
	sort.Strings(list)
	b, _ := json.Marshal(list)
	if _, err := a.SettingsSave(map[string]string{
		skills.SettingDisabled: marshalSetting(string(b)),
	}); err != nil {
		return nil, err
	}
	return a.SkillsList()
}

// SkillsOpenFolder membuka folder .skills (workspace, atau folder skill
// tertentu) di file manager OS. Folder workspace dibuat bila belum ada.
func (a *App) SkillsOpenFolder(path string) error {
	target := ""
	if strings.TrimSpace(path) != "" {
		// Reveal folder skill spesifik: validasi milik root yang dikenal.
		all, err := a.skillRootsAll()
		if err != nil {
			return err
		}
		for _, sk := range all {
			if sk.Path == path {
				target = filepath.Dir(sk.Path)
				break
			}
		}
		if target == "" {
			return fmt.Errorf("path bukan folder skill yang dikenal")
		}
	} else {
		target = filepath.Join(a.workspace, skills.DirName)
		if err := os.MkdirAll(target, 0o755); err != nil {
			return err
		}
	}
	a.audit.Record(audit.EventSettingsChange, "skills_open_folder", "", audit.Detail{
		"path": target,
	}, audit.OutcomeOk)
	return openInFileManager(target)
}
