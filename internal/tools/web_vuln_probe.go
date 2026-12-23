package tools

// web_vuln_probe — pemeriksaan kerentanan web berbasis SIGNATURE statis
// (M-C, PLAN/10 §2.2: T1190). DETECTION, BUKAN EKSPLOITASI.
//
// Aturan main (§0 + O-2):
//   - RiskLevel=high di manifest → wajib persetujuan user via gate M-A.
//   - Semua probe pakai CANARY pasif, tidak ada payload eksploitasi nyata
//     (tidak ada shell, tidak ada exfiltration, tidak ada brute force).
//   - Korpus payload = variasi PEMICU DETEKSI, bukan senjata: kutip/
//     backslash (SQL error), tag HTML jinak tanpa event handler
//     (refleksi), traversal plain/evasion/encoded/Windows (LFI), tujuan
//     internal loopback/metadata (SSRF-lite — hanya amati Location),
//     aritmetika template (SSTI — hasil vs ekspresi mentah), dan Origin
//     canary (CORS — pantulan header).
//   - Kandidat sqli/lfi/ssrf diverifikasi ulang terhadap baseline tanpa
//     payload: halaman error permanen / konten statis tidak salah lapor.
//   - Cap request keras PER TARGET — bukan alat spam.
//   - Hanya terhadap target yang user-defined (targeting itu milik user).

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// Batas runtime web_vuln_probe — keras, bukan saran.
const (
	webVulnMaxTargets = 32
	// webVulnMaxReqPerTarget = biaya SATU pass penuh kedelapan check atas
	// satu target — kasus terburuk (tidak ada hit lebih awal), dihitung dari
	// ukuran korpus masing-masing:
	//
	//	cors     len(corsOrigins)                  = 2
	//	header   len(headerPayloads)               = 3
	//	sqli     len(sqliPayloads)                 = 4
	//	xss      len(xssPayloads)                  = 4
	//	ssti     len(sstiTemplates)                = 5
	//	lfi      len(lfiPayloads)                  = 7
	//	redirect len(redirectParams)+path          = 16
	//	ssrf     len(ssrfParams)*len(ssrfPayloads) = 36
	//	                                     total = 77
	//
	// Cap ini membatasi TRAFIK (anti-spam), bukan memotong check: kalau cap
	// < kebutuhan, check berurutan akhir bisa tidak jalan sama sekali (bug
	// determinisme lama — lihat catatan di mc_test.go). Verifikasi baseline
	// (+1 request saat kandidat ditemukan) selalu kebagian ruang karena hit
	// menghentikan sisa korpus check itu. 32 target x 80 = 2560 request,
	// tetap bounded. TestWebVulnProbeCapCoversFullPass menjaga angka ini
	// tetap sinkron dengan korpus.
	webVulnMaxReqPerTarget = 80
	webVulnTimeout         = 8 * time.Second
	webVulnMaxBody         = 512 * 1024
)

// sqlErrorSignatures: pesan error DB yang bocor di response body.
var sqlErrorSignatures = []string{
	"you have an error in your sql syntax", // MySQL
	"warning: mysql",                       // MySQL
	"unclosed quotation mark",              // MSSQL
	"unterminated quoted string",           // PostgreSQL
	"sql syntax error",                     // generic
	"ora-00933", "ora-01756",               // Oracle
	"pg_query", "sqlite_master", // PostgreSQL/SQLite
	"odbc sql server driver",                // MSSQL via ODBC
	"microsoft ole db provider",             // MSSQL via OLE DB
	"quoted string not properly terminated", // Oracle 01756 varian pesan
	"mysql_fetch", "mysqli",                 // MySQL function leak
}

// lfiSignatures: konten file yang bocor — /etc/passwd (Unix) dan
// win.ini (Windows; varian traversal backslash).
var lfiSignatures = []string{
	"root:x:0:0:", "root:*:0:0:", "bin:x:1:1:", "/bin/bash", "/bin/sh",
	"for 16-bit app support", // win.ini
}

// sqliPayloads: pemicu DETEKSI error sintaks — hanya karakter yang membuat
// parser SQL tersedak (kutip/backslash), TANPA klausa berbahaya. Placeholder
// %s = canary. Semua entri menghasilkan error sintaks bila disisipkan mentah
// ke konteks string SQL ('<nilai>'), dan VALID bila di-escape/parameterized:
//
//	'%s    → '<nilai>' jadi ''zz…' — kutip tak berpasangan
//	''%s   → ''zz…' → dua string kosong berdempet + identifier
//	%s\    → MySQL: backslash meng-escape kutip penutup → string tak tertutup
//	'%s'   → ''zz…'' → string-kosong, identifier, string-kosong
//
// Urutan tetap (slice) demi determinisme hasil.
var sqliPayloads = []string{
	"'%s",  // kutip tunggal di depan
	"''%s", // kutip ganda: lolos filter naif yang meng-escape kutip tunggal
	"%s\\", // backslash di akhir (efektif di MySQL)
	"'%s'", // kutip berpasangan membungkus canary
}

