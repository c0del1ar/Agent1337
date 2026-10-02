# 10 — Arah Produk: All-in-One Agentic Offensive & Security Toolkit

> Draft v1.0 · 2026-10-02 · menggantikan asumsi sempit "internal network scanner"

## 0. Ringkasan & batas cakupan (BACA DULU)

Produk berevolusi dari "scanner jaringan internal" menjadi **toolkit
keamanan serbaguna yang diorkestrasi agen**: satu aplikasi desktop dengan
kumpulan tool Go native untuk offensive security, reverse engineering,
obfuscation, dan analisis defensif — AI memilih dan merangkai tool,
bukan melakukan pekerjaannya.

**Prinsip yang TIDAK berubah** (DNA aplikasi, wajib dipertahankan):

1. **Native Go, compiled-in, tanpa plugin.** Tool adalah package Go
   deterministik; daftar tetap; tidak ada shell bebas; tidak ada tool
   eksternal yang di-wrapper. AI mengorkestrasi, kode Go memutuskan.
2. **Audit append-only** untuk setiap aksi; hanya user yang bisa mengubah
   konfigurasi keamanan (bukan model).
3. **Lokal by default.** Data dan file tidak keluar mesin kecuali ringkasan
   yang dikirim ke provider LLM.

### Batas cakupan — fungsionalitas yang TIDAK dibangun

Berikut **di luar cakupan secara permanen**, bukan "belum dikerjakan":

| Kategori | Mengapa di luar cakupan |
|---|---|
| Spamming / flooding (email, SMS, pesan massal) | Tujuannya mengganggu penerima yang tidak memberi izin |
| DoS/DDoS, resource exhaustion terhadap pihak ketiga | Merusak ketersediaan sistem orang lain |
| Credential stuffing / pengisian kredensial ke akun milik orang lain | Akses tidak sah ke akun pihak lain |
| Malware yang menyebar (worm, backdoor persistensi, ransomware) | Menyebarkan kode berbahaya secara mandiri |
| C2 / dropper yang menargetkan korban tanpa izin | Infrastruktur serangan |

Alasan: aplikasi ini boleh **ofensif**, tapi setiap tool harus punya
kegunaan yang sah (lab berizin, riset, CTF, hardening, defensif). Tool
yang *satu-satunya* fungsi adalah menyakiti pihak tanpa izin tidak
dirancang. Ini dicatat agar tidak dipertanyakan ulang tiap milestone.
Lihat juga `07-SECURITY.md` §9 (legal) dan `EULA-NOTICE.md`.

## 1. Model domain

Empat domain, satu aplikasi. Tiap domain bisa memakai tool dari domain
lain (mis. pentest memakai reversing untuk memahami target).

```
┌───────────────────────────────────────────────────────────────────┐
│                     Agent1337 (satu binary, Go)                    │
│                                                                     │
│  ┌─────────────┐  ┌──────────────┐  ┌─────────────┐  ┌──────────┐  │
│  │  PENTEST &  │  │   REVERSE    │  │ OBFUSCATION │  │  THREAT  │  │
│  │  RED TEAM   │  │  ENGINEERING │  │ & HARDENING │  │ ANALYSIS │  │
│  └──────┬──────┘  └──────┬───────┘  └──────┬──────┘  └────┬─────┘  │
│         │                │                 │              │        │
│         └────────────────┴────────┬────────┴──────────────┘        │
│                                   ▼                                 │
│                     Registry tool native (compiled-in)              │
│                                   ▼                                 │
│       Gateway (schema + audit) → Task Manager → Artifact Store       │
│                                   ▼                                 │
│                  Agent runtime (LLM memilih & merangkai tool)        │
└───────────────────────────────────────────────────────────────────┘
```

**Kunci desain lintas-domain:** bukan empat aplikasi, tapi **satu
registry** dengan kategori bertambah (`network`, `web`, `recon`, `exploit`,
`binary`, `crypto`, `obfuscation`, `hardening`, `analysis`). Yang sudah
ada (task manager, batching event, artifact, laporan, ATT&CK mapping,
detection rating) berlaku untuk semua domain tanpa perubahan.

