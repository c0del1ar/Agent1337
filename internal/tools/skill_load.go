package tools

// skill_load — memuat isi satu skill proyek (playbook) ke konteks.
//
// System prompt hanya memuat INDEX skill (nama + satu baris deskripsi).
// Isi penuhnya baru masuk lewat tool ini, saat model memutuskan skill
// itu relevan. Pola progressive disclosure ini yang membuat katalog
// playbook bisa tumbuh tanpa membebani setiap giliran.
//
// Tool ini utility/RiskInfo: ia hanya membaca berkas markdown dari
// folder `.skills/` di root workspace/proyek yang disuntikkan gateway
// lewat Extra ("skill_roots"). Tool tidak pernah menerima path dari
// model — nama skill divalidasi dan dicari di root yang sudah ditentukan.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"agent1337/internal/registry"
	"agent1337/internal/skills"
)

// SkillLoad mengembalikan definisi tool `skill_load`.
func SkillLoad() *registry.Tool {
	return &registry.Tool{
		Name:      "skill_load",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		InputKind: registry.InputNone,
		Description: "Load a project playbook (skill) by name and return its full instructions. " +
			"Call it before improvising whenever the SKILLS index in your context lists a skill that matches the job — " +
			"the body contains the team's established procedure, checks, and reporting format. " +
			"Loading the same skill twice in one turn is wasteful; the body stays in the conversation.",
		Params: []registry.Param{
			{Name: "name", Type: registry.ParamString, Required: true,
				Description: "Skill name exactly as listed in the SKILLS index"},
		},
		Run: runSkillLoad,
	}
}

func runSkillLoad(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	name := strings.TrimSpace(rawStringParam(in.Params, "name"))
	if name == "" {
		return registry.Output{}, errors.New("name wajib diisi")
	}
	roots := skillRoots(in)
	if len(roots) == 0 {
		return registry.Output{}, errors.New("skill_load tidak tersedia: tidak ada workspace aktif")
	}
	// Opt-in/out user: skill yang dinonaktifkan tidak pernah dimuat —
	// set di-inject gateway dari settings (kebijakan user, bukan model).
	if disabled, ok := in.Extra["skills_disabled"].(map[string]bool); ok && disabled[name] {
		return registry.Output{}, fmt.Errorf("skill %q dinonaktifkan user — aktifkan kembali di Settings → Skills", name)
	}
	s, body, err := skills.Load(roots, name)
	if err != nil {
		return registry.Output{}, err
	}
	// Path sengaja tidak dikirim: konteks model tidak pernah memuat path
	// filesystem nyata (aturan yang sama dengan lampiran), dan isi skill
	// sudah cukup untuk dipakai.
	payload, _ := json.Marshal(map[string]any{
		"name":        s.Name,
		"description": s.Description,
		"content":     body,
	})
	summary := registry.SummarySpec{
		Tool:     "skill_load",
		Status:   "ok",
		Counters: map[string]int64{"chars": int64(len([]rune(body)))},
		Notes:    []string{string(payload)},
	}
	if s.Description != "" {
		summary.Samples = []string{fmt.Sprintf("%s: %s", s.Name, s.Description)}
	}
	return registry.Output{Summary: summary}, nil
}

// skillRoots membaca daftar root yang disuntikkan gateway.
func skillRoots(in registry.Input) []string {
	if in.Extra == nil {
		return nil
	}
	v, _ := in.Extra["skill_roots"].([]string)
	return v
}
