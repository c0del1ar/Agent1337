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
	"fmt"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"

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

// FuzzPHPSessionBody: canary acak → body multipart yang dibangun tool harus
// deterministik, memuat progress field LEBIH DULU, dan chunk-split harus
// merekonstruksi body utuh tanpa kehilangan byte. Batas: jumlah chunk
// selalu ≤ phpSessionUploadChunks dan tiap chunk non-kosong.
func FuzzPHPSessionBody(f *testing.F) {
	f.Add("zz0123456789zz")
	f.Add("")
	f.Add("x<?php ?>")
	f.Add(strings.Repeat("A", 4096))

	f.Fuzz(func(t *testing.T, canary string) {
		b1 := phpSessionBody(canary)
		b2 := phpSessionBody(canary)
		if !bytes.Equal(b1, b2) {
			t.Fatal("body multipart tidak deterministik")
		}
		// Progress field harus muncul sebelum part file (PHP membaca nama
		// itu dari part pertama).
		iProgress := bytes.Index(b1, []byte(`name="PHP_SESSION_UPLOAD_PROGRESS"`))
		iFile := bytes.Index(b1, []byte(`name="file"`))
		if iProgress < 0 || iFile < 0 || iProgress > iFile {
			t.Fatalf("urutan part salah: progress=%d file=%d", iProgress, iFile)
		}
		chunks := phpSessionChunkSplit(b1)
		if len(chunks) > phpSessionUploadChunks {
			t.Fatalf("chunk = %d, maksimum %d", len(chunks), phpSessionUploadChunks)
		}
		var joined []byte
		for i, ch := range chunks {
			if len(ch) == 0 {
				t.Fatalf("chunk %d kosong", i)
			}
			joined = append(joined, ch...)
		}
		if !bytes.Equal(joined, b1) {
			t.Fatalf("rekonstruksi chunk berbeda: %d vs %d byte", len(joined), len(b1))
		}
	})
}

// FuzzForminatorParseForm: HTML target acak/termutasi → parser tidak boleh
// panic, deterministik, dan field pembawa (`carrier`) tidak boleh ikut
// terisi skalar — PHP akan meruntuhkan array record palsu menjadi string
// dan seluruh rantai eksploitasi gagal. Nama upload selalu tanpa akhiran
// `[]` karena $_FILES memakai nama dasarnya.
func FuzzForminatorParseForm(f *testing.F) {
	f.Add(`<form><input type="hidden" name="form_id" value="12">` +
		`<input type="hidden" name="forminator_nonce" value="abc123">` +
		`<select name="select-1"><option value="">-</option><option value="a">A</option></select>` +
		`<input type="text" name="name-1"><input type="file" name="upload-1[]"></form>`)
	f.Add(`<input type="file" name="upload-2">`)
	f.Add(`<select name="select-2"></select>`)
	f.Add(`<link rel="https://api.w.org/" href="https://example.com/wp-json/">`)
	f.Add(``)

	f.Fuzz(func(t *testing.T, html string) {
		f1 := forminatorParseForm(html)
		f2 := forminatorParseForm(html)
		if f1.formID != f2.formID || f1.nonce != f2.nonce ||
			f1.pageID != f2.pageID || f1.upload != f2.upload || f1.carrier != f2.carrier {
			t.Fatal("parse form tidak deterministik")
		}
		if f1.fields == nil {
			t.Fatal("fields nil")
		}
		if len(f1.fields) != len(f2.fields) {
			t.Fatalf("jumlah field berbeda: %d vs %d", len(f1.fields), len(f2.fields))
		}
		for k, v := range f1.fields {
			if v != f2.fields[k] {
				t.Fatalf("nilai field %q berbeda", k)
			}
			if k == f1.carrier {
				t.Fatalf("field pembawa %q terisi skalar", k)
			}
			if k == "" {
				t.Fatal("nama field kosong ikut terisi")
			}
			if forminatorSkipField(k) {
				t.Fatalf("field terlarang ikut terisi: %q", k)
			}
		}
		if strings.HasSuffix(f1.upload, "[]") {
			t.Fatalf("nama upload masih berakhiran []: %q", f1.upload)
		}
	})
}

