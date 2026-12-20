package tools

// finding_retest — verifikasi ulang temuan (P1 core-gaps): jalankan lagi
// source_tool temuan dengan snapshot params task asal lewat gateway (scope/
// mode/gate tetap berlaku), catat hasil di finding_retests, dan opsional
// transisi state temuan lewat edge yang sah. Closure di-inject gateway ke
// Extra["finding_retest"].

import (
	"context"
	"errors"
	"strings"

	"agent1337/internal/registry"
)

var errRetestUnavailable = errors.New(
	"finding_retest is unavailable here — open a conversation inside a project first",
)

var findingRetestStates = []string{
	"submitted", "triaged", "resolved", "duplicate", "not_applicable", "informative",
}

// FindingRetest mengembalikan definisi tool `finding_retest`.
func FindingRetest() *registry.Tool {
	return &registry.Tool{
		Name:      "finding_retest",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		InputKind: registry.InputNone,
		Description: "Re-verify a finding by re-running its original source tool with the saved params snapshot through the gateway (same scope guard, mode, and approval gate). " +
			"Records the outcome (verified, not_reproduced, inconclusive) in the retest history. " +
			"Optionally pass to_state to move the finding across a valid lifecycle edge (e.g. draft -> submitted after verified).",
		Params: []registry.Param{
			{Name: "finding_id", Type: registry.ParamString, Required: true, Description: "Finding id (f_…)"},
			{Name: "note", Type: registry.ParamString, Description: "Optional note stored with the retest result"},
			{Name: "to_state", Type: registry.ParamEnum, Enum: findingRetestStates,
				Description: "Optional target state; applied only when the transition from the current state is valid"},
		},
		Run: runFindingRetest,
	}
}

func runFindingRetest(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	if in.Extra == nil {
		return registry.Output{}, errRetestUnavailable
	}
	fn, _ := in.Extra["finding_retest"].(registry.FindingRetestFunc)
	if fn == nil {
		return registry.Output{}, errRetestUnavailable
	}
	id := strings.TrimSpace(strParam(in.Params, "finding_id", ""))
	if id == "" {
		return registry.Output{}, errParamWajib("finding_id")
	}
	note := strings.TrimSpace(strParam(in.Params, "note", ""))
	toState := strings.ToLower(strings.TrimSpace(strParam(in.Params, "to_state", "")))
	out, err := fn(ctx, id, note, toState)
	if err != nil {
		return registry.Output{}, err
	}
	fields := map[string]any{
		"finding_id": out.FindingID,
		"tool":       out.Tool,
		"task_id":    out.TaskID,
		"result":     out.Result,
		"note":       out.Note,
		"state":      out.State,
	}
	counters := map[string]int64{"retested": 1}
	if out.Result == "verified" {
		counters["verified"] = 1
	}
	notes := []string{"Retest result: " + out.Result + "."}
	if out.Note != "" {
		notes = append(notes, out.Note)
	}
	if out.State != "" {
		notes = append(notes, "Finding state is now: "+out.State+".")
	}
	return registry.Output{Summary: browserSummarySpec("finding_retest", fields, counters, notes)}, nil
}
