package nativefirst

import "testing"

// TestMatchTable mengunci setiap baris tabel §2b. Kalau tabel berubah,
// test ini harus ikut berubah secara sadar, bukan diam-diam.
func TestMatchTable(t *testing.T) {
	cases := []struct {
		command string
		tool    string
	}{
		{"nmap -sV 10.0.0.1", "port_scan"},
		{"nmap -p 1-65535 --open 10.0.0.0/24", "port_scan"},
		{"masscan -p1-65535 10.0.0.0/24", "port_scan"},
		{"nc -z 10.0.0.1 22", "discover_hosts"},
		{"nc -zv 10.0.0.1 1-100", "discover_hosts"},

		{"ffuf -u https://x/FUZZ -w list.txt", "web_fuzz"},
		{"feroxbuster -u https://x -w list.txt", "web_fuzz"},
		{"gobuster dir -u https://x -w list.txt", "web_fuzz"},
		{"dirb https://x list.txt", "web_fuzz"},
		{"dirbuster https://x list.txt", "web_fuzz"},
		{"wfuzz -u https://x/FUZZ -w list.txt", "web_fuzz"},

		{"snmpwalk -v2c -c public 10.0.0.1 1.3.6.1.2.1.2", "snmp_walk"},
		{"snmpbulkwalk -v2c -c public 10.0.0.1", "snmp_walk"},

		// Mode spesifik harus menang atas mode umum.
		{"dig axfr example.com @8.8.8.8", "dns_axfr"},
		{"host -l example.com 8.8.8.8", "dns_axfr"},
		{"dig example.com A", "dns_records"},
		{"dig @8.8.8.8 example.com ANY", "dns_records"},
		{"nslookup example.com", "dns_records"},
		{"host example.com", "dns_records"},
		{"dnsrecon -d example.com", "dns_enum"},
		{"dnsenum example.com", "dns_enum"},
		{"fierce --domain example.com", "dns_enum"},

		{"whois example.com", "whois_lookup"},
		{"exiftool photo.jpg", "metadata_extract"},

		{"theHarvester -d example.com -b all", "email_osint"},
		{"holehe user@example.com", "email_osint"},
		{"sherlock alice", "username_profile"},
		{"maigret alice --html", "username_profile"},
		{"socialscan alice@example.com", "username_profile"},
		{"waybackurls example.com", "wayback_urls"},
		{"gau --threads 4 example.com", "wayback_urls"},
		{"subjack -w hosts.txt -t 100", "subdomain_takeover"},
		{"phoneinfoga scan -n \"+628123456789\"", "phone_intel"},
		{"ipinfo 8.8.8.8", "ip_geo"},
		{"geoiplookup 8.8.8.8", "ip_geo"},
		{"shodan host 8.8.8.8", "shodan_internetdb"},

		{"curl -I https://x", "http_probe"},
		{"curl --head https://x", "http_probe"},
		{"httpx -u https://x", "http_probe"},
		{"whatweb https://x", "http_probe"},

		{"openssl s_client -connect x:443 -showcerts", "tls_inspect"},

		// Eksploitasi native (T1–T5).
		{"sqlmap -u 'https://x/p?id=1' --batch", "sql_inject"},
		{"ghauri -u 'https://x/p?id=1'", "sql_inject"},
		{"commix --url='https://x/run?cmd=1'", "command_inject"},
		{"lfisuite -u https://x/read?file=1", "lfi_read"},
		{"dotdotpwn -m http -h x -f /etc/passwd", "lfi_read"},
		{"tplmap -u 'https://x/render?tpl=1'", "ssti_eval"},
		{"ssrfmap -r req.txt -p url", "ssrf_fetch"},

		// Eksploitasi native lanjutan (T6–T7).
		{"msfconsole -q -x 'use exploit/multi/http/log4shell'", "cve_poc"},
		{"msf -q -r script.rc", "cve_poc"},
		{"searchsploit apache 2.4.49", "exploit_intel"},

		// Eksploitasi native lanjutan (T8–T11).
		{"xxeinjector --url=https://x/api --file=/etc/passwd", "xxe_verify"},
		{"./xxeinjector.rb --host=x", "xxe_verify"},
		{"xxer --url https://x --data x", "xxe_verify"},
		{"xxeserv -p 80", "xxe_verify"},
		{"nosqlmap -u 'https://x/login?user=1'", "nosql_inject"},
		{"jwt_tool eyJhbGciOiJIUzI1NiJ9.x.y -M at", "jwt_audit"},
		{"jwt-cracker 'eyJhbGciOiJIUzI1NiJ9.x.y'", "jwt_audit"},
		{"jwtcrack eyJhbGciOiJIUzI1NiJ9.x.y", "jwt_audit"},
	}
	for _, c := range cases {
		got, ok := Match(c.command)
		if !ok {
			t.Errorf("Match(%q) tidak cocok, ingin %s", c.command, c.tool)
			continue
		}
		if got.Tool != c.tool {
			t.Errorf("Match(%q).Tool = %q, ingin %q", c.command, got.Tool, c.tool)
		}
		if got.Why == "" || got.Binary == "" {
			t.Errorf("Match(%q) menghasilkan saran tidak lengkap: %+v", c.command, got)
		}
	}
}