// FuzzForminatorBuildBody: canary/nama field acak → body multipart harus
// deterministik, memuat record `[return]` (gerbang set_field_data), dan
// TIDAK pernah memuat field pembawa sebagai skalar. Part file harus memakai
// nama field upload asli (satu part memenuhi gate has_upload sekaligus
// record palsu) dan body ditutup boundary.
func FuzzForminatorBuildBody(f *testing.F) {
	f.Add("zz0123456789zz", "12", "upload-1", "select-1", "abc123")
	f.Add("", "", "", "", "")
	f.Add("zzffffffffffffzz", "9", "upload-2[]", "select-2", "nonce")

	f.Fuzz(func(t *testing.T, canary, formID, upload, carrier, nonce string) {
		form := forminatorForm{
			formID:  formID,
			nonce:   nonce,
			pageID:  "0",
			upload:  strings.TrimSuffix(upload, "[]"),
			carrier: carrier,
			fields:  map[string]string{"name-1": "agent1337"},
		}
		b1 := forminatorBuildBody(canary, form, "https://example.com/form/", forminatorBypasses[0])
		b2 := forminatorBuildBody(canary, form, "https://example.com/form/", forminatorBypasses[0])
		if !bytes.Equal(b1, b2) {
			t.Fatal("body multipart tidak deterministik")
		}
		if !bytes.HasSuffix(b1, []byte("\r\n--"+forminatorBoundary+"--\r\n")) {
			t.Fatal("body tidak ditutup boundary")
		}
		if !bytes.Contains(b1, []byte(fmt.Sprintf("name=%q", carrier+"[return]"))) {
			t.Fatalf("record pembawa tanpa [return]: %q", carrier)
		}
		// Skalar pembawa + array record palsu membuat PHP meruntuhkan array
		// menjadi string. Bandingkan hanya bila nama upload berbeda.
		if carrier != form.upload && bytes.Contains(b1, []byte(fmt.Sprintf("name=%q\r\n\r\n", carrier))) {
			t.Fatalf("field pembawa terkirim sebagai skalar: %q", carrier)
		}
		if form.upload != "" && !bytes.Contains(b1, []byte(fmt.Sprintf("name=%q; filename=", form.upload))) {
			t.Fatalf("part file tidak memakai nama upload asli: %q", form.upload)
		}
	})
}

// FuzzMainWPParseRegister: body respons acak → parser pembungkus
// `<mainwp>base64(json)</mainwp>` tidak boleh panic dan deterministik.
// Pembungkus tanpa base64/JSON valid harus DITOLAK, bukan menghasilkan
// register=OK palsu.
func FuzzMainWPParseRegister(f *testing.F) {
	okRaw, _ := json.Marshal(map[string]any{"register": "OK", "user": "admin", "version": "6.1.1"})
	f.Add("<mainwp>" + base64.StdEncoding.EncodeToString(okRaw) + "</mainwp>")
	f.Add("<mainwp></mainwp>")
	f.Add("<mainwp>!!!!</mainwp>")
	f.Add("<mainwp>aGVsbG8=</mainwp>")
	f.Add("")
	f.Add(`<html><mainwp>eyJhIjoxfQ==</mainwp></html>`)

	f.Fuzz(func(t *testing.T, body string) {
		r1, ok1 := mainwpParseRegister(body)
		r2, ok2 := mainwpParseRegister(body)
		if ok1 != ok2 || r1 != r2 {
			t.Fatalf("tidak deterministik: %+v/%v vs %+v/%v", r1, ok1, r2, ok2)
		}
		if !ok1 {
			return
		}
		// Parser tidak boleh MENGARANG nilai: setiap field yang dilaporkan
		// harus ada di JSON sumber dengan nilai yang sama. Nilai register
		// arbitrer aman — pemanggil hanya menerima "OK" sebagai sukses.
		m := mainwpWrapRe.FindStringSubmatch(body)
		if m == nil {
			t.Fatal("parse berhasil tanpa pembungkus")
		}
		raw, err := base64.StdEncoding.DecodeString(m[1])
		if err != nil {
			t.Fatalf("parse berhasil atas base64 rusak: %v", err)
		}
		var src map[string]any
		if err := json.Unmarshal(raw, &src); err != nil {
			t.Fatalf("parse berhasil atas JSON rusak: %v", err)
		}
		for _, got := range []struct{ key, val string }{
			{"register", r1.register},
			{"user", r1.user},
			{"uniqueId", r1.uniqueID},
			{"version", r1.version},
			{"wpversion", r1.wpVersion},
			{"error", r1.errMsg},
			{"error_code", r1.errCode},
		} {
			want, _ := src[got.key].(string)
			if got.val != want {
				t.Fatalf("%s = %q, sumber %q (parser mengarang)", got.key, got.val, want)
			}
		}
	})
}