## 2. Katalog tool per domain

> Format: nama · fungsi · mitra ATT&CK (bila relevan) · risiko.
> `[EXISTING]` = sudah ada; sisanya usulan milestone.

### 2.1 Pentest & Red Team

| Tool | Fungsi | Catatan |
|---|---|---|
| `discover_hosts` `[EXISTING]` | Host discovery | T1018 |
| `port_scan` `[EXISTING]` | TCP connect scan | T1046 |
| `service_banner` `[EXISTING]` | Banner grab + versi | T1592.002 |
| `http_probe` `[EXISTING]` | Probe HTTP + fingerprint | T1595.002 |
| `tls_inspect` `[EXISTING]` | Inspeksi sertifikat | T1590.004 |
| `dns_enum` / `dns_axfr` `[EXISTING]` | Enumerasi DNS, zone transfer | T1590.002 |
| `web_crawl` `[EXISTING]` | Crawl + screenshot | T1595.002 |
| `web_fuzz` | Fuzzing direktori/path dari wordlist embed → deteksi endpoint tersembunyi; **wajib native** agar hasil masuk laporan & matriks (Q10) | T1595.003 · wordlist: small/default/big (embed) |
| `web_vuln_probe` | Cek kerentanan web berbasis tanda statis: SQLi echo test, XSS reflection, open redirect, header injeksi, LFI path — **deteksi, bukan exploit** | T1190 · risiko sedang |
| `vuln_fingerprint` | Cocokkan banner/versi dengan basis CVE lokal (embed) → kandidat kerentanan | T1592 |
| `smb_enum` | Enumerasi share/user SMB | T1135 |
| `ldap_enum` | Enumerasi direktori LDAP (domain, user, group) | T1087 |
| `ssh_audit` | Kekuatan algoritma, versi, konfigurasi SSH | T1592 |
| `snmp_walk` | Walk MIB ringkas | T1602 |
| `smb_relay_check` | Deteksi SMB signing nonaktif (butuh relay) | risiko tinggi — deteksi saja |
| `password_audit` | Uji kekuatan kata sandi **offline** terhadap hash milik user (wordlist embed, tanpa mengirim apa pun) | T1110.002 — hanya untuk hash pengguna sendiri |
| `wordlist`–`hash` | Hash offline: identifikasi tipe, brute ringan | bagian dari password_audit |
| `payload_gen` | Bangkitkan payload uji di lab (reverse-shell generator untuk target milik sendiri) | T1059 — lab only, audited |

Catatan: `password_audit` **offline** (hash di mesin user), bukan
credential stuffing ke layanan.

### 2.2 Reverse Engineering

| Tool | Fungsi |
|---|---|
| `file_identify` | Deteksi format (magic), arsitektur, packed/unpacked, compiler hints |
| `strings_extract` | Strings + filter (regex, min length, unicode), deteksi URL/domain/IP/path |
| `entropy_scan` | Peta entropi per-section → deteksi area terenkripsi/terkompresi |
| `pe_analyze` | Header, section, import/export, TLS callback, resource, signature |
| `elf_analyze` | Header, section, dynamic symbol, GOT/PLT, RELRO/NX/PIE/canary |
| `macho_analyze` | Header, load command, entitlements, code signature |
| `dex_analyze` / `apk_extract` | Manifest, permission, class/method, native lib |
| `dotnet_analyze` | Metadata .NET, namespace/tipe/method ringkas |
| `disasm_view` | Disassembly **ringkas** per-fungsi (integrasi engine Go, mis. gabungan lib disassembler) |
| `decompile_hint` | Pemetaan pola kompilasi (mis. Go/Rust) → hint struktur |
| `crypto_identify` | Deteksi algoritma dari konstanta/table (AES S-box, RSA hint) |
| `unpack_hint` | Deteksi packer umum (UPX dsb.) + hint unpack |
| `diff_binary` | Bandingkan dua binary → perbedaan section/import/symbol |
| `sampel_meta` | Metadata aman sampel (bukan eksekusi) |

