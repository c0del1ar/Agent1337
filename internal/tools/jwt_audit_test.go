package tools

// Test jwt_audit (T12): fixture "aplikasi" mini di atas httptest yang
// MEM-PARSE dan MEMVALIDASI JWT sendiri (decoder independen dari parser
// tool) — server menerima token asli (HS256 + secret asli), dan opsional
// menerima alg:none, kid path dengan kunci kosong, atau HS256 dengan
// secret lemah tertentu.
//
// Yang dikunci di sini:
//   - happy path tiga tes (none/weak_secret/kid) terpisah;
//   - anti-FP: server bersih → nol temuan; baseline ditolak endpoint →
//     baseline_invalid (berhenti jujur); endpoint tidak membedakan token →
//     baseline_invalid;
//   - hit gugur verifikasi klaim canary → unverified_hits, bukan confirmed;
//   - token mentah TIDAK PERNAH muncul di artifact/rows/samples;
//   - determinisme 12 run; cap >= biaya pass penuh; kontrak emitter;
//   - token invalid / tes tak dikenal / target kosong ditolak; IPv6.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"agent1337/internal/registry"
)

// ---------------------------------------------------------------------------
// Fixture: endpoint mini dengan validator JWT independen
// ---------------------------------------------------------------------------

const jwtTestProfile = `{"user":"alice","role":"admin","scope":"read write","tenant":"acme-corp","session":"sess-0001"}`

// jwtTestSign HMAC-SHA256 base64url — implementasi INDEPENDEN dari tool
// (bukan memanggil jwtHMAC) supaya fixture tidak mewarisi bug parser tool.
func jwtTestSign(secret, hSeg, pSeg string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(hSeg + "." + pSeg))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// jwtTestParseBearer decode token dari header Authorization; hanya header
// JSON yang diperlukan fixture. Return ok=false untuk token sampah.
func jwtTestParseBearer(auth string) (hdr map[string]any, hSeg, pSeg, sig string, ok bool) {
	tok, found := strings.CutPrefix(auth, "Bearer ")
	if !found {
		return nil, "", "", "", false
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil, "", "", "", false
	}
	hb, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, "", "", "", false
	}
	var h map[string]any
	if err := json.Unmarshal(hb, &h); err != nil {
		return nil, "", "", "", false
	}
	return h, parts[0], parts[1], parts[2], true
}

// jwtTestToken membangun token HS256 valid untuk fixture (bukan tool).
func jwtTestToken(t *testing.T, secret string, claims map[string]any) string {
	t.Helper()
	hb, _ := json.Marshal(map[string]any{"alg": "HS256", "typ": "JWT"})
	pb, _ := json.Marshal(claims)
	h := base64.RawURLEncoding.EncodeToString(hb)
	p := base64.RawURLEncoding.EncodeToString(pb)
	return h + "." + p + "." + jwtTestSign(secret, h, p)
}

// jwtTestConfig konfigurasi kerentanan fixture.
type jwtTestConfig struct {
	origSecret string // secret token asli
	acceptNone bool   // terima alg none + signature kosong
	acceptKid  string // terima kid path ini dengan kunci kosong
	weakSecret string // terima HS256 dengan secret ini (selain origSecret)
	alwaysOK   bool   // terima SEMUA token (endpoint tidak membedakan)
	rejectAll  bool   // tolak SEMUA token (token asli pun ditolak)
}

