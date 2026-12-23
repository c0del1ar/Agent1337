package tools

// ssti_eval — konfirmasi server-side template injection + identifikasi
// engine (T4).
//
// EKSPLOITASI NATIVE, BOUNDED (DESIGN/SECURITY.md §8):
//   - RiskLevel=high → gate manifest M-A (persetujuan user per task).
//   - Payload DIBANGUN tool: aritmetika polos (a*b) dengan operand acak
//     per-run di 8 keluarga sintaks template. TIDAK ADA ekspresi yang bisa
//     mengeksekusi perintah / membaca file — bukan relay payload RCE,
//     tanpa eskalasi (no RCE escalation).
//   - Konfirmasi berlapis: DUA pasangan operand independen harus keduanya
//     menghasilkan produk di body, dan ekspresi mentah harus TIDAK muncul
//     (refleksi mentah ditolak). Produk 7–8 digit dari operand acak tidak
//     plausible muncul kebetulan (FP-kelas baseline tanpa request ekstra).
//   - Setelah konfirmasi: satu probe pemersempit engine (hanya keluarga
//     {{ }}: jinja2 string-repeat vs twig/nunjucks koersi numerik).
//   - Cap request keras per target; berhenti pada keluarga pertama yang
//     terkonfirmasi (bukan enumerasi menyeluruh).

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"agent1337/internal/registry"
)

const (
	// sstiMaxReqPerTarget: anggaran request per target. Bagian yang
	// DIJAMIN muat (TestSSTIEvalCapCoversFullPass menjaga sinkron):
	//
	//	matriks satu param (semua keluarga, 2 pair)  2 x 8 = 16
	//	probe engine (keluarga {{ }})                1
	//	---------------------------------------------------
	//	total                                        17
	//
	// Cap 80 memberi ruang 4 param penuh (64) + sisa; cap membatasi
	// trafik (anti-spam), bukan menjamin enumerasi — server kebal
	// berhenti saat cap. Urutan tetap (slice, bukan map) → deterministik.
	sstiMaxReqPerTarget = 80

	// sstiReserve: anggaran yang DIPESAN untuk probe engine setelah
	// konfirmasi — tanpa reserve, hit di ujung anggaran selalu gugur.
	sstiReserve = 2
)

// sstiFamily satu keluarga sintaks template. tmpl membangun payload dari
// sepasang operand; engine = label best-effort bila pemersempitan tidak
// dijalankan.
type sstiFamily struct {
	label  string
	engine string
	tmpl   func(a, b int) string
}

// sstiFamilies: 8 keluarga sintaks — urutan tetap (determinisme),
// termurah/terumum dulu. Semua hanya aritmetika polos.
var sstiFamilies = []sstiFamily{
	{"curly", "jinja2/twig/nunjucks ({{ }})", func(a, b int) string {
		return fmt.Sprintf("{{%d*%d}}", a, b)
	}},
	{"spring", "spring-el (${{ }})", func(a, b int) string {
		return fmt.Sprintf("${{%d*%d}}", a, b)
	}},
	{"dollar", "jsp-el/freemarker/mako (${ })", func(a, b int) string {
		return fmt.Sprintf("${%d*%d}", a, b)
	}},
	{"erb", "erb/ejs (<%= %>)", func(a, b int) string {
		return fmt.Sprintf("<%%= %d*%d %%>", a, b)
	}},
	{"hash", "thymeleaf/ruby (#{ })", func(a, b int) string {
		return fmt.Sprintf("#{%d*%d}", a, b)
	}},
	{"smarty", "smarty ({ })", func(a, b int) string {
		return fmt.Sprintf("{%d*%d}", a, b)
	}},
	{"razor", "razor (@())", func(a, b int) string {
		return fmt.Sprintf("@(%d*%d)", a, b)
	}},
	{"velocity", "velocity (#set)", func(a, b int) string {
		return fmt.Sprintf("#set($x=%d*%d)$x", a, b)
	}},
}