// xssPayloads: tag HTML JINAK tanpa <script>/onerror/onload — cukup untuk
// membuktikan refleksi mentah; bukan senjata XSS. Placeholder %s = canary.
// Setiap marker memuat '<b>…</b>' utuh: '<'/'>' mentah tidak mungkin datang
// dari template yang meng-escape, jadi match = refleksi mentah nyata.
// (Kutip telanjang saja ambigu — kutip bisa berasal dari template value="…".)
var xssPayloads = []string{
	"<b>%s</b>",         // konteks body HTML
	"\"><b>%s</b>",      // konteks atribut kutip ganda: keluar dari value="…"
	"'><b>%s</b>",       // konteks atribut kutip tunggal: keluar dari value='…'
	"</title><b>%s</b>", // konteks tag: keluar dari <title>/<textarea>
}

// redirectParams: nama param umum yang mengendalikan tujuan redirect.
var redirectParams = []string{
	"next", "redirect", "url", "return", "returnurl", "goto", "dest", "destination",
	"continue", "checkout", "image", "view", "to", "link",
}

// redirectPathPayloads: varian PATH (tanpa param) yang membuat server
// mengendalikan Location — "//host" dan "/\host" adalah bentuk klasik
// open redirect berbasis path. %s = canary.
var redirectPathPayloads = []string{
	"//%s.example.invalid/",
	"/\\%s.example.invalid/",
}

// headerPayloads: pemicu DETEKSI CRLF injection — nama header canary
// (X-Agent1337-Injected) tetap; yang bervariasi hanya teknik penyisipan.
// %s = canary. Tidak ada header berbahaya: yang dicari cuma apakah header
// buatan tool muncul di response.
var headerPayloads = []string{
	"%s\r\nX-Agent1337-Injected: 1",   // CRLF klasik
	"%s\nX-Agent1337-Injected: 1",     // LF saja (server proxy tertentu)
	"%s\r\n\tX-Agent1337-Injected: 1", // obs-fold: header lanjutan dengan tab
}

// lfiPayloads: traversal pasif — variasi encoding/evasion yang lazim
// dipakai WAF-bypass test. Semua HANYA membaca /etc/passwd (atau
// C:\Windows\win.ini di Windows) — tidak ada tulis/eksekusi.
var lfiPayloads = []string{
	"../../../../etc/passwd",
	"....//....//....//etc/passwd",
	"..%2f..%2f..%2f..%2fetc%2fpasswd",           // encoded sekali
	"..%252f..%252f..%252f..%252fetc%252fpasswd", // double-encoded
	"../../../../../../../../etc/passwd",         // kedalaman ekstra
	"..\\..\\..\\..\\windows\\win.ini",           // varian Windows
	"..%5c..%5c..%5c..%5cwindows%5cwin.ini",      // Windows backslash encoded
}

// lfiParamHints: fragmen nama param yang menandakan akses file/path —
// dipakai pickParam supaya checkLFI memilih param yang tepat (nol trafik
// ekstra; hanya mengubah param mana yang diprobe).
var lfiParamHints = []string{"file", "path", "page", "template", "include", "doc", "view", "load"}

// ssrfParams: nama param yang lazim menerima URL/tujuan (dipakai check
// ssrf — kombinasi dengan ssrfPayloads).
var ssrfParams = []string{"url", "uri", "target", "src"}

// ssrfPayloads: tujuan INTERNAL yang tidak boleh dicapai server publik —
// loopback (IPv4+IPv6, termasuk bentuk long-IP/short-form yang melewati
// filter naif) dan endpoint metadata cloud. Detection-only: tool HANYA
// melihat apakah Location/redirect mengarah ke sana; tool TIDAK PERNAH
// mem-fetch alamat internal itu sendiri (client memakai ErrUseLastResponse).
var ssrfPayloads = []string{
	"http://127.0.0.1/",
	"http://[::1]/",
	"http://169.254.169.254/latest/meta-data/",
	"http://localhost/",
	"http://2130706433/",               // desimal 32-bit dari 127.0.0.1
	"http://127.1/",                    // short-form inet_aton → 127.0.0.1
	"http://0.0.0.0/",                  // unspecified → localhost di Linux
	"http://metadata.google.internal/", // metadata GCP
	"http://100.100.100.200/",          // metadata Alibaba Cloud
}

// Alamat metadata cloud yang harus dikenali ssrfLocationHit.
var (
	ssrfMetadataV4 = net.ParseIP("169.254.169.254")
	ssrfAlibabaV4  = net.ParseIP("100.100.100.200")
)

