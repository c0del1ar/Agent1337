package tools

// Fuzz target hardening-pass (PLAN/08 §5.5): parser yang memakan byte
// TAK TERKENDALI dari file user harus tidak pernah panic/hang. Corpus
// seed-nya dibangun dari fixture valid supaya mutasi menjelajahi sekitar
// struktur yang benar, bukan byte acak buta.

import (
	"bytes"
	"context"
	"debug/pe"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

type fuzzEmitter struct{}

func (fuzzEmitter) Log(string, string)    {}
func (fuzzEmitter) Counter(string, int64) {}
func (fuzzEmitter) Progress(int64, int64) {}
func (fuzzEmitter) Row(registry.Row)      {}

// FuzzPCAPSummary: data capture acak/termutasi → parser tidak boleh panic.
// Property: kembalikan error ATAU stats valid (packet count >= 0).
func FuzzPCAPSummary(f *testing.F) {
	// Seed: capture valid buatan + TLS + header-only + magic salah.
	valid := craftTestPcap()
	f.Add(valid)
	f.Add(craftTLSPcap())                 // ClientHello + ServerHello
	f.Add(valid[:24])                     // global header saja
	f.Add([]byte{0x0a, 0x0d, 0x0d, 0x0a}) // magic pcapng, tanpa block
	f.Add([]byte("not a capture at all"))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		r := bytes.NewReader(data)
		st := &pcapStats{
			Hosts: map[string]int64{}, Protocols: map[string]int64{},
			Talkers: map[string]int64{}, DNSQueries: map[string]int64{}, HTTPReqs: map[string]int64{},
		}
		// Boleh error — yang dilarang adalah panic/hang.
		_, _, _ = summarizePcap(context.Background(), r, 1000, st, fuzzEmitter{})
	})
}

// FuzzPEMetadata: blob version/CodeView/export acak → parser PE lanjutan
// tidak boleh panic atau loop. Input dipetakan ke image sintetis satu
// region supaya byte fuzz benar-benar masuk ke struktur yang diparse.
func FuzzPEMetadata(f *testing.F) {
	f.Add(buildVersionBlob(true))
	f.Add(codeViewRSDS(`C:\build\fixture.pdb`, 7))
	f.Add(buildExportImage().data)
	f.Add([]byte{})
	f.Add([]byte("RSDS"))
	f.Add([]byte{0, 0, 0, 0, 0, 0})

	f.Fuzz(func(t *testing.T, data []byte) {
		_ = parseVersionInfo(data)
		_, _, _ = parseCodeView(data)
		img := &fakeImage{base: 0x1000, data: data, raw: map[int64][]byte{0: data}}
		_ = parseExportDirectory(img, pe.DataDirectory{VirtualAddress: 0x1000, Size: uint32(len(data))})
		_ = parseDebugDirectory(img, pe.DataDirectory{VirtualAddress: 0x1000, Size: uint32(len(data))})
	})
}

// FuzzYaraRules: rules text acak → parser tidak panic; error hanya via
// return. Pola hasil dicocokkan ke data tetap (juga melatih indexOfPattern
// dengan mask).
func FuzzYaraRules(f *testing.F) {
	f.Add(`rule a { strings: $x = "UPX!" condition: any of them }`)
	f.Add(`rule b { strings: $m = { 4D 5A ?? 00 } condition: $m }`)
	f.Add(`rule c { strings: $a = "x" $b = "y" condition: 2 of them }`)
	f.Add(`rule broken { strings: $a = "x"`)
	f.Add("")

	data := []byte("MZ\x90\x00 UPX! packed payload")

	f.Fuzz(func(t *testing.T, rules string) {
		parsed, err := yaraRulesFrom(rules)
		if err != nil {
			return // parse error adalah jalur normal
		}
		for _, rule := range parsed {
			for _, pat := range rule.Strings {
				_ = indexOfPattern(data, pat)
			}
		}
	})
}