// SSTIEval membuat tool `ssti_eval`.
func SSTIEval() *registry.Tool {
	return &registry.Tool{
		Name:        "ssti_eval",
		Version:     "1.0.0",
		Category:    "web",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskHigh,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1190",
		MitreName:   "Exploit Public-Facing Application",
		ChainStates: []string{"confirmed", "engine"},
		MaxTargets:  exploitMaxTargets,
		Description: "Confirm server-side template injection on user-approved URLs with plain arithmetic canaries (random operands) across 8 template syntax families ({{ }}, ${{ }}, ${ }, <%= %>, #{ }, { }, @(), velocity #set); a family confirms only when two independent operand pairs both evaluate and the raw expression never appears. Then narrows the engine ({{ }} family: jinja2 vs twig/nunjucks). Arithmetic only — no RCE payloads, no escalation; hard request cap per target. Requires user approval.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamURL, Required: true,
				Description: "Target URL(s), http(s)://host/path?param=value (user-defined targets only); may reference a previous task with task:<task_id>"},
			{Name: "params", Type: registry.ParamString, Default: "",
				Description: "Comma-separated injection points (query parameter names) to focus on; names not present in the URL are added as new query params. Default: every query param in the URL (max 8)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(8000), Min: i64(500), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
		},
		Run: runSSTIEval,
	}
}