// ssrfLocationHit: apakah Location menunjuk alamat internal. Host dievaluasi
// PERSIS (parse → hostname → IP/loopback/unspecified/metadata), bukan
// substring: "127.0.0.1.evil.com" tidak boleh salah lapor. Bentuk long-IP
// ("2130706433") dan short-form ("127.1") dikenali karena filter/bypass
// naif sering melewatkannya.
func ssrfLocationHit(loc string) bool {
	u, err := url.Parse(loc)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "metadata.google.internal" {
		return true
	}
	ip := parseLooseHostIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsUnspecified() ||
		ip.Equal(ssrfMetadataV4) || ip.Equal(ssrfAlibabaV4)
}

// parseLooseHostIP menerima bentuk alamat yang lazim dipakai bypass filter:
// dotted-quad standar, desimal 32-bit ("2130706433"), dan short-form
// inet_aton ("127.1"). net.ParseIP hanya menerima bentuk standar.
func parseLooseHostIP(host string) net.IP {
	if ip := net.ParseIP(host); ip != nil {
		return ip
	}
	if n, err := strconv.ParseUint(host, 10, 32); err == nil {
		return net.IPv4(byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
	parts := strings.Split(host, ".")
	if len(parts) != 2 && len(parts) != 3 {
		return nil
	}
	nums := make([]uint64, len(parts))
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 32)
		if err != nil {
			return nil
		}
		nums[i] = n
	}
	var v uint64
	if len(parts) == 2 { // a.b → a<<24 | b (b 24-bit)
		if nums[0] > 0xff || nums[1] > 0xffffff {
			return nil
		}
		v = nums[0]<<24 | nums[1]
	} else { // a.b.c → a<<24 | b<<16 | c (c 16-bit)
		if nums[0] > 0xff || nums[1] > 0xff || nums[2] > 0xffff {
			return nil
		}
		v = nums[0]<<24 | nums[1]<<16 | nums[2]
	}
	return net.IPv4(byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
}

// sstiTemplates: ekspresi aritmetika polos (perkalian dua angka acak
// per-run) dalam sintaks template engine umum. %d diisi operand.
// Hit = HASIL muncul tanpa ekspresi mentah — bukti engine mengevaluasi
// input, bukan sekadar merefleksikan.
var sstiTemplates = []string{
	"{{%d*%d}}",    // Jinja2/Twig/Nunjucks
	"${{%d*%d}}",   // Spring EL / Thymeleaf
	"${%d*%d}",     // JSP EL / Freemarker
	"<%= %d*%d %>", // ERB/EJS
	"#{%d*%d}",     // Ruby / Thymeleaf varian
}

// corsOrigins: varian Origin yang dikirim checkCORS — canary eksternal
// (harus dipantulkan kalau server salah konfigurasi) dan "null" (origin
// opaque dari sandbox/redirect; pantulannya juga misconfig).
func corsOrigins(canary string) []string {
	return []string{"https://" + canary + ".example.invalid", "null"}
}

// webVulnCheckOrder urutan EKSEKUSI check — slice tetap, bukan iterasi map.
// Go mengacak urutan iterasi map. Sebelumnya `for name := range enabled`
// membuat check mana yang kebagian sisa cap berubah SETIAP RUN, jadi hasil
// scan tidak deterministik: kandidat sqli kadang muncul, kadang hilang pada
// scan yang persis sama. Check termurah didahulukan (cors 2, header 3,
// sqli 4, xss 4, ssti 5, lfi 7, redirect 16); check terpanjang (ssrf 36)
// paling akhir.
var webVulnCheckOrder = []string{"cors", "header", "sqli", "xss", "ssti", "lfi", "redirect", "ssrf"}

// WebVulnProbe membuat tool `web_vuln_probe`.
func WebVulnProbe() *registry.Tool {
	return &registry.Tool{
		Name: "web_vuln_probe",
		// 1.2.0: check ssti + cors, korpus diperluas (SSRF long-IP/short-form/
		// metadata, redirect path-variant, XSS konteks kutip tunggal, LFI %5c),
		// baseline anti-FP untuk sqli/lfi/ssrf, gerbang content-type XSS, dan
		// hint param LFI; cap 40→80 request/target. Perilaku berubah, versi
		// minor naik (preseden web_crawl).
		Version:  "1.2.0",
		Category: "web",
		Kind:     registry.KindScanner,
		// O-2: tool ini HIGH RISK di manifest — gateway M-A memarkirnya
		// sebagai pending_confirmation sampai user menyetujui. Model tidak
		// bisa mem-bypass: verdict dibangun gateway dari manifest.
		RiskLevel:   registry.RiskHigh,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1190",
		ChainStates: []string{"candidate*"},
		MitreName:   "Exploit Public-Facing Application",
		Description: "Signature-based vulnerability DETECTION on user-defined web targets: SQL error echo, reflected XSS canary, open redirect behavior, header injection, LFI path probes, SSRF-lite (internal-address redirect observation), SSTI arithmetic canary, and CORS origin-reflection. Canary-based detection, never exploitation; candidates re-verified against a payload-free baseline; hard request caps per target. Requires user approval.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamURL, Required: true,
				Description: "Target URL(s), http(s)://host/path (user-defined targets only)"},
			{Name: "checks", Type: registry.ParamString, Default: "",
				Description: "Comma-separated subset: sqli,xss,redirect,header,lfi,ssrf,ssti,cors. Default: all eight"},
			authProfileParam(),
		},
		Run: runWebVulnProbe,
	}
}