// FuzzDecodeLayer: string acak → decodeOneLayer tidak panic dan (kunci)
// TERMINATE dengan hasil deterministik.
func FuzzDecodeLayer(f *testing.F) {
	f.Add("aGVsbG8gd29ybGQ=")
	f.Add(strings.Repeat("41", 40))
	f.Add("uryyb jbeyq")
	f.Add("%2Fetc%2Fpasswd")
	f.Add("")

	f.Fuzz(func(t *testing.T, s string) {
		scheme, out, ok := decodeOneLayer(s)
		if !ok {
			return
		}
		if scheme == "" {
			t.Errorf("ok=true tapi scheme kosong (input %q)", s)
		}
		_ = out
	})
}

// FuzzWebVulnInjectParam: URL + param + payload acak → injectParam harus
// menghasilkan URL yang tetap parse-able (jaga pemakaian di probe).
func FuzzWebVulnInjectParam(f *testing.F) {
	f.Add("http://h.t/p?a=1", "a", "x")
	f.Add("http://h.t/p", "next", "https://x.example/")

	f.Fuzz(func(t *testing.T, rawurl, param, value string) {
		out := injectParam(rawurl, param, value)
		if _, err := url.Parse(rawurl); err != nil {
			// Kontrak produksi: gateway (ParamURL) hanya melewatkan URL yang
			// parse-able, dan injectParam defensif — input tak-parse-able
			// dikembalikan apa adanya, bukan diparse paksa. Percobaan pertama
			//MENGGANTI t.Skip() dengan asersi ini: skip menyembunyikan cabang
			//yang justru paling menarik untuk diobseru.
			if out != rawurl {
				t.Errorf("injectParam mengubah URL tak-parse-able: %q -> %q", rawurl, out)
			}
			return
		}
		// "Valid in → valid out".
		if _, err := url.Parse(out); err != nil {
			t.Errorf("injectParam menghasilkan URL tak-parse-able: %q dari %q", out, rawurl)
		}
	})
}

// FuzzWebVulnFirstQueryParam: URL acak → firstQueryParam harus deterministik
// (pemilihan param leksikografis, bukan iterasi map Go) dan tidak boleh
// mengembalikan param yang tidak ada di query.
func FuzzWebVulnFirstQueryParam(f *testing.F) {
	f.Add("http://h/p?zeta=1&alpha=2")
	f.Add("http://h/p?a=1")
	f.Add("http://h/p")
	f.Add("http://h/p?b=1&a=2&c=3")

	f.Fuzz(func(t *testing.T, rawurl string) {
		got1 := firstQueryParam(rawurl)
		got2 := firstQueryParam(rawurl)
		if got1 != got2 {
			t.Fatalf("firstQueryParam tidak deterministik: %q != %q (input %q)", got1, got2, rawurl)
		}
		u, err := url.Parse(rawurl)
		if err != nil {
			if got1 != "" {
				t.Errorf("URL tak-parse-able tapi param = %q", got1)
			}
			return
		}
		if got1 != "" {
			if _, ok := u.Query()[got1]; !ok {
				t.Errorf("param %q tidak ada di query %q", got1, rawurl)
			}
		}
	})
}

// FuzzWebVulnParseLooseHostIP: host acak → parseLooseHostIP (bentuk
// long-IP/short-form untuk deteksi SSRF) tidak boleh panic, harus
// deterministik, dan hasil non-nil harus IP valid (IPv4 ATAU IPv6 —
// "[::1]" juga jalur internal yang dideteksi ssrfLocationHit).
func FuzzWebVulnParseLooseHostIP(f *testing.F) {
	f.Add("2130706433")
	f.Add("127.1")
	f.Add("127.0.0.1")
	f.Add("169.254.169.254")
	f.Add("100.100.100.200")
	f.Add("metadata.google.internal")
	f.Add("4294967295")
	f.Add("1.2.3.4.5")
	f.Add("999.999")
	f.Add("::")
	f.Add("::1")
	f.Add("fe80::1")

	f.Fuzz(func(t *testing.T, host string) {
		ip1 := parseLooseHostIP(host)
		ip2 := parseLooseHostIP(host)
		if (ip1 == nil) != (ip2 == nil) || (ip1 != nil && !ip1.Equal(ip2)) {
			t.Fatalf("parseLooseHostIP tidak deterministik untuk %q: %v vs %v", host, ip1, ip2)
		}
		if ip1 != nil && ip1.To16() == nil {
			t.Errorf("parseLooseHostIP(%q) = %v, bukan IP valid", host, ip1)
		}
	})
}

