package tools

// password_spray (spec #80, ticket #81): spraying kamus terbatas ke
// endpoint login JSON/API in-scope — metode password-major (satu
// password untuk semua user dulu, bukan bruteforce per-user), lockout-
// aware, combo-capped.
//
// Batas yang menentukan:
//   - TANPA ChainStates: kredensial yang ditemukan TIDAK BOLEH mengalir
//     otomatis ke tool lain (disiplin credential_exposed) — bukti ada
//     di baris, password DIREDAKSI (redactSecret), dan pemanfaatannya
//     adalah keputusan operator.
//   - Login URL adalah ParamURL — scope guard menegakkan in-scope.
//   - Lockout menghentikan sweep (row/note eksplisit) — hanya pada
//     respons GAGAL; respons sukses diperiksa lockout-nya lebih dulu.
//   - Kelas offensive (ADR 0001). Percobaan login gagal ADALAH metode —
//     state change yang disanksikan, dibatasi combo cap + interval.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// sprayLimits batas spraying.
const (
	spraySuccessDefault = int64(200)
	sprayTimeoutDefault = int64(300000)
)
const (
	sprayComboMax    = 500
	sprayIntervalMax = 10 * time.Second
	sprayTimeoutMax  = 600000
	sprayBodyMax     = 8 << 10
	sprayLinesMax    = 5000
)

// PasswordSpray mengembalikan definisi tool `password_spray`.
func PasswordSpray() *registry.Tool {
	return &registry.Tool{
		Name:      "password_spray",
		Version:   "0.1.0",
		Category:  "web",
		Kind:      registry.KindScanner,
		RiskLevel: registry.RiskHigh,
		Offensive: true, // kelas offensive (ADR 0001)
		InputKind: registry.InputNetwork,
		// SENGAJA tanpa ChainStates: baris tool ini berstate
		// exploitable/discovered — ChainStates kosong berarti legacy
		// live/open (chainStatesFor), JADI tidak ada state baris ini yang
		// cocok untuk dirantai konsumen. Kredensial tidak boleh mengalir
		// otomatis (disiplin credential_exposed).
		MitreID:     "T1110.003",
		MitreName:   "Brute Force: Password Spraying",
		Description: "Dictionary-bound password spraying against an in-scope JSON/API login endpoint, PASSWORD-MAJOR (one password across all users before the next — spraying, not per-user bruteforce). Users and passwords as attached files; the JSON body template carries {{user}}/{{pass}} slots; success = status-code match + optional body marker. Lockout-aware: a lockout response stops the sweep and is reported. A valid credential = one 'exploitable' row with the password REDACTED — attempts are counters, never rows, and found credentials never auto-chain. Combo cap 500. Offensive-class: scope-required and approval-gated.",
		Params: []registry.Param{
			{Name: "login_url", Type: registry.ParamURL, Required: true,
				Description: "In-scope login endpoint (JSON/API) — scope-guarded"},
			{Name: "users", Type: registry.ParamFile, Required: true,
				Description: "Username list, one per line (max 5000 lines)"},
			{Name: "passwords", Type: registry.ParamFile, Required: true,
				Description: "Password list, one per line (max 5000 lines)"},
			{Name: "body_template", Type: registry.ParamString, Required: true,
				Description: "JSON body template with {{user}} and {{pass}} slots, e.g. {\"u\":\"{{user}}\",\"p\":\"{{pass}}\"} (max 8 KB)"},
			{Name: "success_status", Type: registry.ParamInt, Min: i64(200), Max: i64(299), Default: spraySuccessDefault,
				Description: "HTTP status that marks a successful login"},
			{Name: "success_marker", Type: registry.ParamString,
				Description: "Optional body marker that must ALSO appear on success (e.g. \"dashboard\")"},
			{Name: "lockout_marker", Type: registry.ParamString, Default: "lock",
				Description: "Body substring that marks a LOCKOUT on a FAILED attempt — the sweep stops immediately when seen (success responses are checked first)"},
			{Name: "interval_ms", Type: registry.ParamInt, Min: i64(0), Max: i64(10000), Default: int64(200),
				Description: "Sleep between attempts"},
			{Name: "timeout_ms", Type: registry.ParamInt, Min: i64(5000), Max: i64(sprayTimeoutMax), Default: sprayTimeoutDefault,
				Description: "Kill the whole run after this many milliseconds"},
		},
		Run: runPasswordSpray,
	}
}

// readSprayList baca list user/password terbatas (baris non-kosong).
func readSprayList(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("baca list: %w", err)
	}
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if len(out) >= sprayLinesMax {
			break
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("list %s kosong", filepath.Base(path))
	}
	return out, nil
}

// renderSprayBody sisipkan {{user}}/{{pass}} — placeholders tak terpakai
// dibiarkan (template bebas), tapi hasil dibatasi.
func renderSprayBody(template, user, pass string) string {
	out := strings.ReplaceAll(template, "{{user}}", user)
	return strings.ReplaceAll(out, "{{pass}}", pass)
}

// singleURLEnumParam pembaca dua-tipe untuk param URL tunggal: gateway
// mengirim []string (ParamURL di-resolve finalizeURLs), jalur langsung
// mengirim string (pola jwtSingleTarget).
func singleURLEnumParam(params map[string]any, key string) string {
	switch v := params[key].(type) {
	case []string:
		if len(v) > 0 {
			return strings.TrimSpace(v[0])
		}
	case string:
		return strings.TrimSpace(v)
	}
	return ""
}

