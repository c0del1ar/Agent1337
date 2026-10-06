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
	// Terakhir: shell_run punya Gate, jadi ia memakai jalur konfirmasi
	// di gateway. Baris ini completing 41 tool aktif (S9).
	registry.Register(ShellRun())
}
