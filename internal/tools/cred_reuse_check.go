package tools

// cred_reuse_check (spec #87, ticket #90): inti lateral movement —
// SATU pasangan kredensial divalidasi lintas daftar endpoint auth
// in-scope ("same credential, many doors"). Door yang terbuka =
// `exploitable` (crossing terbukti, password direaksi); door tertutup =
// `discovered`. ADR 0006: ini POST login read-only — bukan eksekusi di
// host lain. Kredensial via ParamFile operator-curated; tanpa
// ChainStates (disiplin kredensial). Kelas offensive (ADR 0001).

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// reuseLimits batas verifikasi reuse.
const (
	reuseDoorsMax       = 64
	reuseCredsMax       = 20
	reuseSuccessDefault = int64(200)
	reuseTimeoutDefault = int64(120000)
	reuseTimeoutMax     = int64(300000)
	reuseBodyMax        = 64 << 10
)

// CredReuseCheck mengembalikan definisi tool `cred_reuse_check`.
func CredReuseCheck() *registry.Tool {
	return &registry.Tool{
		Name:       "cred_reuse_check",
		Version:    "0.1.0",
		Category:   "web",
		Kind:       registry.KindScanner,
		RiskLevel:  registry.RiskHigh,
		Offensive:  true, // kelas offensive (ADR 0001)
		InputKind:  registry.InputNetwork,
		MaxTargets: reuseDoorsMax,
		MitreID:    "T1078",
		MitreName:  "Valid Accounts",
		// SENGAJA tanpa ChainStates: kredensial tidak mengalir otomatis.
		Description: "The lateral essence: validate up to 20 credential pairs (operator-curated attachment) across a list of in-scope HTTP auth endpoints — same credential, many doors. A door that opens = 'exploitable' row with the password REDACTED; a closed door = 'discovered'. Success detection mirrors password_spray (status match + optional body marker). Read-only POSTs to login endpoints; no execution, no state change beyond the login attempt itself (ADR 0006). Offensive-class: scope-required and approval-gated.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamURL, Required: true,
				Description: "In-scope login endpoints (JSON/API), comma separated or task:<id> chained"},
			{Name: "creds", Type: registry.ParamFile, Required: true,
				Description: "Credential pairs, one user:pass per line, \"att:<attachment_id>\" (max 20 pairs) — each pair is tested against EVERY door"},
			{Name: "success_status", Type: registry.ParamInt, Min: i64(200), Max: i64(299), Default: reuseSuccessDefault,
				Description: "HTTP status that marks a successful login"},
			{Name: "success_marker", Type: registry.ParamString,
				Description: "Optional body marker that must ALSO appear on success (e.g. \"dashboard\")"},
			{Name: "timeout_ms", Type: registry.ParamInt, Min: i64(5000), Max: i64(reuseTimeoutMax), Default: reuseTimeoutDefault,
				Description: "Kill the whole run after this many milliseconds"},
		},
		Run: runCredReuseCheck,
	}
}

func runCredReuseCheck(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, err := urlParams(in.Params, "targets")
	if err != nil {
		return registry.Output{}, err
	}
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong — endpoint auth in-scope wajib")
	}
	targetsTruncated := len(targets) > reuseDoorsMax
	if targetsTruncated {
		targets = targets[:reuseDoorsMax]
	}
	credPath, _ := in.Params["creds"].(string)
	if credPath == "" {
		return registry.Output{}, fmt.Errorf("creds wajib — lampirkan file kredensial (att:<attachment_id>)")
	}
	raw, err := os.ReadFile(credPath)
	if err != nil {
		return registry.Output{}, fmt.Errorf("baca kredensial: %w", err)
	}
	creds := parseSSHCredLines(string(raw))
	if len(creds) == 0 {
		return registry.Output{}, fmt.Errorf("file kredensial tidak berisi pasangan user:pass")
	}
	credsTruncated := len(creds) > reuseCredsMax
	if credsTruncated {
		creds = creds[:reuseCredsMax]
	}

	successStatus, _ := in.Params["success_status"].(int64)
	if successStatus == 0 {
		successStatus = reuseSuccessDefault
	}
	successMarker := strParam(in.Params, "success_marker", "")

	timeoutMS := reuseTimeoutDefault
	if t, ok := in.Params["timeout_ms"].(int64); ok {
		timeoutMS = t
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	client := &http.Client{Timeout: fetchTimeoutPerReq}
	attempts, exploitable, discovered := 0, 0, 0
	for _, door := range targets {
		for _, cred := range creds {
			if runCtx.Err() != nil {
				break
			}
			attempts++
			user, pass := cred[0], cred[1]
			body := fmt.Sprintf(`{"u":%q,"p":%q}`, user, pass)
			req, reqErr := http.NewRequestWithContext(runCtx, http.MethodPost, door, strings.NewReader(body))
			if reqErr != nil {
				return registry.Output{}, reqErr
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("User-Agent", "agent1337-sim/0.1")
			resp, reqErr := client.Do(req)
			if reqErr != nil {
				ev.Row(registry.Row{
					Target: door, State: "error",
					Detail: sanitizeDetail(fmt.Sprintf("%s / %s: unreachable — %v", user, redactSecret(pass), reqErr)),
					Extra:  extraJSON(map[string]any{"user": user, "door": door, "technique": "T1078"}),
				})
				ev.Counter("attempts", 1)
				ev.Counter("errors", 1)
				continue
			}
			respBody, _ := io.ReadAll(io.LimitReader(resp.Body, reuseBodyMax))
			resp.Body.Close()
			if resp.StatusCode == int(successStatus) &&
				(successMarker == "" || strings.Contains(string(respBody), successMarker)) {
				exploitable++
				ev.Row(registry.Row{
					Target: door,
					State:  "exploitable",
					Detail: sanitizeDetail(fmt.Sprintf("kredensial valid di door ini: %s / %s", user, redactSecret(pass))),
					Extra: extraJSON(map[string]any{
						"user": user, "password": redactSecret(pass),
						"status": resp.StatusCode, "technique": "T1078",
					}),
				})
				ev.Counter("exploitable", 1)
			} else {
				discovered++
				ev.Row(registry.Row{
					Target: door, State: "discovered",
					Detail: sanitizeDetail(fmt.Sprintf("%s / %s: door tertutup (%d)", user, redactSecret(pass), resp.StatusCode)),
					Extra:  extraJSON(map[string]any{"user": user, "technique": "T1078"}),
				})
				ev.Counter("discovered", 1)
			}
			ev.Counter("attempts", 1)
		}
	}

	notes := []string{
		fmt.Sprintf("cred reuse: %d attempt, %d door terbuka (kredensial tidak mengalir otomatis — disiplin kredensial)", attempts, exploitable),
		"password direaksi di semua baris — pemanfaatan adalah keputusan operator",
	}
	if targetsTruncated || credsTruncated {
		notes = append(notes, "input dipotong: targets cap=64 / creds cap=20")
	}
	if attempts < len(targets)*len(creds) {
		notes = append(notes, fmt.Sprintf("run berhenti di attempt %d dari %d — sebagian door tidak terverifikasi", attempts, len(targets)*len(creds)))
	}

	return registry.Output{Summary: registry.SummarySpec{
		Tool:   "cred_reuse_check",
		Status: "ok",
		Counters: map[string]int64{
			"attempts": int64(attempts), "exploitable": int64(exploitable), "discovered": int64(discovered),
		},
		Notes: notes,
	}}, nil
}