func runPasswordSpray(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	loginURL := singleURLEnumParam(in.Params, "login_url")
	tpl := strParam(in.Params, "body_template", "")
	if tpl == "" {
		return registry.Output{}, fmt.Errorf("body_template wajib — JSON body dengan slot {{user}}/{{pass}}")
	}
	if len(tpl) > sprayBodyMax {
		return registry.Output{}, fmt.Errorf("template %d byte melebihi batas %d", len(tpl), sprayBodyMax)
	}
	users, err := readSprayList(strParam(in.Params, "users", ""))
	if err != nil {
		return registry.Output{}, err
	}
	passwords, err := readSprayList(strParam(in.Params, "passwords", ""))
	if err != nil {
		return registry.Output{}, err
	}
	combos := len(users) * len(passwords)
	if combos > sprayComboMax {
		return registry.Output{}, fmt.Errorf("kombinasi %d melebihi cap %d — perkecil list (spraying dictionary-bound, bukan bruteforce)", combos, sprayComboMax)
	}

	successStatus, _ := in.Params["success_status"].(int64)
	if successStatus == 0 {
		successStatus = spraySuccessDefault
	}
	successMarker := strParam(in.Params, "success_marker", "")
	lockoutMarker := strParam(in.Params, "lockout_marker", "lock")
	interval, _ := in.Params["interval_ms"].(int64)
	intervalDur := time.Duration(interval) * time.Millisecond
	if intervalDur > sprayIntervalMax {
		return registry.Output{}, fmt.Errorf("interval %d ms melebihi batas %d", interval, int(sprayIntervalMax.Milliseconds()))
	}
	timeoutMS := int64(sprayTimeoutDefault)
	if t, ok := in.Params["timeout_ms"].(int64); ok {
		timeoutMS = t
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	client := &http.Client{Timeout: fetchTimeoutPerReq}
	attempts, found, lockouts := 0, 0, 0
	stopped := ""

	// PASSWORD-MAJOR: satu password untuk semua user dulu — pola
	// spraying yang menyebar beban lockout, bukan bruteforce per-user.
	for _, pass := range passwords {
		for _, user := range users {
			if runCtx.Err() != nil {
				break
			}
			if attempts >= sprayComboMax {
				// Invariant guard: kombinasi sudah ditolak di atas bila
				// melebihi cap — jalur ini membela double-count bila daftar
				// berubah di antara pemeriksaan.
				stopped = fmt.Sprintf("combo cap %d tercapai", sprayComboMax)
				break
			}
			body := renderSprayBody(tpl, user, pass)
			req, reqErr := http.NewRequestWithContext(runCtx, http.MethodPost, loginURL, strings.NewReader(body))
			if reqErr != nil {
				return registry.Output{}, reqErr
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("User-Agent", "agent1337-sim/0.1")
			resp, reqErr := client.Do(req)
			attempts++
			if reqErr != nil {
				ev.Log("warn", fmt.Sprintf("%s/%s: %v", user, redactSecret(pass), reqErr))
			} else {
				respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
				resp.Body.Close()
				respText := string(respBody)
				success := resp.StatusCode == int(successStatus) &&
					(successMarker == "" || strings.Contains(respText, successMarker))
				if success {
					found++
					// Pemeriksaan lockout DILEWATI untuk respons sukses:
					// marker default ("lock") bisa cocok substring pada
					// body sukses (block/unlock) — sukses dulu, lockout
					// hanya pada respons gagal.
					ev.Row(registry.Row{
						Target: loginURL,
						State:  "exploitable",
						Detail: sanitizeDetail(fmt.Sprintf("kredensial valid: %s / %s", user, redactSecret(pass))),
						Extra: extraJSON(map[string]any{
							"user": user, "password": redactSecret(pass),
							"status": resp.StatusCode, "attempt": attempts,
							"technique": "T1110.003",
						}),
					})
					ev.Counter("found", 1)
				} else if lockoutMarker != "" && strings.Contains(respText, lockoutMarker) {
					lockouts++
					stopped = fmt.Sprintf("LOCKOUT terdeteksi pada %s (attempt %d) — sweep dihentikan", user, attempts)
					ev.Row(registry.Row{
						Target: loginURL,
						State:  "discovered",
						Detail: sanitizeDetail(stopped),
						Extra: extraJSON(map[string]any{
							"user": user, "attempt": attempts, "lockout": true,
						}),
					})
					break
				}
			}
			ev.Counter("attempts", 1)
			if attempts%25 == 0 {
				ev.Progress(int64(attempts), int64(combos))
			}
			if intervalDur > 0 {
				select {
				case <-runCtx.Done():
				case <-time.After(intervalDur):
				}
			}
		}
		if stopped != "" || runCtx.Err() != nil {
			break
		}
	}
	// Counter lockouts total di sini; attempts SUDAH di-emit per attempt
	// (Counter adalah tambah — emit dobel = ledger 2x).
	ev.Counter("lockouts", int64(lockouts))

	notes := []string{
		fmt.Sprintf("spray selesai: %d attempt, %d kredensial valid, %d lockout", attempts, found, lockouts),
		"kredensial TIDAK dirantai otomatis — pemanfaatan adalah keputusan operator",
	}
	if stopped != "" {
		notes = append(notes, "dihentikan lebih awal: "+stopped)
	}

	return registry.Output{Summary: registry.SummarySpec{
		Tool:   "password_spray",
		Status: "ok",
		Counters: map[string]int64{
			"attempts": int64(attempts), "found": int64(found), "lockouts": int64(lockouts),
		},
		Notes: notes,
	}}, nil
}