// jwtTestHandler: validator yang benar-benar memeriksa signature.
func jwtTestHandler(cfg jwtTestConfig) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cfg.alwaysOK {
			fmt.Fprint(w, jwtTestProfile)
			return
		}
		if cfg.rejectAll {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":"unauthorized"}`)
			return
		}
		hdr, hSeg, pSeg, sig, ok := jwtTestParseBearer(r.Header.Get("Authorization"))
		if !ok {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":"invalid token"}`)
			return
		}
		alg, _ := hdr["alg"].(string)
		kid, _ := hdr["kid"].(string)
		// Token asli: HS256 + secret asli (tanpa kid).
		if alg == "HS256" && kid == "" && hmac.Equal([]byte(sig), []byte(jwtTestSign(cfg.origSecret, hSeg, pSeg))) {
			fmt.Fprint(w, jwtTestProfile)
			return
		}
		// Kerentanan yang dikonfigurasi (dipakai tool untuk memalsukan).
		if cfg.acceptNone && strings.EqualFold(alg, "none") && sig == "" {
			fmt.Fprint(w, jwtTestProfile)
			return
		}
		if cfg.acceptKid != "" && kid == cfg.acceptKid && hmac.Equal([]byte(sig), []byte(jwtTestSign("", hSeg, pSeg))) {
			fmt.Fprint(w, jwtTestProfile)
			return
		}
		if cfg.weakSecret != "" && alg == "HS256" && hmac.Equal([]byte(sig), []byte(jwtTestSign(cfg.weakSecret, hSeg, pSeg))) {
			fmt.Fprint(w, jwtTestProfile)
			return
		}
		w.WriteHeader(401)
		fmt.Fprint(w, `{"error":"invalid token"}`)
	})
}

// jwtTestFlakyHandler: menerima token asli selalu; menerima forged
// alg-none HANYA sekali (request pertama), lalu menolak — verifikasi klaim
// canary wajib gugur.
func jwtTestFlakyHandler(origSecret string) http.Handler {
	var forged int64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr, hSeg, pSeg, sig, ok := jwtTestParseBearer(r.Header.Get("Authorization"))
		if ok {
			alg, _ := hdr["alg"].(string)
			if alg == "HS256" && hmac.Equal([]byte(sig), []byte(jwtTestSign(origSecret, hSeg, pSeg))) {
				fmt.Fprint(w, jwtTestProfile)
				return
			}
			if strings.EqualFold(alg, "none") && sig == "" {
				if atomic.AddInt64(&forged, 1) == 1 {
					fmt.Fprint(w, jwtTestProfile)
					return
				}
			}
		}
		w.WriteHeader(401)
		fmt.Fprint(w, `{"error":"invalid token"}`)
	})
}