// FuzzWebVulnPathInject: path acak → pathInject (varian open-redirect
// berbasis path) harus "valid in → valid out", sama kontraknya dengan
// injectParam.
func FuzzWebVulnPathInject(f *testing.F) {
	f.Add("http://h.t/p?a=1", "//x.example.invalid/")
	f.Add("http://h.t/", "/\\x.example.invalid/")

	f.Fuzz(func(t *testing.T, rawurl, newPath string) {
		out := pathInject(rawurl, newPath)
		if _, err := url.Parse(rawurl); err != nil {
			if out != rawurl {
				t.Errorf("pathInject mengubah URL tak-parse-able: %q -> %q", rawurl, out)
			}
			return
		}
		if _, err := url.Parse(out); err != nil {
			t.Errorf("pathInject menghasilkan URL tak-parse-able: %q dari %q", out, rawurl)
		}
	})
}

// FuzzExploitParamNames: URL acak → exploitParamNames harus deterministik
// (urutan leksikografis, bukan iterasi map Go), bounded ≤ exploitMaxParams,
// tanpa duplikat, dan setiap nama yang dikembalikan benar-benar ada di
// query URL.
func FuzzExploitParamNames(f *testing.F) {
	f.Add("http://h/p?zeta=1&alpha=2&mid=3")
	f.Add("http://h/p?a=1")
	f.Add("http://h/p")
	f.Add("http://h/p?x=1&x=2&x=3")
	f.Add("http://[::1]:8080/p?b=1&a=2")

	f.Fuzz(func(t *testing.T, rawurl string) {
		got1 := exploitParamNames(rawurl)
		got2 := exploitParamNames(rawurl)
		if len(got1) != len(got2) {
			t.Fatalf("tidak deterministik: %v vs %v (input %q)", got1, got2, rawurl)
		}
		for i := range got1 {
			if got1[i] != got2[i] {
				t.Fatalf("tidak deterministik: %v vs %v (input %q)", got1, got2, rawurl)
			}
		}
		if len(got1) > exploitMaxParams {
			t.Errorf("tidak bounded: %d nama (input %q)", len(got1), rawurl)
		}
		for i := 1; i < len(got1); i++ {
			if got1[i] <= got1[i-1] {
				t.Errorf("tidak terurut ketat: %v (input %q)", got1, rawurl)
			}
		}
		if u, err := url.Parse(rawurl); err == nil {
			q := u.Query()
			for _, name := range got1 {
				if _, ok := q[name]; !ok {
					t.Errorf("nama %q tidak ada di query %q", name, rawurl)
				}
			}
		}
	})
}

// FuzzExploitMarkerExtract: body/marker acak → markerExtract harus tidak
// panic, deterministik, dan hasilnya selalu bounded oleh max — kontrak
// yang dipakai ekstraksi metadata SQLi.
func FuzzExploitMarkerExtract(f *testing.F) {
	f.Add("~~a~~nilai~~a~~", "~~a~~", "~~a~~", 160)
	f.Add("no markers", "~~x~~", "~~x~~", 64)
	f.Add("~~x~~no end", "~~x~~", "~~x~~", 64)
	f.Add("", "", "", 32)

	f.Fuzz(func(t *testing.T, body, start, end string, max int) {
		if max < 0 {
			return // max negatif tidak dipakai di produksi; hindari slice panic
		}
		got1, ok1 := markerExtract(body, start, end, max)
		got2, ok2 := markerExtract(body, start, end, max)
		if ok1 != ok2 || got1 != got2 {
			t.Fatalf("tidak deterministik: (%q,%v) vs (%q,%v)", got1, ok1, got2, ok2)
		}
		if len(got1) > max {
			t.Errorf("hasil melebihi max: len=%d max=%d", len(got1), max)
		}
		if !ok1 && got1 != "" {
			t.Errorf("ok=false tapi hasil %q", got1)
		}
	})
}