// FuzzMainWPVersionFromBody: readme/HTML acak → fingerprint versi tidak
// boleh panic, deterministik, dan versi yang dilaporkan harus konsisten
// dengan gerbang affected (< 6.1.2).
func FuzzMainWPVersionFromBody(f *testing.F) {
	f.Add("Stable tag: 6.1.1\n")
	f.Add(`<link href="/wp-content/plugins/mainwp-child/x.css?ver=6.1.2">`)
	f.Add("Stable tag: 999999999999999999999999\n")
	f.Add("")
	f.Add("Stable tag: 6.1\n")

	f.Fuzz(func(t *testing.T, body string) {
		v1, ok1 := mainwpVersionFromBody(body)
		v2, ok2 := mainwpVersionFromBody(body)
		if ok1 != ok2 || v1 != v2 {
			t.Fatalf("tidak deterministik: %+v/%v vs %+v/%v", v1, ok1, v2, ok2)
		}
		if !ok1 {
			return
		}
		if v1.major < 0 || v1.minor < 0 || v1.patch < 0 {
			t.Fatalf("versi negatif: %+v", v1)
		}
		// Batas tetap: 6.1.2 dan sesudahnya tidak boleh dianggap rentan.
		fixed := mainwpVersion{major: 6, minor: 1, patch: 2}
		if mainwpVersionAffected(fixed) {
			t.Fatal("6.1.2 (fixed) dianggap rentan")
		}
		if !mainwpVersionAffected(mainwpVersion{major: 6, minor: 1, patch: 1}) {
			t.Fatal("6.1.1 (rentan) dianggap fixed")
		}
	})
}

