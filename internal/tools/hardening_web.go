package tools

// hardening_web — pemeriksaan header keamanan + flag cookie untuk target
// web yang user tentukan (M-D, PLAN/10 §2.3). DEFENSIF: membaca response,
// tidak pernah mengirim payload serangan (beda dengan web_vuln_probe).
// Satu GET per target — bukan scanning agresif.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// webHeaderChecks: header yang diharapkan + artinya.
var webHeaderChecks = []struct {
	Header string
	Why    string
}{
	{"Strict-Transport-Security", "memaksa HTTPS (HSTS)"},
	{"Content-Security-Policy", "membatasi sumber eksekusi script"},
	{"X-Content-Type-Options", "nilai nosniff: cegah MIME sniffing"},
	{"X-Frame-Options", "cegah clickjacking (deny/sameorigin)"},
	{"Referrer-Policy", "batas kebocoran referrer"},
	{"Permissions-Policy", "batas akses API browser"},
}

// HardeningWeb membuat tool `hardening_web`.
func HardeningWeb() *registry.Tool {
	return &registry.Tool{
		Name:        "hardening_web",
		Version:     "1.0.0",
		Category:    "hardening",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		Description: "Check security headers and cookie flags on user-defined web targets (defensive): HSTS, CSP, X-Content-Type-Options, X-Frame-Options, Referrer-Policy, Permissions-Policy, plus Secure/HttpOnly/SameSite cookie flags. One GET per target; no attack payloads.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamURL, Required: true,
				Description: "Target URL(s), http(s)://host/ (user-defined)"},
		},
		Run: runHardeningWeb,
	}
}

func runHardeningWeb(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	urls, err := urlParams(in.Params, "targets")
	if err != nil {
		return registry.Output{}, err
	}
	if len(urls) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	if len(urls) > 32 {
		urls = urls[:32]
	}

	client := &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("terlalu banyak redirect")
			}
			return nil
		},
	}

	missTotal := int64(0)
	for i, target := range urls {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		ev.Progress(int64(i), int64(len(urls)))

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			ev.Row(registry.Row{Target: target, State: "error", Detail: err.Error()})
			continue
		}
		req.Header.Set("User-Agent", "Agent1337-hardening/1.0")
		resp, err := client.Do(req)
		if err != nil {
			ev.Row(registry.Row{Target: target, State: "error", Detail: err.Error()})
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		resp.Body.Close()
		_ = body

		for _, hc := range webHeaderChecks {
			v := strings.TrimSpace(resp.Header.Get(hc.Header))
			switch {
			case v != "":
				ev.Row(registry.Row{Target: target, State: "pass",
					Detail: fmt.Sprintf("%s: %s", hc.Header, truncateFor(v, 80))})
			case target == "" || (hc.Header == "Strict-Transport-Security" && !strings.HasPrefix(target, "https://")):
				ev.Row(registry.Row{Target: target, State: "skip",
					Detail: hc.Header + " tidak relevan untuk plain HTTP"})
				missTotal++
			default:
				ev.Row(registry.Row{Target: target, State: "fail",
					Detail: fmt.Sprintf("%s tidak ada — %s", hc.Header, hc.Why)})
				missTotal++
			}
		}

		// Cookie flags.
		for _, ck := range resp.Cookies() {
			var missing []string
			if !ck.Secure {
				missing = append(missing, "Secure")
			}
			if !ck.HttpOnly {
				missing = append(missing, "HttpOnly")
			}
			if ck.SameSite == http.SameSiteDefaultMode || ck.SameSite == 0 {
				missing = append(missing, "SameSite")
			}
			if len(missing) > 0 {
				ev.Row(registry.Row{Target: target, State: "warn",
					Detail: fmt.Sprintf("cookie %q tanpa: %s", ck.Name, strings.Join(missing, ", "))})
			} else {
				ev.Row(registry.Row{Target: target, State: "pass",
					Detail: fmt.Sprintf("cookie %q flags lengkap", ck.Name)})
			}
		}

		if !strings.HasPrefix(target, "https://") {
			ev.Row(registry.Row{Target: target, State: "warn",
				Detail: "target beroperasi tanpa HTTPS — semua header keamanan bisa dihapus di jaringan"})
		}
	}
	ev.Progress(1, 1)
	ev.Counter("missing_headers", missTotal)

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "hardening_web", Status: "ok",
			Counters: map[string]int64{"targets": int64(len(urls)), "missing_headers": missTotal},
			Notes: []string{
				"defensive: satu GET per target, tanpa payload serangan",
				"headers hilang = fail dengan remediasi; cookie tanpa flag = warn",
			},
		},
		Artifacts: []registry.ArtifactRef{},
	}, nil
}