// FuzzCVEPocFilter: input param `cves` acak → cvePocFilter harus tidak
// panic; bila sukses hasilnya selalu subset korpus yang valid (tanpa id
// asing), deterministik, dan tidak pernah menghasilkan filter kosong
// (fallback = semua korpus).
func FuzzCVEPocFilter(f *testing.F) {
	f.Add("")
	f.Add("CVE-2021-44228")
	f.Add("CVE-2021-42013")
	f.Add("cve-2014-6271, CVE-2018-7600")
	f.Add("CVE-9999-0001")
	f.Add(",,,\n, ")
	f.Add("CVE-2014-6271,CVE-2014-6271")

	known := map[string]bool{}
	for _, k := range cvePocNames() {
		known[k] = true
	}

	f.Fuzz(func(t *testing.T, raw string) {
		got1, err1 := cvePocFilter(raw)
		got2, err2 := cvePocFilter(raw)
		if (err1 == nil) != (err2 == nil) {
			t.Fatalf("tidak deterministik: err %v vs %v (input %q)", err1, err2, raw)
		}
		if err1 != nil {
			return
		}
		if len(got1) != len(got2) {
			t.Fatalf("tidak deterministik: %v vs %v (input %q)", got1, got2, raw)
		}
		for k := range got1 {
			if !known[k] {
				t.Errorf("filter memuat id asing %q (input %q)", k, raw)
			}
			if !got2[k] {
				t.Errorf("tidak deterministik pada %q (input %q)", k, raw)
			}
		}
		if len(got1) == 0 {
			t.Errorf("filter kosong (input %q) — fallback harus semua korpus", raw)
		}
	})
}

// FuzzOOBCanaryMatch: byte pertama koneksi acak → oobSanitize harus tidak
// panic, deterministik, hasilnya bounded ≤ max dan hanya printable
// 0x20..0x7e.
func FuzzOOBCanaryMatch(f *testing.F) {
	f.Add("cn=zzcafe1234zz")
	f.Add("\x30\x0c\x02\x01\x01\x60\x07")
	f.Add("")
	f.Add(strings.Repeat("A", 600))

	f.Fuzz(func(t *testing.T, first string) {
		got1 := oobSanitize(first, oobFirstBytes)
		got2 := oobSanitize(first, oobFirstBytes)
		if got1 != got2 {
			t.Fatalf("tidak deterministik: %q vs %q", got1, got2)
		}
		if len(got1) > oobFirstBytes {
			t.Errorf("hasil melebihi batas: %d > %d", len(got1), oobFirstBytes)
		}
		for _, b := range []byte(got1) {
			if b < 0x20 || b >= 0x7f {
				t.Fatalf("byte non-printable 0x%02x lolos: %q", b, got1)
			}
		}
	})
}

// FuzzExploitIndexFold: pencarian case-insensitive byte-safe harus tidak
// panic untuk body biner apa pun (strings.ToLower bisa memperpanjang
// string non-UTF8 — sumber panic yang dihindari) dan setiap indeks yang
// dikembalikan harus benar-benar match setelah fold per byte.
func FuzzExploitIndexFold(f *testing.F) {
	f.Add("UID=33(WWW-DATA)", "uid=")
	f.Add("\xff\xfeAbCd", "abcd")
	f.Add("", "x")
	f.Add("nope", "abcd")

	f.Fuzz(func(t *testing.T, text, sig string) {
		i := exploitIndexFold(text, sig)
		if i < -1 || (i >= 0 && i+len(sig) > len(text)) {
			t.Fatalf("indeks di luar batas: %d (len text=%d sig=%q)", i, len(text), sig)
		}
		if i >= 0 {
			for j := 0; j < len(sig); j++ {
				c := text[i+j]
				if c >= 'A' && c <= 'Z' {
					c += 'a' - 'A'
				}
				if c != sig[j] {
					t.Fatalf("match palsu di %d (text=%q sig=%q)", i, text, sig)
				}
			}
		}
	})
}