Semua tool RE **membaca saja** — tidak menjalankan sampel.

### 2.3 Obfuscation & Hardening

| Tool | Fungsi |
|---|---|
| `obfuscate_go` | Orkestrasi garble (artefak + seed + hash) |
| `obfuscate_config` | Paketkan konfigurasi terenkripsi (AES-GCM) + loader helper |
| `string_encode` | Encoder string/konstanta (XOR/base64/custom) → sumber Go siap tempel |
| `anti_debug_scaffold` | Scaffold anti-debug/anti-VM untuk binary milik sendiri (lab) |
| `pe_entropy_pack` | Packer ringan untuk binary milik sendiri |
| `binary_sign` | Tanda tangan + verifikasi (hash, manifest) |
| `hardening_linux` | Checklist CIS ringkas: permission, sysctl, service, SSH |
| `hardening_windows` | Checklist: policy, service, SMB signing, LSA, firewall profile |
| `hardening_web` | Cek header keamanan, TLS, cookie flags, CSP (defensif) |
| `config_audit` | Audit konfigurasi umum (nginx/apache/sshd) → laporan perbaikan |
| `compliance_report` | Ringkasan temuan + status mitigasi (gabung purple) |

### 2.4 Threat & Malware Analysis

| Tool | Fungsi |
|---|---|
| `ioc_extract` | Ekstrak IOC (IP/domain/URL/hash/path) dari file/log |
| `yara_lite` | Pencocokan rule berbasis tanda statis (embed, format kompatibel YARA-sederhana) |
| `log_analyze` | Analisis log (auth/web/syslog): pola mencurigakan, timeline |
| `pcap_summary` | Ringkasan pcap: host, protokol, top talker, DNS/HTTP (read-only) |
| `sigma_check` | Evaluasi event sederhana terhadap rule bergaya Sigma |
| `mitre_map` | Pemetaan temuan → teknik ATT&CK (memakai mesin rating yang sudah ada) |
| `hash_lookup` | Hitung & bandingkan hash (offline, tanpa API eksternal) |
| `decode_encoder` | Deteksi + decode encoding umum (base64/hex/rot/URL, multi-layer) |

Semua tool analisis **read-only**; tidak ada eksekusi sampel.

## 3. Kebutuhan arsitektur lintas-domain

| Aspek | Status sekarang | Yang perlu ditambah |
|---|---|---|
| Registry | satu daftar, `MitreID` | kategori diperluas; `RequiresPrivilege`, `RiskLevel` (info/low/medium/high) di manifest |
| Gateway | schema + audit | kebijakan per-risiko: tool `high` minta konfirmasi eksplisit user (bukan model) |
| Task manager | scanner async + utility sync | tool RE/analisis umumnya **utility sinkron** (file input, bukan jaringan) |
| Input file | attachment untuk target | attachment sebagai **sampel/artefak binary** (hash, metadata, sandbox read) |
| Artifact | txt/jsonl/png | tambah `binary`, `sqlite`, `report` (html sudah), `dot`/graph |
| Laporan | ATT&CK matrix | laporan per-domain + **hardening checklist** + **coverage skor** |
| Detection rating `[EXISTING]` | per task | tetap; jadi jembatan purple untuk semua domain |
| UI | chat + task | **workspace per-domain** (tab), upload sampel, viewer hex/disasm ringan |

**Keputusan terbuka (perlu diputuskan sebelum milestone besar):**

- **O-1: Eksekusi tool eksternal.** Model "native Go" membatasi tool
  menjadi apa yang kita tulis. Alternatif: model eksekusi kedua yang
  menjalankan binary allowlisted milik user (mis. `hashcat`, `radare2`,
  `john`) lewat jalur teraudit. Ini **melanggar non-goal saat ini** dan
  memperbesar permukaan penyalahgunaan — perlu keputusan eksplisit dan
  desain keamanan tersendiri (konfirmasi per-invokasi, sandbox, audit).
- **O-2: Tool high-risk** (`smb_relay_check`, `payload_gen`, `anti_debug_scaffold`)
  — pola konfirmasi user yang seragam.
