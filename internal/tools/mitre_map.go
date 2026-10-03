package tools

// mitre_map — pemetaan temuan percakapan ke teknik MITRE ATT&CK (M-E,
// PLAN/10 §2.4). Utility: membaca ConversationResults dari gateway
// (tool punya MitreID di manifest), menggabungkan status deteksi milik
// user, dan melaporkan coverage per teknik — "reuses the existing rating
// engine" dalam bentuk ringkas untuk konteks model.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

// MitreMap membuat tool `mitre_map`.
func MitreMap() *registry.Tool {
	return &registry.Tool{
		Name:        "mitre_map",
		Version:     "1.0.0",
		Category:    "analysis",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		Description: "Map the conversation's executed tools to MITRE ATT&CK techniques with their detection ratings: which techniques were emulated, which are rated detected/not_detected/unknown, which are unrated. Read-only.",
		Params:      []registry.Param{},
		Run:         runMitreMap,
	}
}

type mitreTechnique struct {
	Technique string   `json:"technique"`
	Name      string   `json:"name"`
	Tasks     []string `json:"tasks"`
	Detection string   `json:"detectionSummary"` // detected|mixed|not_detected|unknown|unrated
	Rated     int      `json:"rated"`
	Total     int      `json:"total"`
}

func runMitreMap(_ context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	results := conversationResults(in)
	if len(results) == 0 {
		return registry.Output{Summary: registry.SummarySpec{
			Tool:  "mitre_map",
			Notes: []string{"belum ada task dalam percakapan ini"},
		}}, nil
	}

	techniques := map[string]*mitreTechnique{}
	noMitre := []string{}
	for _, r := range results {
		tool, ok := registry.Get(r.Tool)
		if !ok || tool.MitreID == "" {
			noMitre = append(noMitre, r.Tool)
			continue
		}
		t, ok := techniques[tool.MitreID]
		if !ok {
			t = &mitreTechnique{Technique: tool.MitreID, Name: tool.MitreName}
			techniques[tool.MitreID] = t
		}
		t.Tasks = append(t.Tasks, r.TaskID)
		t.Total++
		switch r.Detection {
		case "detected", "not_detected", "unknown":
			t.Rated++
		}
	}

	// Detection summary per teknik.
	list := make([]*mitreTechnique, 0, len(techniques))
	for _, t := range techniques {
		detected := 0
		for _, r := range results {
			if tool, ok := registry.Get(r.Tool); ok && tool.MitreID == t.Technique && r.Detection == "detected" {
				detected++
			}
		}
		switch {
		case t.Rated == 0:
			t.Detection = "unrated"
		case detected == t.Total:
			t.Detection = "detected"
		case detected > 0:
			t.Detection = "mixed"
		case detected == 0 && t.Rated == t.Total:
			t.Detection = "not_detected"
		default:
			t.Detection = "unknown"
		}
		list = append(list, t)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Technique < list[j].Technique })

	unrated := 0
	for _, t := range list {
		if t.Detection == "unrated" {
			unrated++
		}
	}

	if wsPath, ok := in.Extra["workspace_path"].(string); ok && wsPath != "" {
		if err := os.MkdirAll(filepath.Join(wsPath, "Reports"), 0o755); err == nil {
			if b, err := json.MarshalIndent(map[string]any{
				"techniques": list, "noMitreTools": noMitre, "unratedTechniques": unrated,
			}, "", "  "); err == nil {
				p := filepath.Join(wsPath, "Reports", "mitre_map.json")
				if err := os.WriteFile(p, append(b, '\n'), 0o644); err != nil {
					ev.Log("warn", "tulis mitre_map.json: "+err.Error())
				} else {
					ev.Log("info", "detail: "+p)
				}
			}
		}
	}

	ev.Progress(1, 1)
	ev.Counter("techniques", int64(len(list)))
	ev.Counter("unrated", int64(unrated))

	rows := make([]registry.Row, 0, len(list))
	for _, t := range list {
		state := t.Detection
		if state == "unrated" {
			state = "unrated_technique"
		}
		rows = append(rows, registry.Row{Target: t.Technique, State: state,
			Detail: fmt.Sprintf("%s — %s (task: %s)", t.Name, t.Detection, strings.Join(t.Tasks, ", "))})
	}

	var samples []string
	for _, t := range list {
		samples = append(samples, fmt.Sprintf("%s %s [%s]", t.Technique, t.Name, t.Detection))
		if len(samples) >= 8 {
			break
		}
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "mitre_map", Status: "ok",
			Counters: map[string]int64{
				"techniques": int64(len(list)), "unrated": int64(unrated),
			},
			Samples: samples,
			Notes: []string{
				"teknik diambil dari manifest tool (MitreID) + status deteksi milik user — model tidak bisa mengubah rating",
				fmt.Sprintf("%d teknik belum dinilai — lengkapi di UI task detail untuk coverage penuh", unrated),
			},
		},
	}, nil
}