// FuzzDocumentMetadata: byte dokumen acak/termutasi → extractMetadata
// (PDF/JPEG/PNG/OOXML) tidak boleh panic dan hasilnya harus deterministik.
// Seed dari fixture valid per format supaya mutasi menjelajahi sekitar
// struktur yang benar.
func FuzzDocumentMetadata(f *testing.F) {
	f.Add(buildPDFFixture())
	f.Add(buildPDFXMPFixture())
	f.Add(buildJPEGWithExif())
	f.Add(buildJPEGWithoutExif())
	f.Add(buildPNGFixture())
	f.Add([]byte("%PDF-1.4\ntrailer\n<< /Info 1 0 R >>\n%%EOF\n"))
	f.Add([]byte("PK\x03\x04 bukan zip sungguhan"))
	f.Add([]byte("\x89PNG\r\n\x1a\n"))
	f.Add([]byte{})
	f.Add([]byte("bukan dokumen sama sekali"))

	f.Fuzz(func(t *testing.T, data []byte) {
		fields, warnings, format, err := extractMetadata(data, int64(len(data)))
		if err != nil {
			return // parse error adalah jalur normal (mis. zip rusak)
		}
		if format == "" {
			t.Errorf("format kosong tanpa error (input %d byte)", len(data))
		}
		if len(fields) > 256 || len(warnings) > 64 {
			t.Errorf("output tak dibatasi: %d fields, %d warnings", len(fields), len(warnings))
		}
		// Determinisme: run kedua atas data yang sama harus identik.
		fields2, _, _, _ := extractMetadata(data, int64(len(data)))
		if len(fields2) != len(fields) {
			t.Errorf("dua parse berbeda: %d vs %d field", len(fields), len(fields2))
		}
	})
}

// FuzzExploitSubset: filter subset comma-separated acak (dipakai xxe
// `files`, nosql/ldap `techniques`, jwt `tests`) harus tidak panic;
// bila sukses hasilnya deterministik, tidak kosong (fallback = semua),
// dan selalu subset nilai yang dikenal — nilai asing harus error keras,
// bukan diam-diam diabaikan.
func FuzzExploitSubset(f *testing.F) {
	f.Add("")
	f.Add("passwd")
	f.Add("passwd,hostname")
	f.Add("PASSWD, Hostname")
	f.Add("auth_bypass,error")
	f.Add("wildcard,bypass,error")
	f.Add("none,weak_secret,kid")
	f.Add("asing")
	f.Add("passwd,asing")
	f.Add(",,,\n, ")

	known := lfiReadFileNames()
	knownSet := map[string]bool{}
	for _, k := range known {
		knownSet[k] = true
	}
	for _, k := range []string{"auth_bypass", "error", "wildcard", "bypass", "none", "weak_secret", "kid"} {
		knownSet[k] = true
	}
	// Daftar nilai yang mungkin dipakai tool mana pun (xxe/nosql/ldap/jwt).
	allKnown := append(append([]string{}, known...),
		"auth_bypass", "error", "wildcard", "bypass", "none", "weak_secret", "kid")

	f.Fuzz(func(t *testing.T, raw string) {
		got1, err1 := exploitSubset(raw, allKnown)
		got2, err2 := exploitSubset(raw, allKnown)
		if (err1 == nil) != (err2 == nil) {
			t.Fatalf("tidak deterministik: err %v vs %v (input %q)", err1, err2, raw)
		}
		if err1 != nil {
			// Nilai asing → error keras, bukan hasil parsial.
			if got1 != nil {
				t.Errorf("error tapi hasil non-nil: %v (input %q)", got1, raw)
			}
			return
		}
		if len(got1) != len(got2) {
			t.Fatalf("tidak deterministik: %v vs %v (input %q)", got1, got2, raw)
		}
		for k := range got1 {
			if !knownSet[k] {
				t.Errorf("filter memuat nilai asing %q (input %q)", k, raw)
			}
			if !got2[k] {
				t.Errorf("tidak deterministik pada %q (input %q)", k, raw)
			}
		}
		if len(got1) == 0 {
			t.Errorf("filter kosong (input %q) — fallback harus semua", raw)
		}
	})
}

