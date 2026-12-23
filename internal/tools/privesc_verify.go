package tools

// privesc_verify (spec #75, ticket #78): verifikasi lintas privilege/
// data pada target web in-scope — jawaban atas "ini baru bug discovered
// atau sudah exploitable?" (GLOSSARY dua tingkat, ADR 0003).
//
// Dua kind verifikasi:
//   - exposure: GET URL kandidat file sensitif, pindai body dengan
//     pola rahasia yang dikenal (APP_KEY, DB_PASSWORD, PRIVATE KEY...).
//     Pola ketemu → exploitable dengan bukti yang DIREDAKSI (nama pola
//     + 4 karakter pertama nilai — nilai penuh tidak pernah masuk
//     konteks model, §3).
//   - auth-bypass: route ter-gate diakses DENGAN session low-priv
//     (auth profile proyek) dan TANPA session → 2xx dengan session +
//     non-2xx anonim = crossing terbukti; 2xx keduanya = route tidak
//     ter-gate (discovered); non-2xx dengan session = discovered.
//
// Verifikasi berhenti di proof (ADR 0003): tidak ada persistence, tidak
// ada state change di target, tidak ada eksekusi. Kelas offensive.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// kindExposure nama kind pertama (dipakai di pesan).
const (
	kindExposure   = "exposure"
	kindAuthBypass = "auth-bypass"
)

// fetchTimeoutPerReq timeout per request verifikasi.
const fetchTimeoutPerReq = 15 * time.Second

// verifyBodyMax batas body yang dipindai.
const verifyBodyMax = 512 << 10

// secretPattern satu pola rahasia yang dikenal: nama + regex.
type secretPattern struct {
	name string
	re   *regexp.Regexp
}

// secretPatterns pola rahasia umum di file kredensial/exposure — nama
// dilaporkan, NILAI tidak pernah masuk konteks model (diredaksi).
var secretPatterns = []secretPattern{
	{name: "APP_KEY", re: regexp.MustCompile(`(?i)APP_KEY\s*[=:]\s*(\S{8,})`)},
	{name: "DB_PASSWORD", re: regexp.MustCompile(`(?i)DB_PASSWORD\s*[=:]\s*(\S{4,})`)},
	{name: "DB_USERNAME", re: regexp.MustCompile(`(?i)DB_USERNAME\s*[=:]\s*(\S{4,})`)},
	{name: "AWS_ACCESS_KEY_ID", re: regexp.MustCompile(`(?i)AWS_ACCESS_KEY_ID\s*[=:]\s*(\S{8,})`)},
	{name: "PRIVATE_KEY", re: regexp.MustCompile(`(?i)(-----BEGIN [A-Z ]*PRIVATE KEY-----)`)},
	{name: "API_TOKEN", re: regexp.MustCompile(`(?i)(API_TOKEN|API_KEY)\s*[=:]\s*(\S{8,})`)},
	{name: "MAIL_PASSWORD", re: regexp.MustCompile(`(?i)MAIL_PASSWORD\s*[=:]\s*(\S{4,})`)},
	{name: "JWT_SECRET", re: regexp.MustCompile(`(?i)JWT_SECRET\s*[=:]\s*(\S{8,})`)},
}

// redactSecret nilai rahasia → 4 rune pertama + ellipsis (rune-safe;
// nilai pendek tetap sebagian terbuka — cukup untuk membuktikan pola,
// tidak cukup untuk dipakai). Nilai tanpa materi ("present") apa adanya.
func redactSecret(val string) string {
	r := []rune(val)
	if len(r) <= 1 {
		return val
	}
	cut := 4
	if len(r) < cut {
		cut = len(r) - 1
	}
	return string(r[:cut]) + "…"
}

// findSecretPatterns fungsi MURNI: body → nama pola + nilai REDAKSI
// (4 rune pertama). Kosong = tidak ada rahasia yang dikenali.
func findSecretPatterns(body string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range secretPatterns {
		m := p.re.FindStringSubmatch(body)
		if m == nil || seen[p.name] {
			continue
		}
		seen[p.name] = true
		val := "present"
		if len(m) > 1 && m[len(m)-1] != "" {
			val = m[len(m)-1]
		}
		out = append(out, p.name+"("+redactSecret(val)+")")
	}
	return out
}