// targetsParam is the legacy list reader for ParamHostlist consumers
// (ldap_enum, smb_enum, ssh_audit): []string from the gateway, or a
// comma-separated string from direct dev/test calls. ParamURL consumers
// use urlParams instead, which also validates http(s) URLs.
func targetsParam(params map[string]any) []string {
	switch v := params["targets"].(type) {
	case []string:
		return v
	case string:
		var out []string
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
		return out
	}
	return nil
}

type webVulnFinding struct {
	Check    string `json:"check"`
	URL      string `json:"url"`
	Evidence string `json:"evidence,omitempty"`
}

// vulnChecker satu jenis check: return findings + berapa request dipakai.
type vulnChecker func(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding

func runWebVulnProbe(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	if err := requireAuthResolved(in); err != nil {
		return registry.Output{}, err
	}
	urls, err := urlParams(in.Params, "targets")
	if err != nil {
		return registry.Output{}, err
	}
	if len(urls) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	if len(urls) > webVulnMaxTargets {
		urls = urls[:webVulnMaxTargets]
		ev.Log("warn", fmt.Sprintf("targets dipotong pada %d", webVulnMaxTargets))
	}
	enabled := map[string]vulnChecker{
		"sqli":     checkSQLError,
		"xss":      checkReflection,
		"redirect": checkOpenRedirect,
		"header":   checkHeaderInjection,
		"lfi":      checkLFI,
		"ssrf":     checkSSRFLite,
		"ssti":     checkSSTI,
		"cors":     checkCORS,
	}
	want := map[string]bool{}
	if raw := strings.TrimSpace(strParam(in.Params, "checks", "")); raw != "" {
		for _, c := range strings.Split(raw, ",") {
			name := strings.TrimSpace(strings.ToLower(c))
			if _, ok := enabled[name]; ok {
				want[name] = true
			} else if name != "" {
				return registry.Output{}, fmt.Errorf("check %q tidak dikenal (sqli,xss,redirect,header,lfi,ssrf,ssti,cors)", name)
			}
		}
	}
	if len(want) == 0 {
		for name := range enabled {
			want[name] = true
		}
	}

	// Canary acak per-run: kalau muncul di response, refleksi nyata —
	// bukan cache / kebetulan konten.
	canaryRaw := make([]byte, 6)
	_, _ = rand.Read(canaryRaw)
	canary := "zz" + hex.EncodeToString(canaryRaw) + "zz"

	// Operand SSTI acak per-run (1000..9999): hasil perkalian 7-8 digit yang
	// hanya muncul kalau engine MENGEVALUASI input — refleksi memuat
	// ekspresi mentah, bukan hasil; angka sepanjang itu tidak plausible
	// muncul kebetulan di halaman (FP-kelas baseline tanpa request ekstra).
	var opRaw [4]byte
	_, _ = rand.Read(opRaw[:])
	n := binary.BigEndian.Uint32(opRaw[:])
	sstiA := 1000 + int(n%9000)
	sstiB := 1000 + int((n/9000)%9000)

	client := &vulnClient{
		h: authClient(&http.Client{
			Timeout: webVulnTimeout,
			// Redirect TIDAK diikuti: untuk open redirect, header Location
			// respons pertamalah yang diperiksa.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}, in.Extra),
		canary: canary,
		sstiA:  sstiA,
		sstiB:  sstiB,
	}

	var findings []webVulnFinding
	for i, target := range urls {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		ev.Progress(int64(i), int64(len(urls)))
		used := 0
		for _, name := range webVulnCheckOrder {
			if !want[name] || used >= webVulnMaxReqPerTarget {
				continue
			}
			fs := enabled[name](ctx, client, target, &used)
			findings = append(findings, fs...)
		}
	}

	perCheck := map[string]int64{}
	for _, f := range findings {
		perCheck[f.Check]++
		ev.Row(registry.Row{Target: f.URL, State: "candidate_" + f.Check,
			Detail: maskAuth(f.Evidence, in.Extra)})
	}
	ev.Progress(1, 1)

	// Counter WAJIB lewat ev.Counter: taskmgr.finalize menimpa
	// Summary.Counters dengan snapshot emitter (manager.go), jadi nilai yang
	// hanya di-set di SummarySpec hilang di produksi — test Run-langsung
	// tidak menangkapnya. SummarySpec di bawah tetap diisi untuk pemanggilan
	// langsung (dev/test) dan sebagai dokumentasi bentuk.
	counters := map[string]int64{
		"candidates_total": int64(len(findings)),
		"candidates_sqli":  perCheck["sqli"], "candidates_xss": perCheck["xss"],
		"candidates_redirect": perCheck["redirect"], "candidates_header": perCheck["header"],
		"candidates_lfi": perCheck["lfi"], "candidates_ssrf": perCheck["ssrf"],
		"candidates_ssti": perCheck["ssti"], "candidates_cors": perCheck["cors"],
	}
	for k, v := range counters {
		ev.Counter(k, v)
	}

	notes := []string{
		"DETECTION bukan eksploitasi: canary pasif + error signature + korpus pemicu (kutip/traversal/CRLF/aritmetika template/Origin) tanpa payload destruktif",
		fmt.Sprintf("cap keras %d request/target, %d target", webVulnMaxReqPerTarget, webVulnMaxTargets),
		"kandidat butuh verifikasi manual — refleksi canary bukan konfirmasi XSS, error SQL bukan konfirmasi injeksi, Location internal bukan konfirmasi SSRF, hasil aritmetika bukan konfirmasi SSTI, pantulan Origin bukan konfirmasi eksploit CORS",
		"ssrf-lite hanya mengamati Location respons; tool TIDAK PERNAH mem-fetch alamat internal",
		"kandidat sqli/lfi/ssrf diverifikasi ulang terhadap baseline tanpa payload — halaman error permanen tidak dilaporkan",
	}
	if len(findings) == 0 {
		notes = append(notes, "tidak ada kandidat terdeteksi")
	}
	samples := make([]string, 0, len(findings))
	for _, f := range findings {
		samples = append(samples, fmt.Sprintf("%s @ %s", f.Check, f.URL))
	}
	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "web_vuln_probe", Status: "ok",
			Counters: counters,
			Samples:  samples,
			Notes:    notes,
		},
		Artifacts: []registry.ArtifactRef{}, // temuan = rows + report; tidak ada file
	}, nil
}

// vulnClient HTTP client + canary/operand per-run.
type vulnClient struct {
	h      *http.Client
	canary string
	sstiA  int
	sstiB  int
	// ua: User-Agent override. Kosong = "Agent1337-vulnprobe/1.2" (perilaku
	// lama); tool eksploitasi (T1–T5) mengisi "Agent1337-exploit/1.0"
	// supaya trafik mereka terpisah di log target.
	ua string
}

// get GET satu URL.
func (c *vulnClient) get(ctx context.Context, rawurl string) (int, http.Header, string, error) {
	return c.getOrigin(ctx, rawurl, "")
}

// getOrigin GET dengan header Origin opsional (checkCORS).
func (c *vulnClient) getOrigin(ctx context.Context, rawurl, origin string) (int, http.Header, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawurl, nil)
	if err != nil {
		return 0, nil, "", err
	}
	ua := c.ua
	if ua == "" {
		ua = "Agent1337-vulnprobe/1.2"
	}
	req.Header.Set("User-Agent", ua)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := c.h.Do(req)
	if err != nil {
		return 0, nil, "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, webVulnMaxBody))
	return resp.StatusCode, resp.Header, string(body), nil
}

// firstQueryParam: param pertama dari query string URL — urut leksikografis.
// `for k := range u.Query()` mengacak urutan (iterasi map Go), jadi target
// ber-param ganda bisa memprobe param berbeda tiap run: nondeterminisme
// yang sama kelasnya dengan bug urutan check (lihat mc_test.go).
func firstQueryParam(rawurl string) string {
	u, err := url.Parse(rawurl)
	if err != nil {
		return ""
	}
	q := u.Query()
	if len(q) == 0 {
		return ""
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys[0]
}

// pickParam: pilih param query yang paling mungkin mengendalikan fungsi
// (nama mengandung salah satu hint), urutan leksikografis tetap
// deterministik; kalau tidak ada yang cocok, jatuh ke param pertama —
// perilaku lama.
func pickParam(rawurl string, hints []string) string {
	u, err := url.Parse(rawurl)
	if err != nil {
		return ""
	}
	q := u.Query()
	if len(q) == 0 {
		return ""
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		lk := strings.ToLower(k)
		for _, h := range hints {
			if strings.Contains(lk, h) {
				return k
			}
		}
	}
	return keys[0]
}

// injectParam mengganti/menambah nilai param dengan payload.
func injectParam(rawurl, param, value string) string {
	u, err := url.Parse(rawurl)
	if err != nil {
		return rawurl
	}
	q := u.Query()
	q.Set(param, value)
	u.RawQuery = q.Encode()
	return u.String()
}

// pathInject mengganti PATH URL (query dipertahankan) — dipakai varian
// open-redirect berbasis path.
func pathInject(rawurl, newPath string) string {
	u, err := url.Parse(rawurl)
	if err != nil {
		return rawurl
	}
	u.Path = newPath
	u.RawPath = ""
	out := u.String()
	// Kontrak defensif (sama seperti injectParam): URL tak-parse-able masuk
	// → dikembalikan apa adanya; dan hasil rewrite yang justru korup
	// (mis. "A:" + path → authority palsu) tidak pernah dilempar ke client.
	if _, err := url.Parse(out); err != nil {
		return rawurl
	}
	return out
}

// htmlResponse: true bila respons akan diparse browser sebagai HTML —
// text/html, application/xhtml+xml (keduanya memuat "html"), atau tanpa
// Content-Type sama sekali (browser men-sniff). Refleksi di text/plain/
// JSON tidak dieksekusi sebagai HTML, jadi bukan XSS.
func htmlResponse(h http.Header) bool {
	ct := strings.ToLower(h.Get("Content-Type"))
	if ct == "" {
		return true
	}
	return strings.Contains(ct, "html")
}

// bodyHasSQLSig / bodyHasLFISig: evaluasi signature per jenis check —
// dipakai check DAN verifikasi baseline supaya definisinya satu sumber.
func bodyHasSQLSig(body string) bool {
	low := strings.ToLower(body)
	for _, sig := range sqlErrorSignatures {
		if strings.Contains(low, sig) {
			return true
		}
	}
	return false
}

func bodyHasLFISig(body string) bool {
	for _, sig := range lfiSignatures {
		if strings.Contains(body, sig) {
			return true
		}
	}
	return false
}

// redirectsToInternal: 30x dengan Location menunjuk alamat internal.
func redirectsToInternal(status int, h http.Header) bool {
	if status < 300 || status > 308 {
		return false
	}
	return ssrfLocationHit(h.Get("Location"))
}

// redirectHitsCanary: 30x dengan Location ABSOLUT/protocol-relative ke host
// yang memuat canary. Location relatif ("/canary…") BUKAN open redirect —
// browser tetap di host yang sama; substring-check buta akan salah lapor
// pada redirect normalisasi path biasa (mis. net/http ServeMux membersihkan
// "//x" → "/x" dengan 301).
func redirectHitsCanary(status int, h http.Header, canary string) bool {
	if status < 301 || status > 308 {
		return false
	}
	loc := h.Get("Location")
	if loc == "" {
		return false
	}
	u, err := url.Parse(loc)
	if err != nil || u.Hostname() == "" {
		return false
	}
	return strings.Contains(u.Hostname(), canary)
}

// baselineSuppresses: ambil ulang TARGET TANPA payload dan evaluasi apakah
// signature kandidat juga muncul di sana. Kalau ya, pemicunya bukan input
// kita (halaman error permanen, proxy, konten statis, redirect permanen) →
// temuan dibatalkan. Dipanggil HANYA saat kandidat ditemukan (+1 request),
// dan karena hit menghentikan sisa korpus check itu, cap selalu menyediakan
// ruangnya. Error/timeout saat baseline → jangan buang kandidat (false).
func baselineSuppresses(ctx context.Context, c *vulnClient, target string, used *int, hit func(int, http.Header, string) bool) bool {
	if *used >= webVulnMaxReqPerTarget {
		return false
	}
	*used++
	status, header, body, err := c.get(ctx, target)
	if err != nil {
		return false
	}
	return hit(status, header, body)
}

// checkSQLError: kutip/backslash → bila error SQL bocor di body, input
// masuk ke query tanpa sanitasi. Pasif: hanya memicu pesan error. Berhenti
// pada hit pertama per target (hemat request; kandidat sudah terbukti),
// setelah memastikan baseline tanpa payload TIDAK memuat signature yang
// sama (halaman error permanen bukan bukti injeksi).
func checkSQLError(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding {
	param := firstQueryParam(target)
	if param == "" {
		return nil
	}
	for _, tmpl := range sqliPayloads {
		if *used >= webVulnMaxReqPerTarget {
			return nil
		}
		*used++
		payloadURL := injectParam(target, param, strings.ReplaceAll(tmpl, "%s", c.canary))
		_, _, body, err := c.get(ctx, payloadURL)
		if err != nil {
			return nil
		}
		low := strings.ToLower(body)
		hit := ""
		for _, sig := range sqlErrorSignatures {
			if strings.Contains(low, sig) {
				hit = sig
				break
			}
		}
		if hit == "" {
			continue
		}
		if baselineSuppresses(ctx, c, target, used, func(_ int, _ http.Header, b string) bool { return bodyHasSQLSig(b) }) {
			return nil
		}
		return []webVulnFinding{{Check: "sqli", URL: payloadURL,
			Evidence: "SQL error signature \"" + hit + "\" muncul setelah pemicu kutip — input masuk ke query tanpa sanitasi (KANDIDAT)"}}
	}
	return nil
}

// checkReflection: HTML canary ter-refleksi MENTAH (tidak di-escape) di
// respons HTML. Korpus menutup konteks body dan atribut (kutip ganda/
// tunggal) serta keluar-tag.
func checkReflection(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding {
	param := firstQueryParam(target)
	if param == "" {
		param = "q"
	}
	marker := "<b>" + c.canary + "</b>"
	for _, tmpl := range xssPayloads {
		if *used >= webVulnMaxReqPerTarget {
			return nil
		}
		*used++
		payloadURL := injectParam(target, param, strings.ReplaceAll(tmpl, "%s", c.canary))
		_, header, body, err := c.get(ctx, payloadURL)
		if err != nil {
			return nil
		}
		if !strings.Contains(body, marker) {
			continue
		}
		// Gerbang content-type: refleksi di respons non-HTML (text/plain,
		// JSON, gambar) tidak dieksekusi browser sebagai HTML — bukan XSS.
		// Lanjut ke payload berikut, bukan berhenti: respons berbeda bisa
		// punya content-type berbeda.
		if !htmlResponse(header) {
			continue
		}
		return []webVulnFinding{{Check: "xss", URL: payloadURL,
			Evidence: "HTML canary ter-refleksi tanpa escaping di respons HTML — cek konteks & CSP manual (KANDIDAT)"}}
	}
	return nil
}

// checkOpenRedirect: param redirect umum → bila server 30x ke domain
// canary eksternal, param itu mengendalikan redirect. Diikuti varian PATH
// (//host, /\host) yang bekerja tanpa param sama sekali.
func checkOpenRedirect(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding {
	evil := "https://" + c.canary + ".example.invalid/"
	for _, p := range redirectParams {
		if *used >= webVulnMaxReqPerTarget {
			return nil
		}
		payloadURL := injectParam(target, p, evil)
		*used++
		status, header, _, err := c.get(ctx, payloadURL)
		if err != nil {
			return nil
		}
		if redirectHitsCanary(status, header, c.canary) {
			return []webVulnFinding{{Check: "redirect", URL: payloadURL,
				Evidence: "server me-redirect ke domain eksternal dari param '" + p + "' (KANDIDAT open redirect)"}}
		}
	}
	for _, tmpl := range redirectPathPayloads {
		if *used >= webVulnMaxReqPerTarget {
			return nil
		}
		path := strings.ReplaceAll(tmpl, "%s", c.canary)
		payloadURL := pathInject(target, path)
		*used++
		status, header, _, err := c.get(ctx, payloadURL)
		if err != nil {
			return nil
		}
		if redirectHitsCanary(status, header, c.canary) {
			return []webVulnFinding{{Check: "redirect", URL: payloadURL,
				Evidence: "server me-redirect ke domain eksternal dari PATH '" + path + "' (KANDIDAT open redirect)"}}
		}
	}
	return nil
}

// checkHeaderInjection: CRLF di nilai param; bila header canary muncul di
// response, server meneruskan input ke header. Korpus menutup CRLF, LF
// telanjang, dan obs-fold.
func checkHeaderInjection(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding {
	param := firstQueryParam(target)
	if param == "" {
		return nil
	}
	for _, tmpl := range headerPayloads {
		if *used >= webVulnMaxReqPerTarget {
			return nil
		}
		*used++
		payloadURL := injectParam(target, param, strings.ReplaceAll(tmpl, "%s", c.canary))
		_, header, _, err := c.get(ctx, payloadURL)
		if err != nil {
			return nil
		}
		if header.Get("X-Agent1337-Injected") == "1" {
			return []webVulnFinding{{Check: "header", URL: payloadURL,
				Evidence: "header canary muncul di response — CRLF injection di param '" + param + "' (KANDIDAT)"}}
		}
	}
	return nil
}

// checkLFI: path traversal pasif pada param yang namanya mengindikasikan
// akses file; bila konten /etc/passwd (atau win.ini) terbaca, param masuk
// ke file access tanpa validasi. Baseline memastikan konten itu tidak
// memang selalu ada di halaman.
func checkLFI(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding {
	param := pickParam(target, lfiParamHints)
	if param == "" {
		return nil
	}
	for _, payload := range lfiPayloads {
		if *used >= webVulnMaxReqPerTarget {
			return nil
		}
		*used++
		payloadURL := injectParam(target, param, payload)
		_, _, body, err := c.get(ctx, payloadURL)
		if err != nil {
			return nil
		}
		if !bodyHasLFISig(body) {
			continue
		}
		if baselineSuppresses(ctx, c, target, used, func(_ int, _ http.Header, b string) bool { return bodyHasLFISig(b) }) {
			return nil
		}
		return []webVulnFinding{{Check: "lfi", URL: payloadURL,
			Evidence: "konten file sistem terbaca lewat param '" + param + "' (KANDIDAT LFI)"}}
	}
	return nil
}

// checkSSRFLite: param URL-ish diisi tujuan internal (loopback/metadata,
// termasuk bentuk long-IP/short-form). DETEKSI SAJA: kita tidak mem-fetch
// alamat internal — yang diperiksa hanya apakah server MERESPONS dengan
// Location yang menunjuk ke sana (pola redirect/fetch-side proxy).
// Baseline memastikan target tidak memang selalu redirect ke sana.
func checkSSRFLite(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding {
	for _, p := range ssrfParams {
		for _, payload := range ssrfPayloads {
			if *used >= webVulnMaxReqPerTarget {
				return nil
			}
			*used++
			payloadURL := injectParam(target, p, payload)
			status, header, _, err := c.get(ctx, payloadURL)
			if err != nil {
				return nil
			}
			if !redirectsToInternal(status, header) {
				continue
			}
			if baselineSuppresses(ctx, c, target, used, func(s int, h http.Header, _ string) bool { return redirectsToInternal(s, h) }) {
				return nil
			}
			return []webVulnFinding{{Check: "ssrf", URL: payloadURL,
				Evidence: "param '" + p + "' mengarahkan server ke alamat internal " + payload + " (KANDIDAT SSRF-lite — verifikasi manual)"}}
		}
	}
	return nil
}

// checkSSTI: ekspresi aritmetika (dua operand acak per-run) di param;
// hit hanya bila HASIL muncul TANPA ekspresi mentah — refleksi/cache
// memuat ekspresi (bukan hasil), jadi tidak lolos. Server yang mengevaluasi
// TAPI juga meng-echo ekspresi = false negative yang diterima (FP lebih
// mahal daripada FN di sini).
func checkSSTI(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding {
	param := firstQueryParam(target)
	if param == "" {
		return nil
	}
	expr := fmt.Sprintf("%d*%d", c.sstiA, c.sstiB)
	product := strconv.Itoa(c.sstiA * c.sstiB)
	for _, tmpl := range sstiTemplates {
		if *used >= webVulnMaxReqPerTarget {
			return nil
		}
		*used++
		payload := fmt.Sprintf(tmpl, c.sstiA, c.sstiB)
		payloadURL := injectParam(target, param, payload)
		_, _, body, err := c.get(ctx, payloadURL)
		if err != nil {
			return nil
		}
		if strings.Contains(body, product) && !strings.Contains(body, expr) {
			return []webVulnFinding{{Check: "ssti", URL: payloadURL,
				Evidence: "respons memuat hasil " + expr + " = " + product + " tanpa ekspresi mentah — template engine dievaluasi server-side (KANDIDAT SSTI)"}}
		}
	}
	return nil
}

// checkCORS: kirim Origin canary (lalu "null"); bila server memantulkan
// origin spesifik itu di Access-Control-Allow-Origin, origin mana pun bisa
// membaca respons lintas-origin. ACAO "*" tanpa credentials umum disengaja
// (API publik) → bukan kandidat; "*"+credentials ditolak browser → juga
// bukan. Tidak butuh param — jalan di URL apa pun.
func checkCORS(ctx context.Context, c *vulnClient, target string, used *int) []webVulnFinding {
	for _, origin := range corsOrigins(c.canary) {
		if *used >= webVulnMaxReqPerTarget {
			return nil
		}
		*used++
		_, header, _, err := c.getOrigin(ctx, target, origin)
		if err != nil {
			return nil
		}
		acao := strings.TrimSpace(header.Get("Access-Control-Allow-Origin"))
		if acao == "" || acao == "*" || acao != origin {
			continue
		}
		ev := "Access-Control-Allow-Origin memantulkan Origin " + strconv.Quote(origin) + " — origin mana pun bisa membaca respons lintas-origin (KANDIDAT CORS misconfig)"
		if strings.EqualFold(strings.TrimSpace(header.Get("Access-Control-Allow-Credentials")), "true") {
			ev += "; Access-Control-Allow-Credentials: true → pembacaan lintas-origin DENGAN kredensial"
		}
		return []webVulnFinding{{Check: "cors", URL: target, Evidence: ev}}
	}
	return nil
}
