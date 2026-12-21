package gateway

// Jembatan graf aset persisten + ledger coverage + retest temuan (P1
// core-gaps). Semua closure terikat proyek percakapan; tool hanya
// menerima AssetDraft/CoverageDraft/arg retest — tidak mengenal store.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"agent1337/internal/audit"
	"agent1337/internal/registry"
	"agent1337/internal/store"
)

func (g *Gateway) graphExtras(ctx context.Context, convID, wsID string) map[string]any {
	return map[string]any{
		"asset_upsert": registry.AssetUpsertFunc(func(a registry.AssetDraft) (registry.AssetSummary, error) {
			row, err := g.db.UpsertAsset(ctx, store.Asset{
				ProjectID: wsID, Kind: a.Kind, Value: a.Value,
				Host: a.Host, IP: a.IP, Service: a.Service, Tech: a.Tech, MetaJSON: a.MetaJSON,
			})
			if err != nil {
				g.record(audit.EventAssetUpsert, "asset_upsert", "", audit.Detail{"kind": a.Kind}, audit.OutcomeError)
				return registry.AssetSummary{}, err
			}
			if _, err := g.db.RecordAssetObservation(ctx, store.AssetObservation{
				ProjectID: wsID, AssetID: row.ID, ConversationID: convID,
				SourceTool: "asset_upsert", ObservedAt: row.LastSeen,
			}); err != nil {
				g.log.Warn("gateway: record asset observation", "tool", "asset_upsert", "err", err)
			}
			g.record(audit.EventAssetUpsert, "asset_upsert", "", audit.Detail{"kind": row.Kind, "value": row.Value}, audit.OutcomeOk)
			return assetSummaryOf(row), nil
		}),
		"asset_list": registry.AssetListFunc(func(kind string, limit int) ([]registry.AssetSummary, error) {
			rows, err := g.db.ListAssets(ctx, wsID, limit)
			if err != nil {
				return nil, err
			}
			kind = strings.ToLower(strings.TrimSpace(kind))
			out := make([]registry.AssetSummary, 0, len(rows))
			for _, r := range rows {
				if kind != "" && r.Kind != kind {
					continue
				}
				out = append(out, assetSummaryOf(r))
			}
			return out, nil
		}),
		"coverage_mark": registry.CoverageMarkFunc(func(c registry.CoverageDraft) (registry.CoverageSummary, error) {
			row, err := g.db.UpsertCoverage(ctx, store.CoverageEntry{
				ProjectID: wsID, Asset: c.Asset, Technique: c.Technique,
				Status: c.Status, Note: c.Note, SourceTool: c.SourceTool, TaskID: c.TaskID,
			})
			if err != nil {
				g.record(audit.EventCoverageMark, "coverage_mark", "", audit.Detail{"asset": c.Asset, "technique": c.Technique}, audit.OutcomeError)
				return registry.CoverageSummary{}, err
			}
			g.record(audit.EventCoverageMark, "coverage_mark", "", audit.Detail{
				"asset": row.Asset, "technique": row.Technique, "status": row.Status,
			}, audit.OutcomeOk)
			return coverageSummaryOf(row), nil
		}),
	}
}

func assetSummaryOf(a store.Asset) registry.AssetSummary {
	return registry.AssetSummary{
		ID: a.ID, Kind: a.Kind, Value: a.Value, Host: a.Host, IP: a.IP,
		Service: a.Service, Tech: a.Tech, FirstSeen: a.FirstSeen, LastSeen: a.LastSeen,
	}
}

func coverageSummaryOf(c store.CoverageEntry) registry.CoverageSummary {
	return registry.CoverageSummary{
		ID: c.ID, Asset: c.Asset, Technique: c.Technique, Status: c.Status,
		Note: c.Note, SourceTool: c.SourceTool, UpdatedAt: c.UpdatedAt,
	}
}