func jwtServerURL(t *testing.T, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

// ---------------------------------------------------------------------------
// Test integrasi
// ---------------------------------------------------------------------------

func TestJWTAuditNoneAccepted(t *testing.T) {
	srv := jwtServerURL(t, jwtTestHandler(jwtTestConfig{origSecret: "strong-original", acceptNone: true}))
	tok := jwtTestToken(t, "strong-original", map[string]any{"sub": "alice", "role": "user"})
	out, dir, em := exploitRun(t, JWTAudit(), map[string]any{
		"target": srv + "/api/profile",
		"token":  tok,
		"tests":  "none",
	})
	if out.Summary.Counters["confirmed"] != 1 || out.Summary.Counters["confirmed_none"] != 1 {
		t.Fatalf("confirmed = %d none = %d, ingin 1/1 (samples: %v)",
			out.Summary.Counters["confirmed"], out.Summary.Counters["confirmed_none"], out.Summary.Samples)
	}
	joined := strings.Join(out.Summary.Samples, " ")
	if !strings.Contains(joined, "tes=none") || !strings.Contains(joined, "alg=none") {
		t.Errorf("samples tidak memuat teknik/varian: %s", joined)
	}
	if len(em.rows) != 1 || em.rows[0].State != "confirmed" {
		t.Fatalf("rows = %+v, ingin satu confirmed", em.rows)
	}
	extra := em.rows[0].Extra
	for _, want := range []string{`"technique":"none"`, "signature kosong diterima", "verifikasi klaim canary"} {
		if !strings.Contains(extra, want) {
			t.Errorf("extra tidak memuat %q: %s", want, extra)
		}
	}
	// Kontrak taskmgr: counters via ev.Counter == Summary.Counters.
	for k, v := range out.Summary.Counters {
		if em.counter[k] != v {
			t.Errorf("counter %q: emitter=%d summary=%d (kontrak finalize)", k, em.counter[k], v)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "jwt_audit.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), `"technique":"none"`) {
		t.Errorf("jwt_audit.jsonl tidak memuat hasil: %s", raw)
	}
	if len(out.Artifacts) != 1 || out.Artifacts[0].Name != "jwt_audit.jsonl" {
		t.Errorf("artifacts = %+v", out.Artifacts)
	}
}

func TestJWTAuditWeakSecret(t *testing.T) {
	// Token asli DITANDATANGANI dengan secret lemah "secret" — dictionary
	// tool memuatnya, jadi resign sukses.
	srv := jwtServerURL(t, jwtTestHandler(jwtTestConfig{origSecret: "secret"}))
	tok := jwtTestToken(t, "secret", map[string]any{"sub": "bob", "role": "admin"})
	out, _, em := exploitRun(t, JWTAudit(), map[string]any{
		"target": srv + "/api/profile",
		"token":  tok,
		"tests":  "weak_secret",
	})
	if out.Summary.Counters["confirmed"] != 1 || out.Summary.Counters["confirmed_weak_secret"] != 1 {
		t.Fatalf("confirmed = %d weak = %d, ingin 1/1 (samples: %v)",
			out.Summary.Counters["confirmed"], out.Summary.Counters["confirmed_weak_secret"], out.Summary.Samples)
	}
	if len(em.rows) != 1 || !strings.Contains(em.rows[0].Extra, `secret=secret`) {
		t.Fatalf("rows = %+v, ingin detail secret=secret", em.rows)
	}
	if !strings.Contains(em.rows[0].Extra, "verifikasi klaim canary") {
		t.Errorf("extra tidak memuat verifikasi: %s", em.rows[0].Extra)
	}
}

func TestJWTAuditKid(t *testing.T) {
	srv := jwtServerURL(t, jwtTestHandler(jwtTestConfig{origSecret: "strong-original", acceptKid: "/dev/null"}))
	tok := jwtTestToken(t, "strong-original", map[string]any{"sub": "carol", "role": "user"})
	out, _, em := exploitRun(t, JWTAudit(), map[string]any{
		"target": srv + "/api/profile",
		"token":  tok,
		"tests":  "kid",
	})
	if out.Summary.Counters["confirmed"] != 1 || out.Summary.Counters["confirmed_kid"] != 1 {
		t.Fatalf("confirmed = %d kid = %d, ingin 1/1 (samples: %v)",
			out.Summary.Counters["confirmed"], out.Summary.Counters["confirmed_kid"], out.Summary.Samples)
	}
	if len(em.rows) != 1 || !strings.Contains(em.rows[0].Extra, "kid=/dev/null") {
		t.Fatalf("rows = %+v, ingin detail kid=/dev/null", em.rows)
	}
}

func TestJWTAuditCleanServerNoFindings(t *testing.T) {
	srv := jwtServerURL(t, jwtTestHandler(jwtTestConfig{origSecret: "strong-original"}))
	tok := jwtTestToken(t, "strong-original", map[string]any{"sub": "dave", "role": "user"})
	out, _, em := exploitRun(t, JWTAudit(), map[string]any{
		"target": srv + "/api/profile",
		"token":  tok,
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("server bersih terkonfirmasi: %v", out.Summary.Samples)
	}
	if out.Summary.Counters["baseline_invalid"] != 0 {
		t.Errorf("baseline_invalid = %d, ingin 0 (token asli valid)", out.Summary.Counters["baseline_invalid"])
	}
	if len(em.rows) != 0 {
		t.Errorf("rows pada server bersih: %+v", em.rows)
	}
}

func TestJWTAuditBaselineRejectedStops(t *testing.T) {
	srv := jwtServerURL(t, jwtTestHandler(jwtTestConfig{origSecret: "strong-original", rejectAll: true}))
	tok := jwtTestToken(t, "strong-original", map[string]any{"sub": "eve"})
	out, _, em := exploitRun(t, JWTAudit(), map[string]any{
		"target": srv + "/api/profile",
		"token":  tok,
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("endpoint menolak semuanya tapi terkonfirmasi: %v", out.Summary.Samples)
	}
	if out.Summary.Counters["baseline_invalid"] != 1 {
		t.Errorf("baseline_invalid = %d, ingin 1", out.Summary.Counters["baseline_invalid"])
	}
	if len(em.rows) != 0 {
		t.Errorf("rows pada baseline invalid: %+v", em.rows)
	}
}

func TestJWTAuditIndistinguishableStops(t *testing.T) {
	// Endpoint mengembalikan 200 identik untuk token apa pun — differential
	// tidak bermakna; audit berhenti jujur.
	srv := jwtServerURL(t, jwtTestHandler(jwtTestConfig{origSecret: "x", alwaysOK: true}))
	tok := jwtTestToken(t, "x", map[string]any{"sub": "frank"})
	out, _, _ := exploitRun(t, JWTAudit(), map[string]any{
		"target": srv + "/api/profile",
		"token":  tok,
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("endpoint tidak membedakan token tapi terkonfirmasi: %v", out.Summary.Samples)
	}
	if out.Summary.Counters["baseline_invalid"] != 1 {
		t.Errorf("baseline_invalid = %d, ingin 1", out.Summary.Counters["baseline_invalid"])
	}
}

func TestJWTAuditUnverifiedHitNotConfirmed(t *testing.T) {
	srv := jwtServerURL(t, jwtTestFlakyHandler("strong-original"))
	tok := jwtTestToken(t, "strong-original", map[string]any{"sub": "grace"})
	out, dir, em := exploitRun(t, JWTAudit(), map[string]any{
		"target": srv + "/api/profile",
		"token":  tok,
		"tests":  "none",
	})
	if out.Summary.Counters["confirmed"] != 0 {
		t.Errorf("hit gugur verifikasi tapi terkonfirmasi: %v", out.Summary.Samples)
	}
	if out.Summary.Counters["unverified_hits"] != 1 {
		t.Errorf("unverified_hits = %d, ingin 1", out.Summary.Counters["unverified_hits"])
	}
	if len(em.rows) != 0 {
		t.Errorf("rows pada hit tak terverifikasi: %+v", em.rows)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "jwt_audit.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	if !strings.Contains(string(raw), "gugur verifikasi") {
		t.Errorf("artifact tidak mencatat verifikasi gugur: %s", raw)
	}
}

func TestJWTAuditRawTokenNeverStored(t *testing.T) {
	srv := jwtServerURL(t, jwtTestHandler(jwtTestConfig{origSecret: "secret"}))
	tok := jwtTestToken(t, "secret", map[string]any{"sub": "henry", "role": "admin"})
	sig := tok[strings.LastIndex(tok, ".")+1:]
	out, dir, em := exploitRun(t, JWTAudit(), map[string]any{
		"target": srv + "/api/profile",
		"token":  tok,
		"tests":  "weak_secret",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1", out.Summary.Counters["confirmed"])
	}
	// Token mentah dan segmen signature tidak boleh muncul di mana pun.
	joined := strings.Join(out.Summary.Samples, " ") + " " + strings.Join(out.Summary.Notes, " ")
	raw, err := os.ReadFile(filepath.Join(dir, "jwt_audit.jsonl"))
	if err != nil {
		t.Fatalf("artifact: %v", err)
	}
	haystacks := map[string]string{
		"samples/notes": joined,
		"artifact":      string(raw),
	}
	for _, r := range em.rows {
		haystacks["row detail"] = r.Detail
		haystacks["row extra"] = r.Extra
	}
	for name, h := range haystacks {
		if strings.Contains(h, tok) {
			t.Errorf("%s memuat token mentah", name)
		}
		if strings.Contains(h, sig) {
			t.Errorf("%s memuat segmen signature", name)
		}
	}
}

func TestJWTAuditDeterministicAcrossRuns(t *testing.T) {
	srv := jwtServerURL(t, jwtTestHandler(jwtTestConfig{origSecret: "secret"}))
	tok := jwtTestToken(t, "secret", map[string]any{"sub": "ivan"})
	target := srv + "/api/profile"
	var firstCounters, firstStates string
	for i := 0; i < 12; i++ {
		out, _, em := exploitRun(t, JWTAudit(), map[string]any{
			"target": target, "token": tok, "tests": "weak_secret",
		})
		var states []string
		for _, r := range em.rows {
			states = append(states, r.State)
		}
		gotC := fmt.Sprintf("confirmed=%d weak=%d total=%d",
			out.Summary.Counters["confirmed"], out.Summary.Counters["confirmed_weak_secret"],
			out.Summary.Counters["confirmed"]+out.Summary.Counters["confirmed_weak_secret"])
		gotS := strings.Join(states, ",")
		if i == 0 {
			firstCounters, firstStates = gotC, gotS
			continue
		}
		if gotC != firstCounters || gotS != firstStates {
			t.Fatalf("run %d tidak deterministik: %s/%s vs %s/%s", i, gotC, gotS, firstCounters, firstStates)
		}
	}
	if firstCounters != "confirmed=1 weak=1 total=2" {
		t.Errorf("counter stabil tapi salah: %s", firstCounters)
	}
}

// TestJWTAuditCapCoversFullPass menjaga cap tetap >= biaya satu pass penuh
// TANPA konfirmasi (baseline + kontrol + semua tes + dua verifikasi).
// Sinkron dengan komentar jwtAuditMaxReqPerTarget.
func TestJWTAuditCapCoversFullPass(t *testing.T) {
	need := 0
	need += 2                   // baseline (S0) + kontrol (Sbad)
	need += len(jwtNoneAlgs)    // none
	need += len(jwtWeakSecrets) // dictionary
	need += len(jwtKidPaths)    // kid
	need += 2                   // verifikasi (klaim canary aditif)
	if jwtAuditMaxReqPerTarget < need {
		t.Errorf("cap %d < biaya pass penuh %d — tes terakhir bisa kelewatan",
			jwtAuditMaxReqPerTarget, need)
	}
}

func TestJWTAuditInvalidTokenRejected(t *testing.T) {
	cases := []struct{ name, token string }{
		{"kosong", ""},
		{"dua segmen", "aaa.bbb"},
		{"header bukan base64", "!!!.bbb.ccc"},
		{"header bukan JSON", base64.RawURLEncoding.EncodeToString([]byte("bukan json")) + ".bbb.ccc"},
		{"payload bukan JSON", base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`)) + "." + base64.RawURLEncoding.EncodeToString([]byte("[1,2]")) + ".x"},
	}
	for _, c := range cases {
		_, err := JWTAudit().Run(testCtx(), registry.Input{
			Params:  map[string]any{"target": []string{"http://127.0.0.1/api"}, "token": c.token},
			Workdir: t.TempDir(),
		}, nopEmitter{})
		if err == nil || !strings.Contains(err.Error(), "token tidak valid") {
			t.Errorf("%s: err = %v, ingin penolakan token", c.name, err)
		}
	}
}

func TestJWTAuditUnknownTestRejected(t *testing.T) {
	tok := jwtTestToken(t, "s", map[string]any{"sub": "x"})
	_, err := JWTAudit().Run(testCtx(), registry.Input{
		Params:  map[string]any{"target": []string{"http://127.0.0.1/api"}, "token": tok, "tests": "rce"},
		Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "tidak dikenal") {
		t.Errorf("err = %v, ingin penolakan tes tak dikenal", err)
	}
}

func TestJWTAuditMissingTargetRejected(t *testing.T) {
	tok := jwtTestToken(t, "s", map[string]any{"sub": "x"})
	_, err := JWTAudit().Run(testCtx(), registry.Input{
		Params:  map[string]any{"token": tok},
		Workdir: t.TempDir(),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "target kosong") {
		t.Errorf("err = %v, ingin penolakan target kosong", err)
	}
}

func TestJWTAuditIPv6Target(t *testing.T) {
	l := startV6Server(t, jwtTestHandler(jwtTestConfig{origSecret: "strong-original", acceptNone: true}))
	addr := l.Addr().String() // "[::1]:port"
	tok := jwtTestToken(t, "strong-original", map[string]any{"sub": "judy"})
	out, _, _ := exploitRun(t, JWTAudit(), map[string]any{
		"target": []string{"http://" + addr + "/api/profile"},
		"token":  tok,
		"tests":  "none",
	})
	if out.Summary.Counters["confirmed"] != 1 {
		t.Fatalf("confirmed = %d, ingin 1 (HTTP di [::1])", out.Summary.Counters["confirmed"])
	}
}

// ---------------------------------------------------------------------------
// Unit: parser, dictionary, gerbang acceptance
// ---------------------------------------------------------------------------

func TestJWTParse(t *testing.T) {
	// Token valid: header/payload terparse, segmen verbatim.
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	p := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"alice","exp":1700000000}`))
	tok, err := jwtParse(h + "." + p + ".sig")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if tok.header["alg"] != "HS256" || tok.payload["sub"] != "alice" {
		t.Errorf("header/payload salah: %v / %v", tok.header, tok.payload)
	}
	if tok.headerSeg != h || tok.payloadSeg != p || tok.sigSeg != "sig" {
		t.Errorf("segmen tidak verbatim: %+v", tok)
	}
	// exp sebagai json.Number (presisi tidak berubah).
	if _, ok := tok.payload["exp"].(json.Number); !ok {
		t.Errorf("exp bukan json.Number: %T", tok.payload["exp"])
	}
	// Bentuk invalid.
	for _, c := range []string{"", "a.b", "!!!.b.c",
		base64.RawURLEncoding.EncodeToString([]byte("x")) + ".b.c"} {
		if _, err := jwtParse(c); err == nil {
			t.Errorf("parse(%q) = nil error, ingin penolakan", c)
		}
	}
	// Terlalu panjang (bounded).
	long := strings.Repeat("a", jwtAuditMaxTokenLen+1)
	if _, err := jwtParse(long); err == nil || !strings.Contains(err.Error(), "terlalu panjang") {
		t.Errorf("token panjang: err = %v, ingin penolakan", err)
	}
}

func TestJWTWeakSecretsFixed(t *testing.T) {
	if len(jwtWeakSecrets) != 30 {
		t.Fatalf("dictionary = %d entri, ingin 30 tetap", len(jwtWeakSecrets))
	}
	seen := map[string]bool{}
	for _, s := range jwtWeakSecrets {
		if s == "" || seen[s] {
			t.Errorf("entri kosong/duplikat: %q", s)
		}
		seen[s] = true
	}
}

func TestJWTCanaryPayloadAdditive(t *testing.T) {
	orig := map[string]any{"sub": "alice", "role": "admin"}
	out := jwtCanaryPayload(orig, "zzcanaryzz")
	if out["sub"] != "alice" || out["role"] != "admin" {
		t.Errorf("klaim asli berubah: %v", out)
	}
	if out["zz_canary"] != "zzcanaryzz" {
		t.Errorf("klaim canary hilang: %v", out)
	}
	if len(out) != len(orig)+1 {
		t.Errorf("jumlah klaim = %d, ingin %d", len(out), len(orig)+1)
	}
	if _, ok := orig["zz_canary"]; ok {
		t.Error("map asli ikut termutasi")
	}
}

func TestJWTAccepted(t *testing.T) {
	s0 := jwtResp{status: 200, length: 200}
	sbad := jwtResp{status: 401, length: 23}
	// Seperti token asli + beda dari sampah → diterima.
	if !jwtAccepted(jwtResp{status: 200, length: 200}, s0, sbad) {
		t.Error("forged = asli harus diterima")
	}
	// Status beda dari asli → tolak.
	if jwtAccepted(jwtResp{status: 401, length: 200}, s0, sbad) {
		t.Error("status beda harus ditolak")
	}
	// Panjang beda jauh dari asli → tolak.
	if jwtAccepted(jwtResp{status: 200, length: 5000}, s0, sbad) {
		t.Error("panjang beda jauh harus ditolak")
	}
	// Serupa sampah → tolak.
	if jwtAccepted(jwtResp{status: 401, length: 23}, s0, sbad) {
		t.Error("serupa kontrol sampah harus ditolak")
	}
}

func TestJWTSingleTargetForms(t *testing.T) {
	if got, err := singleURLParam(map[string]any{"target": "http://h/x"}, "target"); err != nil || got != "http://h/x" {
		t.Errorf("string form = %q, %v", got, err)
	}
	if got, err := singleURLParam(map[string]any{"target": []string{"http://h/x"}}, "target"); err != nil || got != "http://h/x" {
		t.Errorf("slice form = %q, %v", got, err)
	}
	if _, err := singleURLParam(map[string]any{}, "target"); err == nil {
		t.Error("absen harus ditolak (target kosong)")
	}
}