// FuzzNoSQLEncode: builder key/value encoding acak → pasangan T/F yang
// dihasilkan nosqlEncodings/nosqlErrPayloads harus deterministik, tidak
// panic, dan URL yang dirakit nosqlInjectGet harus tetap bisa di-parse
// dengan key T hadir persis (kontrak wire: q.Get(keyT) == valT).
func FuzzNoSQLEncode(f *testing.F) {
	f.Add("user", "zzcafe1234zz")
	f.Add("p[$ne]", "1")
	f.Add("", "")
	f.Add("a b&c=d", "v'\"<>")
	f.Add("ünïcode", "zz1234567890zz")

	f.Fuzz(func(t *testing.T, param, canary string) {
		base := "http://h/items?seed=1"
		for _, enc := range nosqlEncodings() {
			keyT, valT, keyF, valF := enc.build(param, canary)
			keyT2, valT2, keyF2, valF2 := enc.build(param, canary)
			if keyT != keyT2 || valT != valT2 || keyF != keyF2 || valF != valF2 {
				t.Fatalf("encoder %s tidak deterministik: %q/%q/%q/%q vs %q/%q/%q/%q",
					enc.label, keyT, valT, keyF, valF, keyT2, valT2, keyF2, valF2)
			}
			if keyT == "" && param != "" {
				t.Errorf("encoder %s: key T kosong untuk param %q", enc.label, param)
			}
			if keyT == keyF && valT == valF {
				t.Errorf("encoder %s: pasangan T/F identik (%q=%q)", enc.label, keyT, valT)
			}
			for _, kv := range [][2]string{{keyT, valT}, {keyF, valF}} {
				out := nosqlInjectGet(base, param, kv[0], kv[1])
				u, err := url.Parse(out)
				if err != nil {
					t.Fatalf("encoder %s: URL tak-parse-able %q dari %q", enc.label, out, base)
				}
				if got := u.Query().Get(kv[0]); got != kv[1] {
					t.Errorf("encoder %s: q.Get(%q) = %q, ingin %q (input %q)",
						enc.label, kv[0], got, kv[1], param)
				}
			}
		}
		for _, pl := range nosqlErrPayloads(param) {
			if pl.key == "" {
				t.Errorf("payload error %s: key kosong", pl.label)
			}
			out := nosqlInjectGet(base, param, pl.key, pl.value)
			u, err := url.Parse(out)
			if err != nil {
				t.Fatalf("payload %s: URL tak-parse-able: %q", pl.label, out)
			}
			if got := u.Query().Get(pl.key); got != pl.value {
				t.Errorf("payload %s: q.Get(%q) = %q, ingin %q",
					pl.label, pl.key, got, pl.value)
			}
		}
	})
}