// findingRetestFor membangun closure finding_retest: mencari task asal
// dari snapshot (source_tool + task_seq), menjalankannya ulang lewat
// gateway (scope/mode/gate berlaku sama), mengklasifikasikan hasil dari
// counter/summary, menyimpan riwayat, dan (opsional) transisi state
// hanya bila edge-nya sah.
func (g *Gateway) findingRetestFor(convID, wsID string) func(context.Context, string, string, string) (registry.RetestOutcome, error) {
	return func(ctx context.Context, findingID, note, toState string) (registry.RetestOutcome, error) {
		f, err := g.db.GetFinding(ctx, wsID, strings.TrimSpace(findingID))
		if err != nil {
			return registry.RetestOutcome{}, err
		}
		toolName := strings.TrimSpace(f.SourceTool)
		if toolName == "" {
			return registry.RetestOutcome{}, errors.New("finding_retest: finding tidak punya source_tool")
		}
		params, origTask, err := g.retestParams(ctx, f, toolName)
		if err != nil {
			return registry.RetestOutcome{}, err
		}
		out := registry.RetestOutcome{FindingID: f.ID, Tool: toolName, State: f.State}
		res := g.Execute(ctx, toolName, params, convID, nil)
		out.TaskID = res.TaskID
		result := store.RetestInconclusive
		switch res.Status {
		case "rejected", "error":
			result = store.RetestInconclusive
			if note == "" {
				note = res.Error
			}
		case "pending_confirmation":
			// Task diparkir gate: retest belum berjalan. Catat sebagai
			// inconclusive dengan catatan agar model tahu menunggu approval.
			result = store.RetestInconclusive
			if note == "" {
				note = "task menunggu persetujuan user (gate)"
			}
		default:
			if res.Status == "ok" && res.TaskID == "" {
				// Utility path (finding_retest hanya untuk tool scanner;
				// tapi kalau source_tool ternyata utility, klasifikasi dari summary).
				result = classifyRetest(res.Summary, origTask)
			} else {
				spec, err2 := g.waitRetestTask(ctx, res.TaskID)
				if err2 != nil {
					return registry.RetestOutcome{}, err2
				}
				result = classifyRetest(&spec, origTask)
				if fmt.Sprint(spec.Status) == "failed" {
					result = store.RetestInconclusive
				}
			}
		}
		out.Result = result
		out.Note = note
		if _, err := g.db.InsertFindingRetest(ctx, store.FindingRetest{
			FindingID: f.ID, ProjectID: wsID, TaskID: out.TaskID, Tool: toolName, Result: result, Note: note,
		}); err != nil {
			return registry.RetestOutcome{}, err
		}
		if toState != "" {
			toState = strings.TrimSpace(toState)
			if store.ValidFindingTransition(f.State, toState) {
				updated, err := g.db.UpdateFindingState(ctx, wsID, f.ID, toState, f.PlatformReportURL, f.PlatformReportID, f.BountyAmount, f.Currency)
				if err != nil {
					return registry.RetestOutcome{}, err
				}
				out.State = updated.State
			} else {
				out.Note = strings.TrimSpace(out.Note + fmt.Sprintf(" (state %s → %s tidak sah; state tidak diubah)", f.State, toState))
			}
		}
		g.record(audit.EventFindingRetest, "finding_retest", out.TaskID, audit.Detail{
			"findingId": f.ID, "tool": toolName, "result": result, "state": out.State,
		}, audit.OutcomeOk)
		return out, nil
	}
}

// retestParams menemukan task asal temuan dan snapshot params-nya.
// Prioritas: referensi "task:<id>" di evidence (yang ditulis model saat
// finding_create), lalu task terbaru di percakapan asal yang memakai
// source_tool sama.
func (g *Gateway) retestParams(ctx context.Context, f store.Finding, toolName string) (map[string]any, *store.Task, error) {
	var orig *store.Task
	var ev []string
	if strings.TrimSpace(f.Evidence) != "" {
		_ = json.Unmarshal([]byte(f.Evidence), &ev)
	}
	for _, ref := range ev {
		ref = strings.TrimSpace(ref)
		if !strings.HasPrefix(ref, "task:") {
			continue
		}
		id := strings.TrimSpace(strings.TrimPrefix(ref, "task:"))
		if t, err := g.db.GetTask(ctx, id); err == nil {
			orig = &t
			break
		}
	}
	var candidates []store.Task
	if f.ConversationID != "" {
		rows, err := g.db.ListTasksByConversation(ctx, f.ConversationID, 50)
		if err == nil {
			candidates = append(candidates, rows...)
		}
	}
	if len(candidates) == 0 {
		rows, err := g.db.ListTasks(ctx, 100)
		if err == nil {
			candidates = rows
		}
	}
	if orig == nil {
		for i := range candidates {
			if candidates[i].Tool == toolName && candidates[i].ConversationID != nil && *candidates[i].ConversationID == f.ConversationID {
				orig = &candidates[i]
				break
			}
		}
	}
	if orig == nil {
		for i := range candidates {
			if candidates[i].Tool == toolName {
				orig = &candidates[i]
				break
			}
		}
	}
	if orig == nil {
		return nil, nil, fmt.Errorf("finding_retest: task asal untuk tool %q tidak ditemukan", toolName)
	}
	params := map[string]any{}
	if strings.TrimSpace(orig.Params) != "" {
		if err := json.Unmarshal([]byte(orig.Params), &params); err != nil {
			return nil, nil, fmt.Errorf("finding_retest: params task asal bukan JSON: %w", err)
		}
	}
	return params, orig, nil
}

func (g *Gateway) waitRetestTask(ctx context.Context, taskID string) (registry.SummarySpec, error) {
	if taskID == "" {
		return registry.SummarySpec{}, errors.New("finding_retest: task id kosong")
	}
	spec, _, err := g.TaskSummary(ctx, taskID)
	return spec, err
}

// classifyRetest menilai hasil retest dari counter/summary task baru.
func classifyRetest(spec *registry.SummarySpec, orig *store.Task) string {
	if spec == nil {
		return store.RetestInconclusive
	}
	if spec.Status == "failed" || spec.Status == "canceled" || spec.Status == "paused" {
		return store.RetestInconclusive
	}
	if spec.Status == "pending_confirmation" || spec.Status == "queued" || spec.Status == "running" {
		return store.RetestInconclusive
	}
	hits := int64(0)
	for _, k := range []string{"confirmed", "findings", "vulnerable", "hits", "matched"} {
		if v := spec.Counters[k]; v > 0 {
			hits += v
		}
	}
	if hits > 0 {
		return store.RetestVerified
	}
	if spec.Status == "completed" || spec.Status == "completed_with_errors" || spec.Status == "ok" || spec.Status == "" {
		if spec.Counters["errors"] > 0 && len(spec.Counters) <= 2 {
			return store.RetestInconclusive
		}
		return store.RetestNotReproduced
	}
	return store.RetestInconclusive
}