// TestNoFalsePositive adalah bagian terpenting dari paket ini. Menolak
// perintah shell yang sah akan membuat pengguna mematikan gate, jadi
// setiap perintah di sini HARUS lolos ke shell_run apa adanya.
func TestNoFalsePositive(t *testing.T) {
	pass := []struct {
		why     string
		command string
	}{
		{"pipeline", "curl -I https://x | grep -i nginx"},
		{"chaining", "ffuf -u https://x/FUZZ -w l.txt && echo done"},
		{"redirect", "nmap -oN out.txt 10.0.0.1 > /dev/null"},
		{"semicolon", "dig axfr x; dig y"},
		{"substitution", "echo $(nmap --version)"},
		{"backtick", "echo `ffuf -h`"},
		{"background", "nmap 10.0.0.1 &"},
		{"newline", "ls\nnmap 10.0.0.1"},
		{"binary as argument", "echo nmap"},
		{"binary in path search", "find / -name ffuf"},
		{"binary as value", "grep -r nc /etc"},
		{"new osint binary as value", "grep -r gau /etc"},
		{"new osint binary as argument", "echo sherlock"},
		{"jwt binary as value", "grep -r jwt_tool /etc"},
		{"nosqlmap as argument", "echo nosqlmap"},
		{"xxeinjector as value", "grep -r xxeinjector /opt"},
		{"curl with POST body is not a probe", "curl -I -X POST https://x"},
		{"curl downloading to file", "curl -I https://x -o out.html"},
		{"nc without -z is a connection", "nc 10.0.0.1 9000"},
		{"shodan without subcommand", "shodan"},
		{"shodan search has no native equivalent", "shodan search apache"},
		{"shodan scan is an active scan", "shodan scan submit 10.0.0.1"},
		{"shodan as argument", "echo shodan"},
		{"openssl other subcommand", "openssl dgst -sha256 file"},
		{"openssl s_client without cert flags", "openssl s_client -connect x:443"},
		{"openssl fed by stdin redirect", "openssl s_client -connect x:443 < /dev/null"},
		{"empty", ""},
		{"only spaces", "   "},
	}
	for _, c := range pass {
		if got, ok := Match(c.command); ok {
			t.Errorf("Match(%q) salahSuggest %s (%q) — perintah %s harus lolos ke shell_run",
				c.command, got.Tool, got.Binary, c.why)
		}
	}
}

// Path absolut harus tetap dikenali lewat basename, karena cara paling umum
// memanggil tool eksternal justru lewat path.
func TestAbsolutePathMatches(t *testing.T) {
	got, ok := Match("/usr/bin/nmap -sV 10.0.0.1")
	if !ok || got.Tool != "port_scan" {
		t.Fatalf("path absolut tidak dikenali: %+v ok=%v", got, ok)
	}
	if got.Binary != "nmap" {
		t.Errorf("Binary = %q, ingin basename nmap", got.Binary)
	}
}

// Nama binary tidak boleh dicocokkan sebagai substring: "nc" muncul di
// banyak nama tool lain.
func TestNoSubstringBinaryMatch(t *testing.T) {
	for _, c := range []string{"ncscan", "my-nmap", "xffuz", "curlx"} {
		if got, ok := Match(c + " target"); ok {
			t.Errorf("Match(%q) salah cocok ke %s", c, got.Tool)
		}
	}
}

// Huruf besar tetap dikenali; nama binary di filesystem bisa huruf besar.
func TestCaseInsensitive(t *testing.T) {
	if got, ok := Match("NMAP -sV x"); !ok || got.Tool != "port_scan" {
		t.Errorf("NMAP tidak dikenali: %+v ok=%v", got, ok)
	}
}

func TestMessageNamesToolAndAudit(t *testing.T) {
	m := Message(Suggestion{Tool: "web_fuzz", Why: "path fuzzing", Binary: "ffuf"})
	for _, want := range []string{"ffuf", "web_fuzz", "Settings", "audit"} {
		if !contains(m, want) {
			t.Errorf("pesan penolakan tidak menyebut %q: %s", want, m)
		}
	}
}

func contains(hay, needle string) bool {
	return len(needle) > 0 && len(hay) >= len(needle) && (func() bool {
		for i := 0; i+len(needle) <= len(hay); i++ {
			if hay[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	})()
}

// Setiap rule harus punya tool dan alasan; rule kosong adalah typo yang
// tidak akan pernah ketahuan sampai production.
func TestEveryRuleIsWellFormed(t *testing.T) {
	for i, r := range rules {
		if r.tool == "" {
			t.Errorf("rule %d tidak punya tool", i)
		}
		if r.why == "" {
			t.Errorf("rule %d (%v) tidak punya alasan", i, r.trigger)
		}
		if len(r.trigger) == 0 {
			t.Errorf("rule %d tidak punya trigger", i)
		}
		if r.match == nil {
			t.Errorf("rule %d tidak punya match func", i)
		}
	}
	// Namanya harus benar-benar ada di registry; dijamin oleh
	// TestNativeFirstToolsExist di package registry.
}