// PrivescVerify mengembalikan definisi tool `privesc_verify`.
func PrivescVerify() *registry.Tool {
	return &registry.Tool{
		Name:       "privesc_verify",
		Version:    "0.1.0",
		Category:   "web",
		Kind:       registry.KindScanner,
		RiskLevel:  registry.RiskHigh,
		Offensive:  true, // kelas offensive (ADR 0001)
		InputKind:  registry.InputNetwork,
		MaxTargets: 64,
		// Hanya crossing TERBUKTI yang rantai-able.
		ChainStates: []string{"exploitable"},
		MitreID:     "T1552",
		MitreName:   "Unsecured Credentials",
		Description: "Verify whether a discovered web candidate actually crosses a privilege or data boundary — the two-tier answer (GLOSSARY): 'discovered' vs 'exploitable'. Kinds: exposure (fetch the candidate URL and scan for known credential patterns — proof names the pattern, value redacted) and auth-bypass (reach the gated route WITH the project's low-privilege auth profile and WITHOUT any session; 2xx-with-session + blocked-anonymous = crossing proven). Verification stops at proof: no persistence, no state changes on the target (ADR 0003). Chain probe candidates via task:<id>.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamURL, Required: true,
				Description: "Candidate URLs to verify (exposed-file URLs or gated routes) — chain probe candidates via task:<id>"},
			{Name: "kind", Type: registry.ParamEnum, Required: true,
				Enum:        []string{"exposure", "auth-bypass"},
				Description: "Verification recipe: exposure (fetch + credential-pattern scan) or auth-bypass (gated route with low-priv session vs anonymous)"},
			authProfileParam(),
			{Name: "timeout_ms", Type: registry.ParamInt, Min: i64(5000), Max: i64(300000), Default: int64(120000),
				Description: "Kill the whole run after this many milliseconds"},
		},
		Run: runPrivescVerify,
	}
}

func runPrivescVerify(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, err := urlParams(in.Params, "targets")
	if err != nil {
		return registry.Output{}, err
	}
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong — chain kandidat via task:<id> atau isi URL")
	}
	kind := strParam(in.Params, "kind", "")
	switch kind {
	case "exposure", "auth-bypass":
	default:
		return registry.Output{}, fmt.Errorf("kind %q tidak dikenal (%s|%s)", kind, kindExposure, kindAuthBypass)
	}

	// Auth profile (untuk auth-bypass): kontrak helper auth (issue #28) —
	// requireAuthResolved menolak task recovery pasca-restart secara
	// jujur (extra tidak dipersist), bukan jalan anonim diam-diam.
	if err := requireAuthResolved(in); err != nil {
		return registry.Output{}, err
	}
	authHdr, hasAuth := authHeaderFromExtra(in.Extra)
	if kind == "auth-bypass" && !hasAuth {
		return registry.Output{}, fmt.Errorf("kind auth-bypass butuh auth_profile low-privilege terdaftar di proyek — daftarkan di panel Scope")
	}

	timeoutMS := int64(120000)
	if t, ok := in.Params["timeout_ms"].(int64); ok {
		timeoutMS = t
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()
	// Redirect TIDAK diikuti: route ter-gate paling umum adalah
	// "302 -> /login" — kalau redirect diikuti, respons final 200 akan
	// membaca gate itu sebagai "tidak ter-gate" (false negative).
	// Status RESPONS PERTAMA yang dinilai, untuk kedua permintaan.
	client := &http.Client{
		Timeout: fetchTimeoutPerReq,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	exploitable, discovered := 0, 0
	for i, target := range targets {
		if runCtx.Err() != nil {
			break
		}
		var state, detail, technique, evidence string
		switch kind {
		case kindExposure:
			state, detail, technique, evidence = verifyExposure(runCtx, client, target)
		case kindAuthBypass:
			state, detail, technique, evidence = verifyAuthBypass(runCtx, client, target, authHdr)
		}
		if state == "exploitable" {
			exploitable++
		} else {
			discovered++
		}
		ev.Row(registry.Row{
			Target: target, State: state, Detail: sanitizeDetail(detail),
			Extra: extraJSON(map[string]any{
				"kind": kind, "technique": technique,
				"evidence": sanitizeDetail(evidence), "seq": i + 1,
			}),
		})
		ev.Counter("verified", 1)
		if state == "exploitable" {
			ev.Counter("exploitable", 1)
		} else {
			ev.Counter("discovered", 1)
		}
	}

	return registry.Output{Summary: registry.SummarySpec{
		Tool:   "privesc_verify",
		Status: "ok",
		Counters: map[string]int64{
			"targets": int64(len(targets)), "discovered": int64(discovered), "exploitable": int64(exploitable),
		},
		Notes: []string{
			fmt.Sprintf("verifikasi %s: %d exploitable / %d discovered — verifikasi berhenti di proof (ADR 0003)", kind, exploitable, discovered),
		},
	}}, nil
}

// ioReadBounded baca body dengan batas.
func ioReadBounded(r io.Reader, max int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, max))
}

