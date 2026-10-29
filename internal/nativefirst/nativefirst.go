// Package nativefirst mencegah agent memakai shell_run untuk pekerjaan yang
// sudah ditutupi tool native (PLAN/11 §2b).
//
// Yang dikembalikan paket ini BUKAN security boundary. Itu urusan
// shellrisk + confirmation gate. Ini lapisan kualitas hasil: tool native
// menghasilkan baris terstruktur yang masuk ke task_results, HTML report,
// dan matriks ATT&CK, sedangkan output tool eksternal hanya menjadi
// artifact teks (Q9).
//
// Konsekuensinya, paket ini harus bebas false positive. Aturannya:
//
//   - Hanya baris perintah pertama yang dilihat. "echo nmap" bukan nmap.
//   - Hanya argv[0] (basename) yang dicocokkan, sehingga "find / -name ffuf"
//     tidak memicu apa pun.
//   - Perintah majemuk (pipeline, chaining, redirect, substitusi,
//     backgrounding) SELALU lolos ke shell_run. "curl -I x | grep nginx"
//     adalah pekerjaan yang tidak bisa diekspresikan sebagai satu tool
//     native, dan itulah penggunaan shell yang sah. Menolaknya akan membuat
//     pengguna mematikan gate ini, jadi longgar di sini dan ketat di
//     klasifikasi risiko.
package nativefirst

import (
	"path/filepath"
	"strings"
)

// Suggestion adalah hasil pencocokan: perintah shell ini punya padanan
// native yang lebih baik.
type Suggestion struct {
	Tool   string // nama tool native yang harus dipakai
	Why    string // alasan singkat untuk ditampilkan ke model/user
	Binary string // binary shell yang memicu pencocokan
}

// rule adalah satu baris tabel §2b.
//
// Urutan rules penting dan tidak boleh diubah: mode spesifik harus dicek
// sebelum mode umum. "dig axfr" akan selalu cocok dengan rule "dig" biasa
// juga, sehingga dns_axfr harus diperiksa lebih dulu.
type rule struct {
	tool    string
	why     string
	trigger []string
	match   func(fs []string) bool
}

func argv0(fs []string) string {
	if len(fs) == 0 {
		return ""
	}
	return filepath.Base(fs[0])
}

// fieldsFromBarisCommand memecah baris pertama menjadi token whitespace.
func fieldsFromBarisCommand(head string) []string { return strings.Fields(head) }

// hasValue mendeteksi flag persis, termasuk bentuk --flag=nilai.
func hasValue(fs []string, names ...string) bool {
	for _, f := range fs[1:] {
		for _, n := range names {
			if f == n || strings.HasPrefix(f, n+"=") {
				return true
			}
		}
	}
	return false
}

// hasShortFlag mendeteksi huruf di dalam cluster flag pendek, sehingga
// -z, -vz, dan -zv semuanya dikenali sebagai "z".
func hasShortFlag(fs []string, letter byte) bool {
	for _, f := range fs[1:] {
		if len(f) < 2 || f[0] != '-' || f[1] == '-' {
			continue
		}
		if strings.IndexByte(f[1:], letter) >= 0 {
			return true
		}
	}
	return false
}

// anyOf benar bila salah satu predikat terpenuhi; dipakai untuk "atau".
func anyOf(fs []string, preds ...func([]string) bool) bool {
	for _, p := range preds {
		if p(fs) {
			return true
		}
	}
	return false
}

func any(fs []string, want ...string) bool {
	for _, w := range want {
		for _, f := range fs[1:] {
			if f == w || strings.HasPrefix(f, w+"=") {
				return true
			}
		}
	}
	return false
}

func always([]string) bool { return true }