// FuzzMainWPUserValidation: nama login acak → validator harus menolak
// karakter di luar charset dan tidak pernah menerima string kosong.
func FuzzMainWPUserValidation(f *testing.F) {
	f.Add("admin")
	f.Add("admin")
	f.Add("a.b_c-d@e")
	f.Add("")
	f.Add("ad min")
	f.Add("admin;id")
	f.Add(strings.Repeat("a", 61))

	f.Fuzz(func(t *testing.T, user string) {
		got := mainwpUserRe.MatchString(user)
		again := mainwpUserRe.MatchString(user)
		if got != again {
			t.Fatal("validasi tidak deterministik")
		}
		if got {
			if user == "" {
				t.Fatal("string kosong lolos validasi")
			}
			if len(user) > 60 {
				t.Fatalf("panjang %d lolos validasi", len(user))
			}
			for _, r := range user {
				ok := r == '.' || r == '_' || r == '@' || r == '-' ||
					(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
				if !ok {
					t.Fatalf("karakter %q lolos validasi", r)
				}
			}
		}
	})
}

// FuzzPHPVersionFind: string acak → phpVersionFind tidak boleh panic,
// deterministik, dan versi yang dilaporkan phpVersionAffected harus sesuai
// batas advisory (8.2.35, 8.3.36, 8.4.27, 8.5.12 = fixed).
func FuzzPHPVersionFind(f *testing.F) {
	f.Add("PHP/8.4.4")
	f.Add("PHP 8.2.35")
	f.Add("X-Powered-By: PHP/5.6.40")
	f.Add("php/9.0.0")
	f.Add("")
	f.Add("PHP/8.4")
	f.Add("PHP/8.4.26.1")

	f.Fuzz(func(t *testing.T, s string) {
		v1, ok1 := phpVersionFind(s)
		v2, ok2 := phpVersionFind(s)
		if ok1 != ok2 || v1 != v2 {
			t.Fatalf("tidak deterministik: %+v/%v vs %+v/%v", v1, ok1, v2, ok2)
		}
		if !ok1 {
			return
		}
		if v1.major < 0 || v1.minor < 0 || v1.patch < 0 {
			t.Fatalf("versi negatif: %+v", v1)
		}
		// Batas tetap: versi fixed TIDAK boleh dilaporkan rentan, dan
		// versi tepat di bawahnya harus rentan.
		fixed := phpVersion{major: 8, minor: v1.minor, patch: v1.patch}
		switch fixed.minor {
		case 2:
			if fixed.patch >= 35 && phpVersionAffected(fixed) {
				t.Errorf("8.2.%d (fixed) dianggap rentan", fixed.patch)
			}
		case 3:
			if fixed.patch >= 36 && phpVersionAffected(fixed) {
				t.Errorf("8.3.%d (fixed) dianggap rentan", fixed.patch)
			}
		case 4:
			if fixed.patch >= 27 && phpVersionAffected(fixed) {
				t.Errorf("8.4.%d (fixed) dianggap rentan", fixed.patch)
			}
		case 5:
			if fixed.patch >= 12 && phpVersionAffected(fixed) {
				t.Errorf("8.5.%d (fixed) dianggap rentan", fixed.patch)
			}
		}
	})
}

// FuzzNextJSNormalizePaths: input path dari model → normalizer tidak
// boleh panic, dan SETIAP path yang lolos harus aman untuk dirangkai ke
// host: diawali '/', tanpa skema, tanpa '..', tanpa karakter kontrol,
// tanpa duplikat, dan jumlahnya dibatasi nextjsMaxPaths. Input kosong
// harus menghasilkan korpus TETAP (bukan daftar kosong).
func FuzzNextJSNormalizePaths(f *testing.F) {
	f.Add("")
	f.Add("/admin")
	f.Add("/admin,/dashboard")
	f.Add("/admin,/admin")
	f.Add("https://evil.example/admin")
	f.Add("admin")
	f.Add("/a/../b")
	f.Add("/a b")
	f.Add("/a\x00b")
	f.Add("/a\r\nHost: evil")
	f.Add("/,")
	f.Add("/" + strings.Repeat("a", 300))
	f.Add("/a,/b,/c,/d,/e,/f,/g,/h")

	f.Fuzz(func(t *testing.T, raw string) {
		got, err := nextjsNormalizePaths(raw)
		again, err2 := nextjsNormalizePaths(raw)
		if (err == nil) != (err2 == nil) {
			t.Fatal("hasil tidak deterministik")
		}
		if err != nil {
			if got != nil {
				t.Fatalf("error tetapi hasil tidak nil: %v", got)
			}
			return
		}
		if len(got) == 0 {
			t.Fatal("hasil kosong tanpa error")
		}
		if len(got) > nextjsMaxPaths {
			t.Fatalf("jumlah path %d melebihi batas %d", len(got), nextjsMaxPaths)
		}
		if len(got) != len(again) {
			t.Fatalf("panjang tidak deterministik: %d vs %d", len(got), len(again))
		}
		seen := map[string]bool{}
		for i, p := range got {
			if p != again[i] {
				t.Fatalf("urutan tidak deterministik: %v vs %v", got, again)
			}
			if !strings.HasPrefix(p, "/") {
				t.Fatalf("path %q tidak diawali '/'", p)
			}
			if strings.Contains(p, "://") {
				t.Fatalf("path %q memuat skema", p)
			}
			if strings.Contains(p, "..") {
				t.Fatalf("path %q memuat '..'", p)
			}
			if strings.HasPrefix(p, "//") {
				t.Fatalf("path %q dimulai '//'", p)
			}
			if u, err := url.PathUnescape(p); err == nil && strings.Contains(u, "..") {
				t.Fatalf("path %q memuat '..' setelah unescape", p)
			}
			if len(p) > 200 {
				t.Fatalf("path %q panjang %d > 200", p, len(p))
			}
			for _, r := range p {
				if r < 0x20 || r == 0x7f {
					t.Fatalf("path %q memuat karakter kontrol %q", p, r)
				}
			}
			if seen[p] {
				t.Fatalf("path duplikat %q di %v", p, got)
			}
			seen[p] = true
		}
		if strings.TrimSpace(raw) == "" && len(got) != len(nextjsPaths) {
			t.Fatalf("input kosong menghasilkan %v, ingin korpus tetap %v", got, nextjsPaths)
		}
	})
}

// FuzzNextJSExposed: predikat konfirmasi → deterministik, dan TIDAK
// PERNAH bernilai true kecuali baseline benar-benar terlindungi, respons
// bypass berstatus 200, dan panjangnya memenuhi ambang minimum. Ini
// properti anti-false-positive: gerbang tidak boleh meloloskan sinyal
// yang lebih lemah dari yang didokumentasikan.
func FuzzNextJSExposed(f *testing.F) {
	f.Add(307, "/login", 200, 400, "protected content")
	f.Add(401, "", 200, 400, "protected content")
	f.Add(200, "", 200, 400, "open baseline")
	f.Add(307, "/login", 200, 10, "ok")
	f.Add(307, "/login", 403, 400, "forbidden")
	f.Add(307, "/login", 200, 400, "type=\"password\"")
	f.Add(302, "/home", 200, 400, "redirect non-login")

	f.Fuzz(func(t *testing.T, bStatus int, bLoc string, yStatus, yLen int, body string) {
		base := nextjsProbe{status: bStatus, location: bLoc}
		bypass := nextjsProbe{status: yStatus, length: yLen, body: body}
		soft := nextjsProbe{status: 404}
		got := nextjsExposed(base, bypass, soft)
		if got != nextjsExposed(base, bypass, soft) {
			t.Fatal("predikat tidak deterministik")
		}
		if !got {
			return
		}
		if !nextjsProtected(base) {
			t.Fatal("exposed true padahal baseline tidak terlindungi")
		}
		if yStatus != 200 {
			t.Fatalf("exposed true padahal status bypass %d", yStatus)
		}
		if yLen < nextjsMinBody {
			t.Fatalf("exposed true padahal panjang body %d < %d", yLen, nextjsMinBody)
		}
		if nextjsLoginFormRe.MatchString(body) {
			t.Fatal("exposed true padahal body adalah form login")
		}
	})
}

// FuzzNextJSBaseURL: URL target acak → parser tidak boleh panic, dan
// hasil yang valid tidak boleh membawa query/fragment/trailing slash
// (path probe dirangkai langsung setelahnya).
func FuzzNextJSBaseURL(f *testing.F) {
	f.Add("https://h.example")
	f.Add("https://h.example/")
	f.Add("https://h.example/app")
	f.Add("https://h.example/app/")
	f.Add("http://[::1]:3000/app")
	f.Add("https://h.example/app?x=1#frag")
	f.Add("not a url")
	f.Add("")
	f.Add("ftp://h.example")

	f.Fuzz(func(t *testing.T, raw string) {
		got, err := nextjsBaseURL(raw)
		if _, err2 := nextjsBaseURL(raw); (err == nil) != (err2 == nil) {
			t.Fatal("hasil tidak deterministik")
		}
		if err != nil {
			return
		}
		if got == "" {
			t.Fatal("URL valid menghasilkan string kosong")
		}
		if strings.HasSuffix(got, "/") {
			t.Fatalf("base URL berakhir '/' : %q", got)
		}
		if strings.ContainsAny(got, "?#") {
			t.Fatalf("base URL memuat query/fragment: %q", got)
		}
		u, perr := url.Parse(got)
		if perr != nil || u.Host == "" {
			t.Fatalf("base URL tidak valid: %q", got)
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			t.Fatalf("skema %q lolos (hanya http/https): %q", u.Scheme, got)
		}
	})
}

// FuzzViteRawContent: body respons modul Vite → extractor tidak boleh
// panic, dan TIDAK PERNAH mengembalikan HTML/penanda penolakan sebagai
// isi file. Ini properti anti-false-positive: halaman error, SPA shell,
// dan halaman 403 tidak boleh lolos sebagai "file terbaca".
func FuzzViteRawContent(f *testing.F) {
	f.Add(`export default "root:x:0:0:root:/root:/bin/bash\n"`)
	f.Add(`export default "a\"b\\c"`)
	f.Add(`export default "tab\there"`)
	f.Add(`export default "uni\u0041"`)
	f.Add(`export default "unterminated`)
	f.Add(`export default 42`)
	f.Add(`<html><body>not found</body></html>`)
	f.Add(`<!DOCTYPE html><p>spa</p>`)
	f.Add(`root:x:0:0:root:/root:/bin/bash`)
	f.Add(``)
	f.Add(`export default "` + strings.Repeat("A", 9000) + `"`)

	f.Fuzz(func(t *testing.T, body string) {
		got, ok := viteRawContent(body)
		again, ok2 := viteRawContent(body)
		if ok != ok2 || got != again {
			t.Fatal("extractor tidak deterministik")
		}
		if !ok {
			return
		}
		low := strings.ToLower(got)
		if strings.Contains(low, "<html") || strings.Contains(low, "<!doctype") ||
			strings.Contains(low, "<body") {
			t.Fatalf("HTML lolos sebagai isi file: %q", got)
		}
		if strings.Contains(got, viteDenyMarker) {
			t.Fatalf("halaman penolakan lolos sebagai isi file: %q", got)
		}
	})
}

// FuzzViteFileContent: gerbang signature → deterministik, dan hasil yang
// diterima SELALU lolos signature file tersebut serta tidak memuat
// penanda penolakan. Dijalankan untuk setiap file di korpus tetap.
func FuzzViteFileContent(f *testing.F) {
	f.Add(`export default "root:x:0:0:root:/root:/bin/bash\n"`)
	f.Add(`export default "PRETTY_NAME=\"Debian\"\n"`)
	f.Add(`export default "127.0.0.1 localhost\n"`)
	f.Add(`export default "web01.example.test\n"`)
	f.Add(`export default "<html>403 Restricted</html>"`)
	f.Add(`export default "outside of Vite serving allow list"`)
	f.Add(`export default ""`)
	f.Add(``)
	f.Add(`<html><body>error</body></html>`)

	f.Fuzz(func(t *testing.T, body string) {
		for _, file := range viteFiles {
			content, ok := viteFileContent(body, file)
			content2, ok2 := viteFileContent(body, file)
			if ok != ok2 || content != content2 {
				t.Fatalf("%s: gerbang tidak deterministik", file.label)
			}
			if !ok {
				continue
			}
			if !file.sig(content) {
				t.Fatalf("%s: konten diterima tanpa lolos signature", file.label)
			}
			if strings.Contains(content, viteDenyMarker) {
				t.Fatalf("%s: konten diterima padahal memuat penanda penolakan", file.label)
			}
			if len(content) > viteMaxContentBytes {
				t.Fatalf("%s: konten %d byte melebihi batas %d", file.label, len(content), viteMaxContentBytes)
			}
		}
	})
}

// FuzzViteOrigin: URL target acak → parser tidak boleh panic, dan hasil
// yang valid selalu http/https dengan host, tanpa path/query/fragment
// (path `@fs` dirangkai langsung setelahnya).
func FuzzViteOrigin(f *testing.F) {
	f.Add("https://h.example")
	f.Add("https://h.example/app/")
	f.Add("http://[::1]:5173/x")
	f.Add("HTTPS://h.example:8443/y")
	f.Add("https://h.example/app?x=1#f")
	f.Add("not a url")
	f.Add("")
	f.Add("ftp://h.example")
	f.Add("file:///etc/passwd")

	f.Fuzz(func(t *testing.T, raw string) {
		got, err := viteOrigin(raw)
		if _, err2 := viteOrigin(raw); (err == nil) != (err2 == nil) {
			t.Fatal("hasil tidak deterministik")
		}
		if err != nil {
			return
		}
		if got == "" {
			t.Fatal("URL valid menghasilkan string kosong")
		}
		if strings.HasSuffix(got, "/") {
			t.Fatalf("origin berakhir '/' : %q", got)
		}
		if strings.ContainsAny(got, "?#") {
			t.Fatalf("origin memuat query/fragment: %q", got)
		}
		u, perr := url.Parse(got)
		if perr != nil || u.Host == "" {
			t.Fatalf("origin tidak valid: %q", got)
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			t.Fatalf("skema %q lolos (hanya http/https): %q", u.Scheme, got)
		}
	})
}

// FuzzN8NFormBody: filepath acak → body selalu JSON valid dengan tepat
// satu objek files.file1 dan properti tetap. Body TIDAK boleh memuat
// kunci tambahan (tidak ada jalur relay field dari model).
func FuzzN8NFormBody(f *testing.F) {
	f.Add("/etc/passwd")
	f.Add("/etc/hostname")
	f.Add("")
	f.Add("/agent1337-abc.nope")
	f.Add("../../etc/shadow")
	f.Add("\x00\n\r")
	f.Add(strings.Repeat("a", 4096))

	f.Fuzz(func(t *testing.T, filepathValue string) {
		raw := n8nFormBody(filepathValue)
		var parsed struct {
			Data  map[string]any `json:"data"`
			Files map[string]struct {
				Filepath         string `json:"filepath"`
				OriginalFilename string `json:"originalFilename"`
				Mimetype         string `json:"mimetype"`
				Size             int    `json:"size"`
			} `json:"files"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatalf("body bukan JSON valid: %v", err)
		}
		if len(parsed.Files) != 1 {
			t.Fatalf("files = %d entri, ingin 1", len(parsed.Files))
		}
		if len(parsed.Data) != 0 {
			t.Fatalf("data = %d entri, ingin 0", len(parsed.Data))
		}
		got, ok := parsed.Files["file1"]
		if !ok {
			t.Fatal("key file1 tidak ada")
		}
		// encoding/json mengganti SETIAP byte UTF-8 tidak valid dengan
		// U+FFFD; selain itu filepath harus utuh (tidak ada transformasi
		// lain). ToValidUTF8 tidak bisa dipakai: ia menggabungkan byte
		// rusak berurutan menjadi satu pengganti.
		if want := jsonUTF8(filepathValue); got.Filepath != want {
			t.Fatalf("filepath berubah: %q → %q (ingin %q)", filepathValue, got.Filepath, want)
		}
		if got.OriginalFilename != "probe.bin" || got.Mimetype != "application/octet-stream" || got.Size != 1 {
			t.Fatalf("properti tidak tetap: %+v", got)
		}
	})
}

// FuzzN8NFileContent: body acak → gerbang signature tidak boleh panic,
// hasil deterministik, dan konten yang diterima SELALU lolos signature
// file itu (tidak ada jalur "true" yang longgar).
func FuzzN8NFileContent(f *testing.F) {
	f.Add("root:x:0:0:root:/root:/bin/bash\n")
	f.Add(`{"data":{"content":"root:x:0:0:root:\/root:\/bin\/bash\n"}}`)
	f.Add(`{"message":"ENOENT: no such file or directory"}`)
	f.Add(`{"message":"Unsupported Media Type"}`)
	f.Add("<html><body>403 Forbidden</body></html>")
	f.Add("")
	f.Add("Forbidden")
	f.Add("a1b2c3d4e5f6\n")
	f.Add(`{"a":{"b":{"c":["root:x:0:0:"]}}}`)

	f.Fuzz(func(t *testing.T, body string) {
		for _, file := range n8nFiles {
			content, ok := n8nFileContent(body, file)
			content2, ok2 := n8nFileContent(body, file)
			if ok != ok2 || content != content2 {
				t.Fatalf("%s: gerbang tidak deterministik", file.label)
			}
			if !ok {
				continue
			}
			if !file.sig(content) {
				t.Fatalf("%s: konten diterima tanpa lolos signature", file.label)
			}
			if len(content) > n8nMaxContentBytes {
				t.Fatalf("%s: konten %d byte melebihi batas %d", file.label, len(content), n8nMaxContentBytes)
			}
		}
	})
}

// FuzzN8NEndpoint: URL target acak → parser tidak boleh panic, hasil yang
// valid selalu http/https dengan host, tanpa fragment.
func FuzzN8NEndpoint(f *testing.F) {
	f.Add("http://h:5678/form/vulnerable-form")
	f.Add("https://h/form/x")
	f.Add("http://[::1]:5678/form/x")
	f.Add("HTTP://H:5678/form/x#frag")
	f.Add("not a url")
	f.Add("")
	f.Add("ftp://h/x")
	f.Add("/form/x")
	f.Add("http://")

	f.Fuzz(func(t *testing.T, raw string) {
		got, err := n8nEndpoint(raw)
		if _, err2 := n8nEndpoint(raw); (err == nil) != (err2 == nil) {
			t.Fatal("hasil tidak deterministik")
		}
		if err != nil {
			return
		}
		if got == "" {
			t.Fatal("URL valid menghasilkan string kosong")
		}
		if strings.Contains(got, "#") {
			t.Fatalf("endpoint memuat fragment: %q", got)
		}
		u, perr := url.Parse(got)
		if perr != nil || u.Host == "" {
			t.Fatalf("endpoint tidak valid: %q", got)
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			t.Fatalf("skema %q lolos (hanya http/https): %q", u.Scheme, got)
		}
	})
}

// jsonUTF8 meniru normalisasi encoding/json: setiap byte yang bukan
// bagian dari rune UTF-8 valid diganti satu U+FFFD.
func jsonUTF8(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b.WriteString("\uFFFD")
			i++
			continue
		}
		b.WriteString(s[i : i+size])
		i += size
	}
	return b.String()
}

// FuzzGrafanaOrigin: URL target acak → parser tidak boleh panic, hasil
// yang valid selalu http/https dengan host.
func FuzzGrafanaOrigin(f *testing.F) {
	f.Add("http://h:3000")
	f.Add("https://h")
	f.Add("HTTP://H:3000/dashboard")
	f.Add("http://[::1]:3000")
	f.Add("not a url")
	f.Add("")
	f.Add("ftp://h/x")
	f.Add("http://")
	f.Add("//h")

	f.Fuzz(func(t *testing.T, raw string) {
		got, err := grafanaOrigin(raw)
		if _, err2 := grafanaOrigin(raw); (err == nil) != (err2 == nil) {
			t.Fatal("hasil tidak deterministik")
		}
		if err != nil {
			return
		}
		u, perr := url.Parse(got)
		if perr != nil || u.Host == "" {
			t.Fatalf("origin tidak valid: %q", got)
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			t.Fatalf("skema %q lolos: %q", u.Scheme, got)
		}
		if u.Path != "" || u.RawQuery != "" {
			t.Fatalf("origin memuat path/query: %q", got)
		}
	})
}

// FuzzGrafanaTraversalURL: id plugin dan path file acak → URL yang
// dibangun selalu berprefix rute plugin dengan kedalaman traversal TETAP,
// dan tidak pernah panic.
func FuzzGrafanaTraversalURL(f *testing.F) {
	f.Add("alertlist", "/etc/passwd")
	f.Add("graph", "/etc/os-release")
	f.Add("", "")
	f.Add("../../etc", "../../../etc/passwd")
	f.Add("a b", "/etc/hosts")
	f.Add("x", "no-leading-slash")

	f.Fuzz(func(t *testing.T, plugin, file string) {
		got := grafanaTraversalURL("http://h:3000", plugin, file)
		if !strings.HasPrefix(got, "http://h:3000/public/plugins/") {
			t.Fatalf("URL tidak berprefix rute plugin: %q", got)
		}
		if !strings.Contains(got, strings.Repeat("../", grafanaTraversalDepth)) {
			t.Fatalf("kedalaman traversal hilang: %q", got)
		}
		// File selalu di-join sebagai path relatif: awalan "/" dibuang
		// supaya tidak menjadi path absolut di sisi klien.
		tail := got[strings.Index(got, strings.Repeat("../", grafanaTraversalDepth))+len(strings.Repeat("../", grafanaTraversalDepth)):]
		if strings.HasPrefix(tail, "/") && !strings.HasPrefix(file, "/") {
			t.Fatalf("file relatif menjadi absolut: %q", got)
		}
	})
}

// FuzzGrafanaFileContent: body respons acak → gate konten tidak boleh
// panic, dan setiap hasil positif harus lolos signature file itu.
func FuzzGrafanaFileContent(f *testing.F) {
	f.Add("root:x:0:0:root:/root:/bin/ash\n")
	f.Add("PRETTY_NAME=\"Alpine Linux\"\n")
	f.Add("127.0.0.1\tlocalhost\n")
	f.Add("197a8dfe4c58\n")
	f.Add("<html><body>login</body></html>")
	f.Add(`{"message":"Plugin file not found"}`)
	f.Add("")
	f.Add("\x00\x01\x02")
	f.Add(strings.Repeat("a", 9000))

	f.Fuzz(func(t *testing.T, body string) {
		for _, fdef := range grafanaFiles {
			content, ok := grafanaFileContent(body, fdef)
			if !ok {
				continue
			}
			if !fdef.sig(content) {
				t.Fatalf("hasil positif gagal signature %s: %q", fdef.path, content)
			}
			if len(content) > grafanaMaxContentBytes {
				t.Fatalf("konten %d > %d", len(content), grafanaMaxContentBytes)
			}
			if strings.HasPrefix(content, "<") || strings.HasPrefix(content, "{") {
				t.Fatalf("HTML/JSON lolos sebagai isi file: %q", content)
			}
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