- **O-3: Basis data CVE/wordlist** — ukuran embed vs unduh opsional
  (offline-first vs kesegaran data).

## 4. Roadmap milestone

### M-A (fondasi lintas-domain) — prasyarat semua domain

1. Manifest: `Category` diperluas + `RiskLevel` + `RequiresPrivilege` +
   `InputKind` (network/file/none).
2. Gateway: gerbang konfirmasi untuk `RiskLevel=high`; audit keputusan user.
3. Attachment sebagai file sampel (bukan hanya target) + tombol "Use as sample".
4. Artifact kind baru (`binary`, `report`) + viewer ringan (hex/metadata).
5. Laporan: skor coverage + section hardening.

**Demo M-A:** menjalankan `file_identify` + `strings_extract` atas file
yang di-upload, lalu meng-export laporan berisi hash + IOC + ATT&CK map.

### M-B (Reverse Engineering) — nilai tertinggi untuk "all-in-one"

`file_identify` → `strings_extract` → `entropy_scan` → `pe_analyze` /
`elf_analyze` → `crypto_identify` → `disasm_view` (ringkas) → `diff_binary`.

**Demo M-B:** analisis sampel PE/ELF end-to-end dari chat, artifact
metadata + strings + entropy map, ringkasan AI.

### M-C (Pentest & Red Team lanjutan)

`web_fuzz` → `vuln_fingerprint` → `web_vuln_probe` → `smb_enum` /
`ldap_enum` → `ssh_audit` → `password_audit` (offline).

**Demo M-C:** fuzz direktori + deteksi endpoint, fingerprint CVE kandidat,
laporan temuan dengan severity.

### M-D (Obfuscation & Hardening)

`obfuscate_go` → `string_encode` → `pe_entropy_pack` → `hardening_*` →
`config_audit` → `compliance_report`.

**Demo M-D:** obfuscate binary contoh + audit hardening satu host Linux,
laporan perbaikan.

### M-E (Threat & Malware Analysis)

`ioc_extract` → `decode_encoder` → `log_analyze` → `pcap_summary` →
`yara_lite` → `mitre_map`.

**Demo M-E:** analisis file + log, IOC terekstrak, timeline, peta ATT&CK.

### Backlog lintas-domain (pasca M-E)

Playbook per-domain (rantai tool), graph antar-temuan, workspace
kolaborasi, impor/ekspor STIX ringkas, plugin (masih ditolak).

## 5. Risiko & mitigasi

| Risiko | Dampak | Mitigasi |
|---|---|---|
| Penyalahgunaan tool ofensif | Tinggi | Audit + gerbang risiko high + dokumentasi legal (EULA) + batas cakupan §0 |
| Cakupan meledak (4 domain sekaligus) | Tinggi | Vertikal per domain (M-A dulu, lalu satu domain per milestone) |
| Kualitas tool RE rendah tanpa engine matang | Sedang | Mulai read-only + engine Go yang matang; disasm ringkas dulu |
| Basis CVE/wordlist usang | Sedang | Rilis basis data bertanggal + tampilkan versi di laporan |
| Biner besar (embed banyak data) | Rendah | Pisah data ke file rilis opsional terverifikasi hash |

## 6. Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| P1 | Arah: toolkit serbaguna 4 domain, AI mengorkestrasi | Sesuai kebutuhan produk (all-in-one agentic) |
| P2 | Tool tetap native Go, compiled-in | Konsistensi DNA; audit & determinisme |
| P3 | Batas cakupan §0 permanen (spam/DoS/stuffing/malware) | Legal & etis; dijaga di desain |
| P4 | Purple/detection-rating menjadi jembatan semua domain | Nilai unik vs scanner biasa |
| P5 | Lintas-domain dulu (M-A), lalu satu domain per milestone | Kendalikan cakupan |
| P6 | Eksekusi tool eksternal (O-1) tetap **tertutup** sampai keputusan eksplisit | Non-goal saat ini; perlu desain keamanan tersendiri |