// rules diurutkan dari paling spesifik ke paling umum.
var rules = []rule{
	// --- mode spesifik lebih dulu -------------------------------------
	{
		tool: "dns_axfr", why: "zone transfer (AXFR)",
		trigger: []string{"dig", "host", "nslookup"},
		match: func(fs []string) bool {
			switch argv0(fs) {
			case "dig":
				return hasValue(fs, "axfr")
			case "host":
				return hasShortFlag(fs, 'l')
			case "nslookup":
				// nslookup melakukan AXFR dengan -l, atau -type=AXFR.
				return hasShortFlag(fs, 'l') || hasValue(fs, "-type=AXFR", "type=AXFR")
			}
			return false
		},
	},
	{
		tool: "dns_records", why: "rincian record DNS per nama",
		trigger: []string{"dig", "host", "nslookup"},
		match:   always,
	},
	{
		tool: "dns_enum", why: "enumerasi subdomain dari wordlist",
		trigger: []string{"dnsrecon", "dnsenum", "fierce"},
		match:   always,
	},
	{
		tool: "whois_lookup", why: "intel registrasi domain/IP (WHOIS)",
		trigger: []string{"whois"},
		match:   always,
	},
	{
		tool: "email_osint", why: "profil identitas email (MX, gravatar, heuristik)",
		trigger: []string{"theharvester", "holehe"},
		match:   always,
	},
	{
		tool: "username_profile", why: "profil akun dari username di banyak platform",
		trigger: []string{"sherlock", "maigret", "socialscan"},
		match:   always,
	},
	{
		// Pencarian web dari terminal: hasilnya baris terstruktur yang
		// bisa dirantai ke http_probe/web_crawl, bukan teks terminal.
		tool: "web_search", why: "pencarian web terbuka (dork profil)",
		trigger: []string{"ddgr", "googler"},
		match:   always,
	},
	{
		tool: "wayback_urls", why: "URL historis dari arsip web",
		trigger: []string{"waybackurls", "gau"},
		match:   always,
	},
	{
		tool: "subdomain_takeover", why: "deteksi kandidat subdomain takeover",
		trigger: []string{"subjack"},
		match:   always,
	},
	{
		tool: "phone_intel", why: "parsing & klasifikasi nomor telepon",
		trigger: []string{"phoneinfoga"},
		match:   always,
	},
	{
		tool: "ip_geo", why: "geolokasi + ASN alamat IP",
		trigger: []string{"ipinfo", "geoiplookup"},
		match:   always,
	},
	{
		// Hanya subcommand "host" (intel IP pasif). "shodan search",
		// "shodan scan", dll. tidak punya padanan native dan harus lolos.
		tool: "shodan_internetdb", why: "intel IP pasif (port/hostname/CVE)",
		trigger: []string{"shodan"},
		match:   func(fs []string) bool { return len(fs) > 1 && fs[1] == "host" },
	},
	{
		tool: "web_fuzz", why: "path/directory fuzzing dari wordlist",
		trigger: []string{"dirb", "dirbuster", "gobuster", "feroxbuster", "wfuzz", "ffuf"},
		match:   always,
	},
	// Eksploitasi native (T1–T5): alat eksternal yang mengotomasi kelas
	// kerentanan yang sama dipetakan ke tool native — hasilnya terstruktur
	// (rows + artifact), bounded, dan lewat gate persetujuan user.
	// Trigger unik per binary; tidak ada yang tumpang tindih dengan rule
	// lain di tabel ini.
	{
		tool: "sql_inject", why: "konfirmasi SQL injection + metadata bounded",
		trigger: []string{"sqlmap", "ghauri"},
		match:   always,
	},
	{
		tool: "command_inject", why: "konfirmasi OS command injection + output recon bounded",
		trigger: []string{"commix"},
		match:   always,
	},
	{
		tool: "lfi_read", why: "konfirmasi path traversal/LFI + baca file well-known bounded",
		trigger: []string{"lfisuite", "dotdotpwn"},
		match:   always,
	},
	{
		tool: "ssti_eval", why: "konfirmasi server-side template injection (aritmetika canary)",
		trigger: []string{"tplmap"},
		match:   always,
	},
	{
		tool: "ssrf_fetch", why: "konfirmasi SSRF via endpoint metadata internal tetap",
		trigger: []string{"ssrfmap"},
		match:   always,
	},
	// Eksploitasi native lanjutan (T6–T7): shell RCE dan framework CVE
	// punya jalur native yang bounded — korpus gadget/check TETAP, perintah
	// recon tetap, gate persetujuan user. msfconsole/msf memetakan ke
	// cve_poc (verifikasi CVE bernama), searchsploit ke exploit_intel
	// (intel PoC offline, bukan eksekusi skrip).
	{
		tool: "cve_poc", why: "verifikasi CVE bernama via korpus PoC tetap (tanpa eksekusi skrip pihak ketiga)",
		trigger: []string{"msfconsole", "msf"},
		match:   always,
	},
	{
		tool: "exploit_intel", why: "intel PoC/CVE offline (bukan eksekusi)",
		trigger: []string{"searchsploit"},
		match:   always,
	},
	// Eksploitasi native lanjutan (T8–T11): scanner eksternal untuk kelas
	// kerentanan yang sama dipetakan ke tool native — korpus tetap, bounded,
	// gate persetujuan user. Trigger unik per binary.
	{
		tool: "xxe_verify", why: "verifikasi XXE (in-band/error/blind-OOB) via korpus tetap",
		trigger: []string{"xxeinjector", "xxeinjector.rb", "xxer", "xxeserv"},
		match:   always,
	},
	{
		tool: "nosql_inject", why: "konfirmasi NoSQL injection (operator $ne/$eq + error) bounded",
		trigger: []string{"nosqlmap"},
		match:   always,
	},
	{
		tool: "jwt_audit", why: "audit JWT (alg-none, dictionary secret lemah tetap, kid path)",
		trigger: []string{"jwt_tool", "jwt-cracker", "jwtcrack"},
		match:   always,
	},
	{
		tool: "port_scan", why: "pemindaian port",
		trigger: []string{"nmap", "masscan", "naabu"},
		match:   always,
	},
	{
		tool: "snmp_walk", why: "enumerasi SNMP/MIB (v2c GETNEXT)",
		trigger: []string{"snmpwalk", "snmpbulkwalk", "snmp-check"},
		match:   always,
	},
	{
		tool: "discover_hosts", why: "penemuan host hidup",
		trigger: []string{"hping"},
		match:   always,
	},
	{
		// nc tanpa -z hanya membuka koneksi; itu bukan pemindaian port
		// dan tidak selalu bisa diterjemahkan ke tool native.
		tool: "discover_hosts", why: "pemindaian host via koneksi TCP",
		trigger: []string{"nc", "ncat", "netcat"},
		match:   func(fs []string) bool { return hasShortFlag(fs, 'z') },
	},
	{
		tool: "http_probe", why: "probe HTTP",
		trigger: []string{"httpx", "whatweb"},
		match:   always,
	},
	{
		tool: "http_probe", why: "probe header HTTP",
		trigger: []string{"curl"},
		match: func(fs []string) bool {
			if !anyOf(fs, func(f []string) bool { return hasValue(f, "-I", "--head") }) {
				return false
			}
			// Kalau ada flag yang menyimpan/mengubah request, ini bukan
			// lagi probe sederhana.
			bad := []string{"-o", "--output", "-X", "--request", "--data", "-d",
				"-F", "--form", "-T", "--upload-file", "-r", "--range"}
			for _, b := range bad {
				if hasValue(fs, b) {
					return false
				}
			}
			return true
		},
	},
	{
		tool: "tls_inspect", why: "inspeksi sertifikat TLS",
		trigger: []string{"openssl"},
		match: func(fs []string) bool {
			if !any(fs, "s_client") {
				return false
			}
			// Hanya flag yang benar-benar mencetak sertifikat. "-connect"
			// sengaja tidak di sini: s_client -connect saja hanya handshake
			// TLS, bukan inspeksi sertifikat.
			return hasValue(fs, "-showcerts", "-servername", "-brief")
		},
	},
	{
		tool: "metadata_extract", why: "metadata dokumen/gambar (EXIF dll.)",
		trigger: []string{"exiftool"},
		match:   always,
	},
}

