package tools

import "agent1337/internal/registry"

// RegisterAll memasang seluruh tool fixed ke registry — SATU sumber
// kebenaran, dipakai main.go (produksi) dan helper test. Sebelumnya
// daftar ini terduplikasi (`main.go` + `registerAllToolsOnce` di test)
// sehingga tool baru bisa luput dari test bila lupa diperbarui.
func RegisterAll() {
	registry.Register(DiscoverHosts())
	registry.Register(PortScan())
	registry.Register(HTTPProbe())
	registry.Register(TLSInspect())
	registry.Register(ServiceBanner())
	registry.Register(DNSEnum())
	registry.Register(DNSAXFR())
	// OSINT discovery (S10): WHOIS, rincian record DNS, dan CT logs —
	// read-only, semuanya memperkaya hasil discovery dengan intel publik.
	// cert_transparency adalah satu-satunya tool yang memakai layanan
	// pihak ketiga (crt.sh); keterbukaan itu disebut di manifest + notes.
	registry.Register(WhoisLookup())
	registry.Register(DNSRecords())
	registry.Register(CertTransparency())
	// OSINT profiling (S11): identitas akun/email/telepon, riwayat URL,
	// geolokasi IP, dan kandidat takeover. username_profile/email_osint/
	// github_profile/wayback_urls/ip_geo memakai layanan publik pihak ketiga
	// — nilai yang dicek terlihat oleh layanan itu (disebut di manifest +
	// notes); phone_intel 100% offline; subdomain_takeover hanya
	// mengembalikan KANDIDAT (konfirmasi manual diperlukan).
	registry.Register(UsernameProfile())
	registry.Register(EmailOSINT())
	// web_search menutup celah profiling berbasis NAMA: username_profile
	// hanya menguji keberadaan handle yang sudah diketahui, sedangkan
	// web_search mengubah nama/email/username menjadi URL hasil mesin
	// pencari (dork preset: person/linkedin/github/social/documents/paste).
	// PASIF (nol koneksi ke target) tapi query terlihat oleh provider —
	// disebut di manifest + notes. Provider dipilih lewat env, bukan
	// param, supaya API key tidak pernah masuk konteks model.
	registry.Register(WebSearch())
	registry.Register(GithubProfile())
	registry.Register(WaybackURLs())
	registry.Register(SubdomainTakeover())
	registry.Register(PhoneIntel())
	registry.Register(IPGeo())
	// OSINT social-media & platform finder (S12): ekstraksi tautan sosial
	// dari situs target, lookup akun Telegram/Bluesky, resolusi invite
	// Discord, dan profil Gravatar (email → akun platform tertaut).
	// social_links hanya menghubungi situs target itu sendiri; telegram/
	// bluesky/discord mengirim nilai yang dicek ke layanan pihak ketiga
	// (disebut di manifest + notes); gravatar_profile hanya mengirim HASH
	// MD5 — alamat email tidak pernah meninggalkan mesin.
	registry.Register(SocialLinks())
	registry.Register(TelegramLookup())
	registry.Register(BlueskyProfile())
	registry.Register(DiscordInvite())
	registry.Register(GravatarProfile())
	// OSINT intel IP & infrastruktur (S13): port/hostname/CVE pasif dari
	// Shodan InternetDB, klasifikasi scanner GreyNoise, riwayat scan publik
	// urlscan, routing RIPEstat, dan profil jaringan PeeringDB. Semuanya
	// READ-ONLY + PASIF (nol paket ke target; RiskInfo) tapi mengirim nilai
	// yang dicek ke layanan pihak ketiga — disebut di manifest + notes.
	// Alamat privat/bukan-IP diklasifikasi offline dan tidak pernah dikirim.
	registry.Register(ShodanInternetDB())
	registry.Register(GreyNoiseCommunity())
	registry.Register(UrlscanSearch())
	registry.Register(RipeStat())
	registry.Register(PeeringDBASN())
	// OSINT vuln & threat intel (S14): detail CVE + skor exploit EPSS +
	// flag CISA KEV, kerentanan paket via OSV, identifikasi hash file
	// (NSRL/lineage paket), cek blocklist publik (Tor/Spamhaus DROP/IPsum/
	// Feodo — daftar diunduh, IP target TIDAK PERNAH dikirim), dan intel
	// AS/BGP + passive-DNS Robtex. READ-ONLY + PASIF (RiskInfo) kecuali
	// blocklist_check yang bahkan tidak mengirim target ke mana pun.
	// Nilai yang di-query ke pihak ketiga disebut di manifest + notes;
	// input invalid/privat diklasifikasi offline dan tidak pernah dikirim.
	registry.Register(CVELookup())
	registry.Register(OsvQuery())
	registry.Register(HashIdentify())
	registry.Register(BlocklistCheck())
	registry.Register(RobtexIntel())
	// OSINT exploit & PoC intel (S15): ketersediaan exploit publik untuk
	// ID CVE dari poc-in-github (repo + bintang), Exploit-DB, Sploitus
	// (disaring ketat di klien), dan keberadaan template nuclei (pohon
	// GitHub — ID CVE tidak dikirim ke GitHub). READ-ONLY + PASIF
	// (RiskInfo); input non-CVE diklasifikasi offline dan tidak pernah
	// dikirim.
	registry.Register(ExploitIntel())
	// OSINT profiling & identity depth (S16): Keybase (username →
	// proof lintas platform, domain → akun pemilik), keyserver PGP
	// (email → kunci terpublikasi), dan profil API-dalam GitLab/Docker
	// Hub/dev.to/Hacker News/Mastodon (identitas + aktivitas terbaru
	// yang chainable). Semuanya READ-ONLY dan mengirim nilai yang dicek
	// ke layanan pihak ketiga (disebut di manifest + notes); input
	// invalid diklasifikasi offline dan tidak pernah dikirim.
	registry.Register(KeybaseLookup())
	registry.Register(PGPKeyserver())
	registry.Register(GitlabProfile())
	registry.Register(DockerhubProfile())
	registry.Register(DevtoProfile())
	registry.Register(HackernewsProfile())
	registry.Register(MastodonProfile())
	registry.Register(WebCrawl())
	registry.Register(WebFuzz())
	registry.Register(ReadInput())
	registry.Register(ListResults())
	registry.Register(WorkspaceInfo())
	// File harness (agentic workflow di atas file milik user): list/read
	// read-only (RiskInfo); write_file RiskHigh → selalu lewat gate.
	registry.Register(ListFiles())
	registry.Register(ReadFile())
	registry.Register(WriteFile())
	registry.Register(EditFile())
	registry.Register(GrepFiles())
	// Domain binary (M-A vertical + M-B, PLAN/10 §2.2) — read-only, sampel
	// dari attachment user (att:<id>), tidak pernah dieksekusi.
	registry.Register(FileIdentify())
	registry.Register(StringsExtract())
	registry.Register(EntropyScan())
	registry.Register(PEAnalyze())
	registry.Register(ELFAnalyze())
	registry.Register(CryptoIdentify())
	registry.Register(DisasmView())
	registry.Register(DiffBinary())
	// Sisa katalog M-B (PLAN/10 §2.2): Mach-O, metadata sampel aman,
	// deteksi packer, mapping compiler → hint dekompilasi, DEX (Android),
	// dan metadata .NET (ECMA-335, row counts).
	registry.Register(MachoAnalyze())
	registry.Register(SampleMeta())
	registry.Register(MetadataExtract())
	registry.Register(UnpackHint())
	registry.Register(DecompileHint())
	registry.Register(DexAnalyze())
	registry.Register(DotnetAnalyze())
	registry.Register(APKExtract())
	// Domain pentest & red team (M-C, PLAN/10 §2.1). Dua tool pertama
	// ber-RiskLevel HIGH (web_vuln_probe, password_audit) — keduanya
	// melewati manifest gate M-A: wajib persetujuan user sebelum jalan.
	registry.Register(VulnFingerprint())
	registry.Register(SSHAudit())
	registry.Register(SMBEnum())
	registry.Register(LdapEnum())
	registry.Register(WebVulnProbe())
	registry.Register(PasswordAudit())
	// Template scan (ticket #69): wrapper nuclei — kelas offensive +
	// ScopeOmit + temuan otomatis ber-VRT. Wave bug bounty core slice.
	registry.Register(TemplateScan())
	// Utility layer (ticket #65): payload_craft = kelas offensive
	// pertama di produksi; encode_chain = transformasi murni (benign).
	registry.Register(PayloadCraft())
	registry.Register(EncodeChain())
	// Hash cracking (ticket #68): consumer pertama pattern wrapper yang
	// dipakai produksi — engine alternatif hashcat|john, kelas offensive.
	registry.Register(HashCrack())
	// Wordlist management (ticket #66): katalog aset wordlist proyek +
	// referensi wl:<name> yang dikonsumsi web_fuzz.
	registry.Register(WordlistInfo())
	// Listener + beacon simulation (ticket #67): arena latihan C2-style —
	// kelas offensive, bind 127.0.0.1, tanpa target param di beacon.
	registry.Register(ListenerControl())
	registry.Register(BeaconSimulate())
	// Red team wave (spec #71): payload_generate — rantai delivery
	// kelas offensive, ADR 0002 (agent tidak pernah mengeksekusi).
	registry.Register(PayloadGenerate())
	// delivery_fetch (ticket #74): simulasi sisi target — T1105.
	registry.Register(DeliveryFetch())
	// Privilege escalation (spec #75): enumerasi jalur eskalasi lokal —
	// dua tingkat discovered/exploitable, ADR 0003 (proof-of-crossing).
	registry.Register(PrivescLinux())
	// privesc_windows (ticket #77): enumerasi eskalasi Windows — pola
	// parser-fixture, skip-state di non-Windows.
	registry.Register(PrivescWindows())
	// privesc_verify (ticket #78): verifikasi lintas privilege/data pada
	// target web in-scope — dua tingkat, ADR 0003.
	registry.Register(PrivescVerify())
	// Credential access (spec #80): spraying lockout-aware — kredensial
	// tidak pernah mengalir otomatis (tanpa ChainStates).
	registry.Register(PasswordSpray())
	// cred_dump_inventory (ticket #82): dump simulation — inventaris
	// generik, redaksi di konteks model, artifact di workdir.
	registry.Register(CredDumpInventory())
	// Sisa katalog M-C (PLAN/10 §2.1): walk MIB ringkas — klien SNMP v2c
	// BER ditulis tangan, tanpa dependensi eksternal.
	registry.Register(SnmpWalk())
	// Domain obfuscation & hardening (M-D, PLAN/10 §2.3). obfuscate_go dan
	// pe_entropy_pack ber-RiskLevel HIGH (gate manifest, O-2 family);
	// hardening_* read-only terhadap host lokal / target user.
	registry.Register(StringEncode())
	registry.Register(ObfuscateGo())
	registry.Register(PackPayload())
	registry.Register(HardeningLinux())
	registry.Register(HardeningWindows())
	registry.Register(HardeningWeb())
	registry.Register(EmailSecurity())
	registry.Register(ConfigAudit())
	registry.Register(ComplianceReport())
	// Sisa katalog M-D (PLAN/10 §2.3): generator scaffold anti-debug
	// (HIGH — O-2), enkripsi config milik user, manifest hash binary.
	registry.Register(AntiDebugScaffold())
	registry.Register(ObfuscateConfig())
	registry.Register(BinarySign())
	// Domain threat & malware analysis (M-E, PLAN/10 §2.4) — read-only,
	// sampel/log/capture dari attachment user, tidak ada eksekusi.
	registry.Register(IOCExtract())
	registry.Register(DecodeEncoder())
	registry.Register(LogAnalyze())
	registry.Register(PcapSummary())
	registry.Register(YaraLite())
	registry.Register(MitreMap())
	// Sisa katalog M-E (PLAN/10 §2.4): evaluasi event terhadap rule
	// Sigma-style, dan hash sampel + pembanding list offline.
	registry.Register(SigmaCheck())
	registry.Register(HashLookup())
	// Milestone lanjutan (Q1–Q5): kedalaman validasi native + defensif.
	// cookie_audit & tls_fingerprint read-only terhadap target user
	// (RiskMedium — mode Cautious ikut men-gate); detection_payloads
	// generator murni tanpa input eksternal (fixture inert).
	registry.Register(CookieAudit())
	registry.Register(TLSFingerprint())
	registry.Register(DetectionPayloads())
	// credential_exposed: deteksi kredensial terbuka di respons HTTP atau
	// file lampiran user. Deteksi saja — nilai disamarkan + fingerprint,
	// tidak pernah dipakai/diuji ke penyedia, dan tidak mendeklarasikan
	// ChainStates supaya temuan tidak dirantai ke tool yang memakainya.
	registry.Register(CredentialExposed())
	// Eksploitasi native (T1–T5, permintaan user): konfirmasi + eksploitasi
	// BOUNDED langsung ke target user — korpus payload/query/file/endpoint
	// dibangun tool, tanpa relay input arbitrer dari model, cap request
	// keras per target. Kelimanya RiskLevel HIGH → gate manifest M-A:
	// task diparkir pending_confirmation sampai user menyetujui. Target
	// bisa dari user ATAU chain dari web_vuln_probe (candidate*).
	registry.Register(SQLInject())
	registry.Register(CommandInject())
	registry.Register(LFIRead())
	registry.Register(SSTIEval())
	registry.Register(SSRFetch())
	// Eksploitasi native lanjutan (T6–T7, permintaan user): bukti
	// eksekusi + verifikasi CVE. rce_exec mengeskalasi SSTI terkonfirmasi
	// (ssti_eval engine/confirmed) ke bukti eksekusi dengan korpus gadget
	// TETAP per engine + perintah recon tetap (id/ver). cve_poc memverifikasi
	// CVE bernama via korpus PoC TETAP 11 check (10 CVE); check Log4Shell
	// memakai pendengar callback OOB TRANSIEN (oob.go) yang bind alamat user,
	// menulis nol byte, dan hidup hanya selama task — pengecualian
	// terbatas §8 (bukan C2); check PAN-OS (CVE-2024-3400) hanya
	// membuktikan langkah tulis satu file canary (bukan eksekusi cron).
	// Keduanya RiskLevel HIGH → gate M-A.
	registry.Register(RCEExec())
	registry.Register(CVEPoc())
	// Eksploitasi native lanjutan (T8–T11, permintaan user): xxe_verify
	// (XXE in-band/error/blind-OOB; OOB memakai pendengar transien yang sama
	// dengan cve_poc), nosql_inject (operator $ne/$eq + error Mongo),
	// ldap_inject (wildcard/bypass/error filter), dan jwt_audit (alg-none,
	// dictionary 30 secret lemah, kid path). Semua korpus TETAP dibangun
	// tool; jwt_audit memakai token milik user sendiri sebagai baseline dan
	// tidak pernah menulis token mentah ke temuan. Keempatnya RiskLevel
	// HIGH → gate M-A.
	registry.Register(XXEVerify())
	registry.Register(NoSQLInject())
	registry.Register(LDAPInject())
	registry.Register(JWTAudit())
	// Eksploitasi native lanjutan (T13, permintaan user): php_session_uaf
	// mereproduksi rantai php2shell (CVE-2026-109618 / CVE-2026-109619).
	// Upload multipart PHP_SESSION_UPLOAD_PROGRESS berisi payload TETAP
	// (canary + id/ver) dipadu sapuan path file sesi + nama param LFI
	// TETAP; bukti = canary + output perintah, diverifikasi canary KEDUA
	// pada SID baru. 5xx/reset selama upload bertahap hanya indikator
	// crash — tidak pernah menjadi konfirmasi. RiskLevel HIGH → gate M-A.
	registry.Register(PHPSessionUAF())
	// Eksploitasi native lanjutan (T14, permintaan user): forminator_upload
	// mereproduksi CVE-2026-15748 (Forminator <= 1.56.1, upload file
	// arbitrer tanpa autentikasi → RCE). Record select palsu ([return]=1)
	// membawa field_type=upload + additional-type=ph(p) sehingga file PHP
	// lolos blocklist MIME; path dipulihkan lewat REST media WordPress
	// (use_library + canary di nama file) tanpa menebak wp_hash. Bukti =
	// canary + output id/ver, diverifikasi canary KEDUA; file yang hanya
	// tersaji sebagai source dilaporkan write_confirmed, bukan RCE.
	// RiskLevel HIGH → gate M-A.
	registry.Register(ForminatorUpload())
	// Eksploitasi native lanjutan (T15, permintaan user): mainwp_register
	// mereproduksi bypass autentikasi MainWP Child < 6.1.2 (registrasi
	// situs tanpa password → sesi administrator tanpa autentikasi). Satu
	// POST `function=register` dengan kunci publik RSA-2048 yang dibangun
	// tool (kunci privat dibuang, field `server` tidak dikirim) membuat
	// child site menerbitkan cookie autentikasi; konfirmasi berlapis =
	// register=OK + cookie terbit + halaman admin terbuka dengan cookie +
	// halaman yang sama tertutup tanpa cookie. Nilai cookie tidak pernah
	// disimpan; tidak ada post-exploitation. RiskLevel HIGH → gate M-A.
	registry.Register(MainWPRegister())
	// Eksploitasi native lanjutan (T16, permintaan user):
	// nextjs_middleware_bypass mereproduksi CVE-2025-29927. Next.js
	// memakai header x-middleware-subrequest untuk mendeteksi subrequest
	// internal; versi rentan tidak memvalidasinya dari klien luar,
	// sehingga nilai TETAP (nama file middleware diulang 5× =
	// MAX_RECURSION_DEPTH) melewati middleware beserta pemeriksaan
	// otorisasinya. Konfirmasi diferensial 3 arah per path: baseline
	// tanpa header harus terlindungi, kontrol depth-1 harus TETAP
	// terlindungi, bypass depth-5 harus 200 berisi konten non-login dan
	// bukan soft-404; hit diulang. Kontrol yang ikut terbuka = mekanisme
	// lain, tidak diklaim. Model hanya boleh menyebut path (host dari
	// targets); tidak ada payload, kredensial, atau POST. RiskLevel HIGH
	// → gate M-A.
	registry.Register(NextJSMiddlewareBypass())
	// Eksploitasi native lanjutan (T17, permintaan user): vite_fs_bypass
	// mereproduksi CVE-2025-30208 — suffix query TETAP (?raw?? /
	// ?import&raw??) pada URL @fs melewati server.fs.deny Vite dan
	// menyajikan file di luar allow list. Korpus file TETAP (well-known
	// system files); model hanya memilih target, tidak pernah memilih
	// file. Konfirmasi diferensial: baseline @fs harus 403, bypass harus
	// 200 + signature file, verifikasi memakai suffix kedua + baseline
	// ulang. Baseline yang sudah menyajikan file = gate tidak ada
	// (ungated), bukan CVE ini. RiskLevel HIGH → gate M-A.
	registry.Register(ViteFSBypass())
	// Eksploitasi native lanjutan (T18, permintaan user): n8n_form_file_read
	// mereproduksi CVE-2026-21858 ("Ni8mare") — formWebhook memanggil
	// prepareFormReturnItem()/copyBinaryFile() pada req.body.files tanpa
	// memastikan Content-Type multipart/form-data, sehingga body JSON
	// dengan filepath yang dikendalikan klien membuat server membaca file
	// itu tanpa autentikasi. Body JSON TETAP; korpus file TETAP (well-known
	// system files), model hanya memilih endpoint. Konfirmasi diferensial:
	// kontrol negatif (filepath tidak ada) tidak boleh menghasilkan
	// signature, pembacaan file nyata harus 2xx + signature, keduanya
	// diulang. Kontrol yang sudah ber-signature = isi respons tidak
	// terpercaya, tidak diklaim. RiskLevel HIGH → gate M-A.
	registry.Register(N8NFormFileRead())
	// Eksploitasi native lanjutan (T19, permintaan user): grafana_path_traversal
	// mereproduksi CVE-2021-43798 — rute plugin statis
	// /public/plugins/<id>/ tidak menormalkan `../`, sehingga deretan
	// traversal TETAP (13 level) membaca file di luar folder plugin tanpa
	// autentikasi. Dua korpus TETAP: id plugin bawaan Grafana dan
	// well-known system files; model hanya memilih target, tidak pernah
	// memilih file. Konfirmasi diferensial: plugin.json harus 200 dengan
	// id plugin itu, kontrol path-tidak-ada harus tanpa isi file,
	// traversal harus 200 + signature, dan id plugin KEDUA harus
	// mengembalikan isi identik dengan kontrol ulang tetap tertutup.
	// Rute plugin yang tidak ada = bukan target ini, tidak diklaim.
	// RiskLevel HIGH → gate M-A.
	registry.Register(GrafanaPathTraversal())
	// graphql_probe (issue #27): korpus query TETAP untuk miskonfigurasi
	// GraphQL umum — introspection, field suggestions, content-type,
	// console path. Model memilih endpoint, bukan query.
	registry.Register(GraphQLProbe())
	// param_mine (issue #25): penemuan parameter tersembunyi — korpus
	// nama TETAP, batch→bisect→verifikasi ulang. Kandidat (bukan
	// konfirmasi); chaining ke tool eksploitasi ber-gate.
	registry.Register(ParamMine())
	// js_analyze (issue #26): ekstraksi statis endpoint/host/sourcemap/
	// secret dari JS — korpus regex tetap + korpus credential_exposed
	// dipakai ulang; JS tidak pernah dieksekusi.
	registry.Register(JSAnalyze())
	// hacktivity_search (issue #24): dedup riset laporan terdisklosure
	// Hacker One — pasif, token dari settings via Extra, tanpa trafik
	// ke target.
	registry.Register(HacktivitySearch())
	// Eksploitasi native lanjutan (T20, permintaan user):
	// node_brotli_trigger mereproduksi CVE-2026-111497 (out-of-bounds
	// write di decoder Brotli Node.js). Stream TETAP (SHA-256 pinned)
	// dikirim lewat tiga transport TETAP: framed TCP, body HTTP
	// ber-Content-Encoding br, atau origin lokal transien yang di-fetch
	// target. Konfirmasi diferensial: health baseline wajib sehat, lalu
	// empat pemeriksaan pasca-trigger harus gagal; build yang dipatch
	// menolak stream dan tetap sehat (`rejected`). Target DIBATASI
	// loopback seperti POC upstream; profil RCE-nya tidak
	// diimplementasikan. RiskLevel HIGH → gate M-A.
	registry.Register(NodeBrotliTrigger())
	// Harness interaktif: todo_read/todo_write memberi rencana kerja yang
	// persisten per percakapan (bertahan lintas giliran dan iteration cap),
	// ask_user memblokir giliran sampai user menjawab keputusan yang memang
	// hanya user yang bisa mengambilnya. Keduanya RiskInfo/utility: efek
	// sampingnya (persist, tunggu user) disuntikkan gateway lewat
	// Input.Extra, jadi tool tetap tanpa akses store/UI.
	registry.Register(TodoRead())
	registry.Register(TodoWrite())
	registry.Register(AskUserTool())
	// Temuan terstruktur (issue #22): model mengarsipkan hasil
	// TERKONFIRMASI sebagai kandidat laporan bug bounty; persistensi
	// di-inject gateway per percakapan proyek (pola todo/ask_user).
	registry.Register(FindingsCreate())
	registry.Register(FindingsUpdate())
	registry.Register(FindingsList())
	// Skill proyek (playbook): index-nya masuk system prompt, isinya
	// dibaca on demand. Root pencarian disuntikkan gateway lewat Extra —
	// tool tidak menerima path dari model.
	registry.Register(SkillLoad())
	// Terakhir: shell_run punya Gate, jadi ia memakai jalur konfirmasi
	// di gateway.
	registry.Register(ShellRun())
}
