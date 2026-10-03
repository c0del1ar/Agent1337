package tools

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent1337/internal/registry"
)

// ReadInput mengembalikan tool U1 `read_input` — utility sinkron.
// Isi file TIDAK dikirim ke model; hanya metadata + sampel 5 baris (R5).
func ReadInput() *registry.Tool {
	return &registry.Tool{
		Name:        "read_input",
		Version:     "1.0.0",
		Category:    "utility",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputFile,
		Description: "Inspect a user-attached target file: entry count and a short sample. Use before scanning to confirm the input.",
		Params: []registry.Param{
			{Name: "attachment_id", Type: registry.ParamString, Required: true,
				Description: "ID of the attached target file"},
		},
		Run: runReadInput,
	}
}

func runReadInput(_ context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	id, _ := in.Params["attachment_id"].(string)
	var att *registry.AttachmentFile
	for i := range in.Attachments {
		if in.Attachments[i].ID == id {
			att = &in.Attachments[i]
			break
		}
	}
	if att == nil {
		return registry.Output{}, fmt.Errorf("attachment %s tidak ditemukan pada giliran ini", id)
	}

	f, err := os.Open(att.Path)
	if err != nil {
		return registry.Output{}, fmt.Errorf("baca attachment: %w", err)
	}
	defer f.Close()

	var lines int
	var sample []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		lines++
		if len(sample) < 5 {
			sample = append(sample, truncateStr(line, 100))
		}
	}
	if err := sc.Err(); err != nil {
		return registry.Output{}, fmt.Errorf("baca attachment: %w", err)
	}

	summary := map[string]any{
		"attachment_id": att.ID,
		"filename":      att.Filename,
		"entries":       lines,
		"sample":        sample,
	}
	b, _ := json.Marshal(summary)
	ev.Log("info", fmt.Sprintf("read_input: %s · %d entries", att.Filename, lines))
	return registry.Output{Summary: registry.SummarySpec{
		Tool:  "read_input",
		Notes: []string{string(b)}, // payload kecil → dikirim sebagai note terstruktur
	}}, nil
}

// ListResults mengembalikan tool U2 `list_results`.
func ListResults() *registry.Tool {
	return &registry.Tool{
		Name:        "list_results",
		Version:     "1.0.0",
		Category:    "utility",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		Description: "List artifacts produced by previous tasks in this conversation.",
		Run:         runListResults,
	}
}

func runListResults(_ context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	results := conversationResults(in)
	if len(results) == 0 {
		return registry.Output{Summary: registry.SummarySpec{
			Tool:  "list_results",
			Notes: []string{"no tasks yet in this conversation"},
		}}, nil
	}
	sort.Slice(results, func(i, j int) bool { return results[i].TaskID < results[j].TaskID })
	b, _ := json.Marshal(results)
	return registry.Output{Summary: registry.SummarySpec{
		Tool:    "list_results",
		Samples: samplesFromResults(results, 20),
		Notes:   []string{string(b)},
	}}, nil
}

func conversationResults(in registry.Input) []registry.ConversationResults {
	if in.Extra == nil {
		return nil
	}
	v, _ := in.Extra["results"].([]registry.ConversationResults)
	return v
}

func samplesFromResults(results []registry.ConversationResults, max int) []string {
	var out []string
	for _, r := range results {
		if len(out) >= max {
			break
		}
		out = append(out, fmt.Sprintf("%s · %s · %s", r.TaskID, r.Tool, r.Status))
	}
	return out
}

// WorkspaceInfo mengembalikan tool U3 `workspace_info`.
func WorkspaceInfo() *registry.Tool {
	return &registry.Tool{
		Name:        "workspace_info",
		Version:     "1.0.0",
		Category:    "utility",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		Description: "Show workspace info: path and database size.",
		Run:         runWorkspaceInfo,
	}
}

func runWorkspaceInfo(_ context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	path := ""
	dbSize := int64(0)
	if in.Extra != nil {
		path, _ = in.Extra["workspace_path"].(string)
		if v, ok := in.Extra["db_size_bytes"].(int64); ok {
			dbSize = v
		}
	}
	payload, _ := json.Marshal(map[string]any{
		"workspace_path": filepath.Clean(path),
		"db_size_bytes":  dbSize,
	})
	return registry.Output{Summary: registry.SummarySpec{
		Tool:  "workspace_info",
		Notes: []string{string(payload)},
	}}, nil
}

func truncateStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