// Register menambah rule always-match ke tabel §2b untuk binary eksternal
// milik tool wrapper (ticket #64, binary wrapper pattern): pemanggilan
// shell langsung ke binary tersebut diarahkan ke tool wrapper-nya —
// hasilnya baris terstruktur seperti tool native, bukan teks terminal
// (Q9). Dipanggil dari constructor tool wrapper saat startup; tabel
// dianggap beku setelah itu, bukan ditulis saat Match berjalan.
func Register(tool, why string, binaries ...string) {
	if tool == "" || why == "" || len(binaries) == 0 {
		panic("nativefirst: Register butuh tool, alasan, dan minimal satu binary")
	}
	rules = append(rules, rule{tool: tool, why: why, trigger: binaries, match: always})
}

// Match mengembalikan saran native untuk command, atau ok=false kalau
// perintahnya tidak punya padanan native.
func Match(command string) (Suggestion, bool) {
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return Suggestion{}, false
	}
	// Ambil bagian sebelum operator majemuk pertama. Kalau ada operator,
	// ini perintah majemuk: biarkan lewat ke shell_run apa adanya.
	head, compound := splitOnCompound(cmd)
	if compound {
		return Suggestion{}, false
	}
	fs := fieldsFromBarisCommand(head)
	if len(fs) == 0 {
		return Suggestion{}, false
	}
	bin := argv0(fs)
	if bin == "" || strings.HasPrefix(bin, "-") {
		return Suggestion{}, false
	}
	for _, r := range rules {
		if !containsFold(r.trigger, bin) {
			continue
		}
		if r.match(fs) {
			return Suggestion{Tool: r.tool, Why: r.why, Binary: bin}, true
		}
	}
	return Suggestion{}, false
}

// splitOnCompound memotong baris pada operator majemuk pertama. "<" dan
// "<<" termasuk redirect input, jadi "openssl s_client -connect x < /dev/null"
// ikut diperlakukan sebagai perintah majemuk.
func splitOnCompound(line string) (head string, compound bool) {
	for _, op := range []string{"&&", "||", "|", ";", ">", ">>", "<", "<<", "$(", "`", "&", "\n"} {
		if i := strings.Index(line, op); i >= 0 {
			return line[:i], true
		}
	}
	return line, false
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

// TargetTools mengembalikan nama tool native yang dirujuk oleh tabel §2b,
// tanpa duplikat dan dalam urutan kemunculan. Dipakai registry untuk
// memverifikasi bahwa setiap saran benar-benar menunjuk tool yang ada.
func TargetTools() []string {
	seen := make(map[string]bool, len(rules))
	var out []string
	for _, r := range rules {
		if seen[r.tool] {
			continue
		}
		seen[r.tool] = true
		out = append(out, r.tool)
	}
	return out
}

// Message mengembalikan teks penolakan untuk model dan user.
func Message(s Suggestion) string {
	return "perintah `" + s.Binary + "` (" + s.Why + ") sudah ditangani tool native `" +
		s.Tool + "`. Pakai tool itu: hasilnya terstruktur dan masuk ke report. " +
		"Kalau memang butuh `shell_run`, aktifkan override di Settings " +
		"(override tercatat di audit sebagai keputusan user)."
}