// FuzzJWTParse: string token acak → jwtParse harus tidak panic, selalu
// bounded oleh jwtAuditMaxTokenLen, dan deterministik (error yang sama
// untuk input yang sama). Round-trip: token yang dirakit jwtEncode harus
// parse sukses dengan segmen identik.
func FuzzJWTParse(f *testing.F) {
	f.Add("eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abc")
	f.Add("a.b.c")
	f.Add("")
	f.Add("...")
	f.Add("not a jwt")
	f.Add(strings.Repeat("A", 20000) + ".b.c")
	f.Add("eyJhbGciOiJub25lIn0.eyJzdWIiOiIxIn0.")

	f.Fuzz(func(t *testing.T, raw string) {
		tok1, err1 := jwtParse(raw)
		tok2, err2 := jwtParse(raw)
		if (err1 == nil) != (err2 == nil) {
			t.Fatalf("tidak deterministik: err %v vs %v", err1, err2)
		}
		if err1 != nil {
			if tok1 != nil {
				t.Errorf("error tapi token non-nil untuk %q", raw)
			}
			return
		}
		if tok1.headerSeg != tok2.headerSeg || tok1.payloadSeg != tok2.payloadSeg ||
			tok1.sigSeg != tok2.sigSeg {
			t.Fatalf("tidak deterministik: %+v vs %+v", tok1, tok2)
		}
		if len(raw) > jwtAuditMaxTokenLen {
			t.Fatalf("token melebihi batas lolos parse: %d > %d", len(raw), jwtAuditMaxTokenLen)
		}
		if tok1.header == nil || tok1.payload == nil {
			t.Fatalf("parse sukses tapi map nil: %+v", tok1)
		}
		// Round-trip: encode(header,payload) → parse harus memulihkan segmen.
		hSeg, pSeg, err := jwtEncode(tok1.header, tok1.payload)
		if err != nil {
			t.Fatalf("jwtEncode gagal atas hasil parse: %v", err)
		}
		rt, err := jwtParse(hSeg + "." + pSeg + ".sig")
		if err != nil {
			t.Fatalf("round-trip tidak parse: %v (segmen %q)", err, hSeg)
		}
		if rt.headerSeg != hSeg || rt.payloadSeg != pSeg {
			t.Errorf("round-trip segmen berbeda: %q/%q vs %q/%q",
				rt.headerSeg, rt.payloadSeg, hSeg, pSeg)
		}
		// JSON yang di-encode harus selalu object (bukan array/null).
		hb, err := base64.RawURLEncoding.DecodeString(rt.headerSeg)
		if err != nil {
			t.Fatalf("header hasil encode bukan base64url: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(hb, &m); err != nil {
			t.Errorf("header hasil encode bukan JSON object: %v", err)
		}
	})
}

// FuzzSMBRPCResponse: stub srvsvc acak/termutasi → decoder MSRPC tidak
// boleh panic atau mengalokasikan memori tak terbatas. Seed-nya stub
// valid hasil encoder impacket plus varian level lain.
func FuzzSMBRPCResponse(f *testing.F) {
	f.Add(mustFuzzHex("0100000001000000c013000002000000848500000200000032cc0000000000004dc500003e7f00000300000040fa00000600000000000000060000007000750062006c00690063001100000000000000110000007000750062006c006900630020007400650073007400200073006800610072006500abab04000000000000000400000049005000430024000a000000000000000a000000520065006d006f0074006500200049005000430002000000978c00000000000000000000"))
	f.Add(mustFuzzHex("02000000342c0000622b00000000000020ba000000000000ffffffff0200000091de0000408e00000600000000000000060000007000750062006c00690063001100000000000000110000007000750062006c006900630020007400650073007400200073006800610072006500abab10000000000000001000000043003a005c005300680061007200650073005c007000750062006c006900630000000000000000000000000000000000"))
	f.Add(mustFuzzHex("ed0300004ec600000100000000000000"))
	f.Add(mustFuzzHex("0100048000000000000000000000000014000000020048000300000000001400ff011f0001010000000000010000000000001400ff011f0001010000000000050b00000000001800ff011f0001020000000000052000000020020000"))
	f.Add([]byte{})
	f.Add([]byte{1, 0, 0, 0})

	f.Fuzz(func(t *testing.T, stub []byte) {
		_, _, _ = parseShareEnumResponse(stub)
		_, _ = parseShareInfo2Response(stub)
		_, _, _ = parseShareInfo502Response(stub)
		_, _ = parseShareInfo1005Response(stub)
		_ = parseSecurityDescriptor(stub)
		_ = parseBindAck(stub, 1)
		// Batas keras: decoder tidak boleh melaporkan entri di atas cap.
		if entries, _, err := parseShareEnumResponse(stub); err == nil && len(entries) > smbMaxShares {
			t.Fatalf("entri %d melebihi cap %d", len(entries), smbMaxShares)
		}
	})
}

func mustFuzzHex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

// FuzzDisasmARM64Sweep: byte .text acak/termutasi → sweep ARM64 harus
// berhenti, tidak panic, dan tidak pernah melewati batas instruksi.
func FuzzDisasmARM64Sweep(f *testing.F) {
	f.Add([]byte{0x20, 0x00, 0x80, 0xd2, 0xc0, 0x03, 0x5f, 0xd6})
	f.Add([]byte{0x00, 0x00, 0x00, 0x00})
	f.Add([]byte{0xff, 0xff, 0xff, 0xff})
	f.Add([]byte{0x40, 0x00, 0x00, 0x54, 0x02, 0x00, 0x00, 0x14})
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, code []byte) {
		const maxInstr = 16
		fn := disasmARM64Function("f", 0, code, maxInstr)
		if len(fn.Instr) > maxInstr {
			t.Fatalf("instruksi %d melebihi batas %d", len(fn.Instr), maxInstr)
		}
	})
}