// verifyExposure GET kandidat + pindai pola rahasia. 200 + pola =
// exploitable; 200 tanpa pola = discovered (file terbuka tapi tidak
// dikenali isinya); non-200 = discovered (tidak bisa membuktikan).
func verifyExposure(ctx context.Context, client *http.Client, url string) (state, detail, technique, evidence string) {
	technique = "T1552.001"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "discovered", fmt.Sprintf("kandidat %s: request gagal: %v", kindExposure, err), technique, ""
	}
	req.Header.Set("User-Agent", "agent1337-sim/0.1")
	resp, err := client.Do(req)
	if err != nil {
		return "discovered", fmt.Sprintf("kandidat %s: fetch gagal: %v — tidak bisa membuktikan", kindExposure, err), technique, ""
	}
	defer resp.Body.Close()
	body, err := ioReadBounded(resp.Body, verifyBodyMax)
	if err != nil || resp.StatusCode != http.StatusOK {
		return "discovered", fmt.Sprintf("kandidat %s: status %d — tidak bisa membuktikan crossing", kindExposure, resp.StatusCode), technique, ""
	}
	patterns := findSecretPatterns(string(body))
	if len(patterns) == 0 {
		return "discovered", fmt.Sprintf("%s terbuka (%d) tapi tidak ada pola rahasia dikenali — tidak ada crossing data yang dibuktikan", url, resp.StatusCode), technique, ""
	}
	return "exploitable",
		fmt.Sprintf("%s TERBUKA dan membocorkan kredensial: %s — crossing data terbukti (nilai direaksi)", url, strings.Join(patterns, ", ")),
		technique, strings.Join(patterns, ", ")
}

// verifyAuthBypass route ter-gate: DENGAN session low-priv vs ANONIM.
// 2xx dengan session + non-2xx anonim = crossing terbukti.
func verifyAuthBypass(ctx context.Context, client *http.Client, url string, authHdr registry.AuthHeader) (state, detail, technique, evidence string) {
	technique = "T1078"
	doGet := func(withSession bool) (int, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("User-Agent", "agent1337-sim/0.1")
		if withSession && authHdr.Name != "" {
			req.Header.Set(authHdr.Name, authHdr.Value)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		_, _ = ioReadBounded(resp.Body, 64<<10)
		return resp.StatusCode, nil
	}

	withStatus, errWith := doGet(true)
	if errWith != nil {
		return "discovered", fmt.Sprintf("route %s dengan session gagal: %v — tidak bisa membuktikan", url, errWith), technique, ""
	}
	anonStatus, errAnon := doGet(false)
	if errAnon != nil {
		return "discovered", fmt.Sprintf("route %s anonim gagal: %v — tidak bisa membuktikan", url, errAnon), technique, ""
	}
	withOK := withStatus >= 200 && withStatus < 300
	// Anonim ter-blok: 401/403, ATAU redirect ke login (301/302/303/307/
	// 308) — respons pertama, karena redirect tidak diikuti.
	anonBlocked := anonStatus == http.StatusUnauthorized || anonStatus == http.StatusForbidden ||
		(anonStatus >= 300 && anonStatus < 400)

	switch {
	case withOK && anonBlocked:
		return "exploitable",
			fmt.Sprintf("route %s ter-gate (anonim %d) TETAPI terjangkau session low-priv (%d) — eskalasi privilege terbukti", url, anonStatus, withStatus),
			technique, fmt.Sprintf("session=%d anon=%d", withStatus, anonStatus)
	case withOK:
		return "discovered", fmt.Sprintf("route %s 2xx untuk session DAN anonim (%d) — tidak ter-gate, tidak ada crossing", url, anonStatus), technique, ""
	default:
		return "discovered", fmt.Sprintf("route %s tidak terjangkau session low-priv (%d) — crossing tidak terbukti", url, withStatus), technique, ""
	}
}