// sstiResult satu baris artifact ssti_eval.jsonl.
type sstiResult struct {
	Target   string `json:"target"`
	Param    string `json:"param,omitempty"`
	Family   string `json:"family,omitempty"`
	Engine   string `json:"engine,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	Requests int    `json:"requests"`
	Note     string `json:"note,omitempty"`
}

type sstiOutcome struct {
	result   sstiResult
	rows     []registry.Row
	counters map[string]int64
}

// sstiOperands: 4 operand acak per-run (1000..9999) — pasangan 1
// (ops[0],ops[1]) dan pasangan 2 (ops[2],ops[3]). Produk 7–8 digit:
// angka sepanjang itu tidak plausible muncul kebetulan di halaman.
func sstiOperands() [4]int {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	var out [4]int
	for i := 0; i < 4; i++ {
		n := binary.BigEndian.Uint32(raw[i*4:])
		out[i] = 1000 + int(n%9000)
	}
	// Pastikan pasangan kedua benar-benar berbeda (independen).
	if out[2] == out[0] && out[3] == out[1] {
		out[2] = 1000 + (out[2]-1000+1)%9000
	}
	return out
}

func runSSTIEval(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	urls, err := exploitTargets(in.Params, ev)
	if err != nil {
		return registry.Output{}, err
	}
	if len(urls) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	focus := exploitFocusParams(strParam(in.Params, "params", ""))

	timeoutMs := intParam(in.Params, "timeout_ms", 8000)
	if timeoutMs < 500 {
		timeoutMs = 500
	}
	if timeoutMs > 30000 {
		timeoutMs = 30000
	}
	client := newExploitClient()
	client.h.Timeout = time.Duration(timeoutMs) * time.Millisecond

	counters := map[string]int64{}
	var results []sstiResult
	var samples []string
	for i, target := range urls {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		ev.Progress(int64(i), int64(len(urls)))
		oc := sstiEvalOne(ctx, client, target, focus, sstiOperands())
		for k, v := range oc.counters {
			counters[k] += v
			ev.Counter(k, v)
		}
		for _, r := range oc.rows {
			ev.Row(r)
		}
		results = append(results, oc.result)
		if oc.result.Family != "" && len(samples) < 20 {
			samples = append(samples, fmt.Sprintf("confirmed SSTI @ %s (param=%s family=%s engine=%s)",
				oc.result.Target, oc.result.Param, oc.result.Family, oc.result.Engine))
		}
	}
	ev.Progress(1, 1)

	if len(samples) == 0 {
		samples = append(samples, "tidak ada SSTI yang terkonfirmasi")
	}

	notes := []string{
		"Eksploitasi BOUNDED: payload aritmetika polos dibangun tool (8 keluarga sintaks, operand acak per-run) — tanpa ekspresi RCE, tanpa eskalasi",
		fmt.Sprintf("cap keras %d request/target (%d dipesan untuk probe engine), %d target — server kebal berhenti saat cap", sstiMaxReqPerTarget, sstiReserve, exploitMaxTargets),
		"konfirmasi: DUA pasangan operand independen harus menghasilkan produk, dan ekspresi mentah tidak boleh muncul (refleksi ditolak)",
		"identifikasi engine best-effort ({{ }}: jinja2 string-repeat vs twig/nunjucks koersi numerik); keluarga lain dilaporkan di level keluarga sintaks",
	}

	var artifacts []registry.ArtifactRef
	if in.Workdir != "" {
		path := filepath.Join(in.Workdir, "ssti_eval.jsonl")
		if err := writeJSONL(path, results); err != nil {
			ev.Log("warn", "gagal menulis ssti_eval.jsonl: "+err.Error())
		} else {
			artifacts = append(artifacts, exploitArtifactRef(in.Workdir, "ssti_eval.jsonl", len(results)))
		}
	}

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "ssti_eval", Status: "ok",
			Counters: counters,
			Samples:  samples,
			Notes:    notes,
		},
		Artifacts: artifacts,
	}, nil
}

// sstiEvalOne memproses satu target: untuk tiap param × keluarga, kirim
// pasangan operand pertama; bila produk muncul tanpa ekspresi mentah,
// verifikasi dengan pasangan kedua; terkonfirmasi → probe engine →
// baris confirmed + engine. Deterministik: urutan param terurut, urutan
// keluarga tetap.
func sstiEvalOne(ctx context.Context, c *vulnClient, target string, focus []string, ops [4]int) sstiOutcome {
	oc := sstiOutcome{counters: map[string]int64{}}
	oc.result = sstiResult{Target: target}
	used := 0
	finish := func() sstiOutcome {
		oc.result.Requests = used
		return oc
	}
	fail := func(msg string) sstiOutcome {
		oc.result.Note = msg
		oc.counters["errors"]++
		oc.rows = append(oc.rows, registry.Row{Target: target, State: "error", Detail: sanitizeDetail(msg)})
		return finish()
	}
	note := func(msg string) {
		if oc.result.Note == "" {
			oc.result.Note = msg
		} else {
			oc.result.Note += "; " + msg
		}
	}

	params := exploitParamNames(target)
	if len(focus) > 0 {
		params = focus
	}
	if len(params) == 0 {
		oc.counters["skipped_no_params"]++
		note("tidak ada query param di URL — sebutkan `params` untuk menargetkan nama param")
		return finish()
	}

	confirmCap := sstiMaxReqPerTarget - sstiReserve
	rawPair1 := fmt.Sprintf("%d*%d", ops[0], ops[1])
	rawPair2 := fmt.Sprintf("%d*%d", ops[2], ops[3])
	prodPair1 := strconv.Itoa(ops[0] * ops[1])
	prodPair2 := strconv.Itoa(ops[2] * ops[3])

	confirmed, exhausted := false, false
	unverified := 0
	attempts, fetchErrs := 0, 0
	var hitParam, confirmURL string
	var hitFamily sstiFamily
	for _, p := range params {
		for fi := range sstiFamilies {
			fam := &sstiFamilies[fi]

			u1 := injectParam(target, p, fam.tmpl(ops[0], ops[1]))
			attempts++
			_, _, body1, err := exploitFetch(ctx, c, u1, &used, confirmCap)
			if errors.Is(err, errExploitBudget) {
				exhausted = true
				break
			}
			if err != nil {
				fetchErrs++
				continue
			}
			if !strings.Contains(body1, prodPair1) || strings.Contains(body1, rawPair1) {
				continue
			}

			// Verifikasi pasangan kedua (independen): produk lagi, dan
			// ekspresi mentah lagi-lagi tidak muncul.
			u2 := injectParam(target, p, fam.tmpl(ops[2], ops[3]))
			attempts++
			_, _, body2, err := exploitFetch(ctx, c, u2, &used, confirmCap)
			if errors.Is(err, errExploitBudget) {
				exhausted = true
				break
			}
			if err != nil {
				fetchErrs++
				unverified++
				continue
			}
			if !strings.Contains(body2, prodPair2) || strings.Contains(body2, rawPair2) {
				unverified++
				continue
			}

			confirmed = true
			hitParam, confirmURL = p, u2
			hitFamily = *fam
			break
		}
		if confirmed || exhausted {
			break
		}
	}

	if !confirmed {
		if attempts > 0 && fetchErrs == attempts {
			return fail("semua request gagal (target mati/timeout?)")
		}
		if unverified > 0 {
			oc.counters["unverified_hits"] += int64(unverified)
			note(fmt.Sprintf("%d keluarga memberi produk pada pasangan pertama tapi gagal verifikasi pasangan kedua — tidak dilaporkan", unverified))
		}
		if exhausted {
			note("anggaran request habis sebelum konfirmasi — cakupan terbatas")
		}
		return finish()
	}

	oc.result.Param = hitParam
	oc.result.Family = hitFamily.label
	oc.result.Engine = hitFamily.engine
	oc.result.Evidence = fmt.Sprintf("produk %s dan %s muncul untuk dua pasangan operand acak tanpa ekspresi mentah (keluarga %s)", prodPair1, prodPair2, hitFamily.label)
	oc.counters["confirmed"]++
	oc.rows = append(oc.rows, registry.Row{
		Target: confirmURL, State: "confirmed",
		Detail: sanitizeDetail(fmt.Sprintf("SSTI: keluarga %q mengevaluasi aritmetika di param %q — %s", hitFamily.label, hitParam, oc.result.Evidence)),
		Extra:  extraJSON(map[string]any{"param": hitParam, "family": hitFamily.label}),
	})

	// Probe pemersempit engine — hanya keluarga {{ }} (jinja2 vs twig/
	// nunjucks). Preseden PortSwigger: `{{7*'7'}}` → jinja2 "7777777"
	// (string repeat), twig "49" (koersi numerik). Probe dibalik menjadi
	// `{{'a'*b}}` dengan b kecil (2..9) supaya keluaran jinja2 pendek
	// ("a" diulang b kali) — bukan 1000+ karakter. Best-effort: gagal/
	// anggaran habis → label keluarga tetap dipakai (konfirmasi sudah sah).
	engineURL := confirmURL
	if hitFamily.label == "curly" {
		a := ops[0]
		b := 2 + ops[1]%8 // 2..9
		probe := fmt.Sprintf("{{'%d'*%d}}", a, b)
		pu := injectParam(target, hitParam, probe)
		_, _, pbody, perr := exploitFetch(ctx, c, pu, &used, sstiMaxReqPerTarget)
		if perr == nil {
			engineURL = pu
			raw := fmt.Sprintf("'%d'*%d", a, b)
			rep := strings.Repeat(strconv.Itoa(a), b)
			switch {
			case strings.Contains(pbody, raw):
				// refleksi — jangan menyimpulkan apa pun
			case strings.Contains(pbody, rep):
				oc.result.Engine = "jinja2 (string repeat pada 'a'*b)"
			case strings.Contains(pbody, strconv.Itoa(a*b)):
				oc.result.Engine = "twig/nunjucks (koersi numerik pada 'a'*b)"
			}
		}
	}
	oc.counters["engine"]++
	oc.rows = append(oc.rows, registry.Row{
		Target: engineURL, State: "engine",
		Detail: sanitizeDetail(fmt.Sprintf("engine: %s", oc.result.Engine)),
		Extra:  extraJSON(map[string]any{"engine": oc.result.Engine, "family": hitFamily.label}),
	})
	return finish()
}