// FuzzCredentialScanText: teks acak/termutasi (body respons, config,
// bundle JS) → pemindai kredensial tidak boleh panic/hang dan tidak
// boleh melaporkan temuan melebihi cap per rule.
func FuzzCredentialScanText(f *testing.F) {
	f.Add([]byte("AWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE\nAWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY\n"))
	f.Add([]byte(`{"database":{"password":"Q7vL2mR9xT4wZ8kP"},"api_key":"Z3nB6cV1mQ8xL5pR"}`))
	f.Add([]byte("MAILGUN_SMTP_SERVER=smtp.mailgun.org\nMAILGUN_SMTP_LOGIN=postmaster@mg.example.com\nMAILGUN_SMTP_PASSWORD=Sup3rS3cretMailgun\n"))
	f.Add([]byte("-----BEGIN RSA PRIVATE KEY-----\nMIIabc\n-----END RSA PRIVATE KEY-----\n"))
	f.Add([]byte("token sk_live_abcdefghijklmnopqrstuvwx and ghp_1234567890abcdefghijklmnopqrstuvwxyz"))
	f.Add([]byte("Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dBjftJeZ4CVPmB92K27uhbUJU1p1r_wW1gFWFOEjXk"))
	f.Add([]byte("Authorization: Basic YWRtaW46U3VwM3JTM2NyZXRQYXNzdzByZCE="))
	f.Add([]byte("DATABASE_URL=postgres://appuser:S3cr3tP4ssw0rd@db.internal:5432/appdb"))
	f.Add([]byte("https://deploy:S3cr3tP4ssw0rd@example.com/path?api_key=Z3nB6cV1mQ8xL5pR"))
	f.Add([]byte("AZURE_CLIENT_ID=01234567-89ab-cdef-0123-456789abcdef\nAZURE_CLIENT_SECRET=Xk9mQ2vL7pR4tW1zQ8yB3"))
	f.Add([]byte{})
	f.Add([]byte("=\x00\x00:::==="))

	f.Fuzz(func(t *testing.T, text []byte) {
		raws := credScanText("fuzz", "body", text)
		if len(raws) > len(credPatterns)*credMaxMatchesPerRule+credMaxMatchesPerRule*4 {
			t.Fatalf("temuan %d melebihi batas", len(raws))
		}
		for _, r := range raws {
			// Mask tidak boleh sama dengan nilai asli untuk secret
			// panjang: itu berarti masking gagal.
			if len(r.Secret) > 12 && r.Masked == r.Secret {
				t.Fatalf("mask gagal untuk %q", r.Secret)
			}
			if r.Fingerprint == "" {
				t.Fatalf("fingerprint kosong untuk rule %s", r.Rule)
			}
		}
		// Agregasi juga harus tahan input apa pun.
		_ = credAggregate(raws, "medium")
		_ = credLooksText(text)
		_ = credParseKV(string(text))
	})
}
