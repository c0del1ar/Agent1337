# 03 — Tool Registry & Spesifikasi Tool

> Draft v1.0 · 2026-10-01

## 1. Filosofi

Tool adalah **satu-satunya kemampuan eksekusi** aplikasi. Daftarnya tetap
(compiled-in), didefinisikan developer, tanpa mekanisme plugin dinamis —
sesuai posisi produk closed source. Sejak PLAN/11, registry juga memuat
`shell_run` yang menjalankan perintah OS apa pun secara teraudit.

Setiap tool mengikuti pola yang sama sehingga bisa dipakai ulang di tiga
tempat tanpa duplikasi:

1. **Runtime LLM** — manifest → function-calling schema.
2. **Gateway** — JSON Schema untuk validasi argumen.
3. **UI** — render form parameter dari definisi yang sama.

```
Definisi Tool (satu sumber)
   ├── manifest LLM (name, description, params)
   ├── JSON Schema (validasi gateway)
   └── ParamForm UI (tipe field, default, batas)
```

## 2. Anatomy tool

```go
// internal/registry/manifest.go
type Tool struct {
    Name        string        // snake_case, stabil (jangan pernah rename)
    Version     string        // semver; naik saat perilaku berubah
    Category    string        // discovery | service | web | utility
    Kind        Kind          // KindScanner (async, jadi task) | KindUtility (sync)
    Description string        // 1–2 kalimat, untuk LLM
    Params      []Param       // dilihat LLM + UI + gateway
    Limits      Limits        // cap numerik hard
    Run         RunFunc
    Summarize   SummarizeFunc
}

type Param struct {
    Name        string
    Type        ParamType    // string | int | bool | enum | hostlist
    Required    bool
    Default     any
    Description string       // untuk LLM: kapan dan format apa
    Enum        []string     // untuk type enum
    Min, Max    *int64        // untuk type int
}

type RunFunc func(ctx context.Context, in Input, ev Emitter) (Output, error)
type Input struct {
    TaskID      string
    Params      map[string]any   // sudah tervalidasi schema
    Attachments []Attachment     // file target user
    Workdir     string           // folder artifact task
}
```

`Emitter` = interface ke task manager untuk progress/log/counter. Tool tidak
tahu Wails, tidak tahu LLM, tidak tahu SQLite — hanya `ctx`, input, emitter.

## 3. Kategori & daftar tool MVP

### 3.1 Scanner tools (async → task)

| # | Tool | Fungsi | Catatan |
|---|---|---|---|
| S1 | `discover_hosts` | ICMP/TCP/UDP ping sweep + ARP (satu subnet) | Fallback pure-Go bila tanpa privilege |
| S2 | `port_scan` | TCP connect scan + SYN bila privilege (opsional) | Top-ports + custom range |
| S3 | `http_probe` | HTTP(S) probe: status, title, server, tech | Deteksi framework (Laravel/WordPress) via fingerprint |
| S4 | `tls_inspect` | Sertifikat: expiry, SAN, weak cipher, protocol | Per host:port |
| S5 | `dns_enum` | Subdomain enum dari wordlist internal | Resolver konfigurabel |
| S5b | `dns_bruteforce` | Brute subdomain dari wordlist besar | Dapat digabung S5 |
| S6 | `service_banner` | Grab banner TCP (SSH, FTP, SMTP, Redis…) | Timeout ketat |

### 3.1c Purple team mapping (MITRE ATT&CK)

Setiap tool punya `MitreID`/`MitreName` — teknik yang diemulasikan. Ini
fondasi workflow purple: setiap task bisa dinilai **detected /
not_detected / unknown** + rule ID oleh blue team (PLAN/07 S12), dan
laporan percakapan menampilkan **detection coverage matrix**
(emulation vs detection) sebagai deliverable utama.

| Tool | Teknik |
|---|---|
| discover_hosts | T1018 Remote System Discovery |
| port_scan | T1046 Network Service Discovery |
| service_banner | T1592.002 Software Discovery |
| http_probe | T1595.002 Vulnerability Scanning |
| tls_inspect | T1590.004 Network Security Configuration |
| dns_enum | T1590.002 Gather Victim DNS Information |
| dns_axfr | T1590.002 (zone transfer — misconfiguration kritis) |
| web_crawl | T1595.002 Vulnerability Scanning |

### 3.1b `web_crawl` (browser render)

| # | Tool | Fungsi | Catatan |
|---|---|---|---|
| S7 | `web_crawl` | Crawl same-host dengan Chromium headless internal (go-rod): render JS, kumpulkan link/title/form, screenshot opsional | Memakai browser yang ada di sistem user (env/ PATH / cache Playwright); tidak mengunduh otomatis |

**Deviasi non-goal §00-OVERVIEW §5:** Chromium di sini bukan *wrapper tool
scanner eksternal*, melainkan **engine render internal** yang
didistribusikan/dideteksi seperti WebView sistem — di luar itu, seluruh
logika crawl (BFS, dedup, batas kedalaman/halaman, ekstraksi) adalah kode
Go milik aplikasi. Screenshot disimpan sebagai PNG di `pages/`.

Tipe param **`url`**: hanya scheme http/https + host wajib (validasi bentuk; tanpa scope — lihat PLAN/07 S9).

### 3.2 Utility tools (sync, cepat, tidak jadi task)

| # | Tool | Fungsi |
|---|---|---|
| U1 | `read_input` | Baca file target user → ID + jumlah baris + sampel 5 |
| U2 | `list_results` | Daftar artifact task sebelumnya di percakapan |
| U3 | `workspace_info` | Info workspace: path, ruang disk |

> **Catatan desain:** `TaskInterface()` **bukan tool**. Task manager otomatis
> membuat task dan card setiap scanner tool dijalankan — model tidak perlu
> "membuka antarmuka". `WriteOutput` juga bukan tool: penulisan artifact
> adalah bagian penyelesaian task. Ini sesuai klarifikasi Anda.

### 3.3 Daftar tool pasca-MVP (bukan scope MVP)

`reverse_ip` (butuh API eksternal → perlu keputusan privasi terpisah),
`ssl_scanner` detail, `web_crawl`, `screenshot`, `smb_enum`, `snmp_walk`,
`password_policy_check`, `kerberoast`-adjacent checks.

## 4. Spesifikasi detail MVP

Format tiap tool: **tujuan, param, output, artifact, summary, error umum.**

---

### S1 — `discover_hosts`

**Tujuan:** temukan host hidup dalam subnet/daftar IP.

| Param | Tipe | Wajib | Default | Batas |
|---|---|---|---|---|
| `targets` | hostlist | ya | — | ≤ 4.096 IP (setelah ekspansi CIDR) |
| `method` | enum `icmp,tcp,udp` | tidak | `icmp` | — |
| `probe_port` | int | tidak | 44345 | 1–65535 |
| `timeout_ms` | int | tidak | 1000 | 100–10.000 |
| `concurrency` | int | tidak | CPU×2 | 1–512 |

Output per host: `{ip, alive, rtt_ms, method}`.

Artifact:
- `live-hosts.txt` — satu IP per baris (kompatibel input tool lain).
- `live-hosts.jsonl` — lengkap dengan metadata.

Summary: `{"scanned": n, "live": n, "no_response": n, "errors": n}` +
sampel 20 IP live.

**Perilaku privilege:** cek capability raw socket saat startup; bila tidak
ada → method ICMP degrade ke TCP ping, log `degraded` di task log. Wizard
"Run as admin" hanya info, tidak di-silent-auto.

---

### S2 — `port_scan`

**Tujuan:** scan port TCP pada daftar host.

| Param | Tipe | Wajib | Default | Batas |
|---|---|---|---|---|
| `targets` | hostlist | ya | — | ≤ 512 host |
| `ports` | string | tidak | `top1000` | `top100`, `top1000`, `full`, `N-M`, `list` |
| `timeout_ms` | int | tidak | 1500 | 100–10.000 |
| `concurrency` | int | tidak | CPU×2 | 1–1024 |
| `mode` | enum `connect,syn` | tidak | `connect` | `syn` butuh privilege; auto-fallback |

Output per (host,port): `{ip, port, state, service, banner}`.

Artifact: `open-ports.txt` (`ip:port service`), `open-ports.jsonl`, `closed-unknown.jsonl` jika diminta via `include_closed` (default false).

Summary: `{"hosts": n, "open_ports": n, "filtered_or_closed": n, "errors": n}`.

**Rate safety:** delay bawaan 0 (LAN internal); opsi `rate_limit_pps` untuk jaringan lambat.

---

### S3 — `http_probe`

**Tujuan:** probe HTTP(S) service pada host:port; identifikasi framework.

| Param | Tipe | Wajib | Default | Batas |
|---|---|---|---|---|
| `targets` | hostlist | ya | — | ≤ 2.048 URL/host |
| `ports` | string | tidak | `80,443,8080,8443` | ≤ 16 port |
| `https_only` | bool | tidak | false | — |
| `timeout_ms` | int | tidak | 5000 | 500–30.000 |
| `follow_redirects` | int | tidak | 3 | 0–5 |
| `concurrency` | int | tidak | CPU×2 | 1–256 |
| `detect_framework` | bool | tidak | true | Laravel/WP/etc |

Output per target: `{url, status, title, server, tech[], framework, security_headers{}, tls: bool}`.

Artifact: `http-report.txt` (human), `http-report.jsonl`.

Summary: `{"targets": n, "responded": n, "frameworks": {"laravel": 3, "wordpress": 1}}` + sampel.

**Fingerprinting** (deteksi framework) berbasis tanda statis yang bisa
dikembangkan tanpa perilaku scan baru: cookie `XSRF-TOKEN` + `laravel_session`
→ Laravel; header `X-Powered-By` + path `wp-login.php` → WordPress; dsb.

---

### S4 — `tls_inspect`

| Param | Tipe | Wajib | Default | Batas |
|---|---|---|---|---|
| `targets` | hostlist | ya | — | ≤ 1.024 host |
| `ports` | string | tidak | `443` | ≤ 8 port |
| `timeout_ms` | int | tidak | 5000 | — |
| `concurrency` | int | tidak | CPU×2 | 1–256 |

Output: `{host, port, subject_cn, issuer, not_after, days_left, sans[], protocol, cipher, self_signed, expired, weak_cipher}`.

Artifact: `tls-report.txt`, `tls-report.jsonl`.

Summary: `{"checked": n, "expired": n, "expiring_30d": n, "self_signed": n, "weak": n}`.

---

### S5 — `dns_enum`

| Param | Tipe | Wajib | Default | Batas |
|---|---|---|---|---|
| `domain` | string | ya | — | domain internal |
| `wordlist` | enum `small,default,big` | tidak | `default` | embed, tidak dari disk user |
| `resolver` | string | tidak | sistem | IP:port resolver kustom |
| `concurrency` | int | tidak | 64 | 1–256 |

Output: `{subdomain, ip, cname, source: "wordlist"}`.

Artifact: `dns-subdomains.txt`, `dns-subdomains.jsonl`.

Summary: `{"found": n, "resolved": n}` + sampel 20.

**Wordlist ter-embed** (small/default/big) — bagian binary, bukan file user, agar perilaku tool konsisten lintas instalasi.

---

### S6 — `service_banner`

| Param | Tipe | Wajib | Default | Batas |
|---|---|---|---|---|
| `targets` | hostlist | ya | — | host:port |
| `timeout_ms` | int | tidak | 3000 | — |
| `concurrency` | int | tidak | CPU×2 | 1–256 |

Output: `{ip, port, banner, service_guess}`.

Artifact: `banners.txt`, `banners.jsonl`.

Summary: `{"grabbed": n, "no_banner": n}` + sampel 20.

---

### U1 — `read_input` (utility)

| Param | Tipe | Wajib |
|---|---|---|
| `attachment_id` | string | ya |

Output: `{attachment_id, filename, lines, sample: ["10.10.0.1", …(maks 5)]}`.

Tidak ada artifact. **Isi file tidak dikirim ke model** — hanya metadata +
sampel 5 baris pertama.

### U2 — `list_results` (utility)

Tanpa param (atau `task_id` opsional). Output: daftar artifact percakapan
aktif. Untuk saat user: "tunjukkan file hasil tadi".

### U3 — `workspace_info` (utility)

Output: `{workspace_path, disk_free, db_size}`.

## 5. Validasi `hostlist`

`hostlist` = tipe parameter khusus yang menerima:

1. **Attachment ID** (file berisi IP/hostname/CIDR, satu entri per baris, `#` = komentar).
2. **CIDR langsung** (`10.10.0.0/24`).
3. **IP/host tunggal.**

Ekspansi CIDR/hostlist di gateway (sebelum eksekusi) untuk validasi
bentuk dan referensi `task:<id>`. **Tanpa** pemeriksaan scope (dihapus —
PLAN/07 S9): target apa pun yang diberikan user diizinkan selama bentuknya
valid.

## 6. Kontrak output scanner tool

Semua scanner tool mengembalikan:

```go
type ScanOutput struct {
    Rows        []Row    // baris hasil (untuk store / tabel UI)
    Counters    map[string]int64
    Artifacts   []ArtifactRef
}
```

- `Rows` ditulis ke SQLite batch (lihat `06-DATA-MODEL.md`) → tabel Results
  di UI mem-query ini, bukan file teks.
- `Artifacts` direferensikan task; file fisik ditulis task manager.
- Semua tool menulis `task.log` berisi ringkasan eksekusi untuk debugging.

## 7. Menambah tool baru (proses developer)

1. Definisikan manifest (param, limit, deskripsi).
2. Implement `Run` + `Summarize` di `internal/tools/<name>.go`.
3. Daftarkan di `registry.go` (init map).
4. Tambah unit test + integrasi test server lokal.
5. Update manifest LLM otomatis — tidak ada langkah manual.

**Checklist review tool baru** (developer-only, bukan user):

- [ ] Param punya Min/Max atau enum — tidak ada `any` bebas.
- [ ] Semua output melalui `Emitter`/`Output` — tidak ada `fmt.Println`.
- [ ] Menghormati `ctx` cancellation ≤ 200 ms.
- [ ] Tidak memanggil binary eksternal (kecuali allowlist file op OS).
- [ ] Ada test dengan server dummy lokal.
- [ ] Batas default aman untuk LAN 1.000 host.
- [ ] Deskripsi LLM menjelaskan kapan tool dipakai vs tool tetangga.

## 8. Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| T1 | Satu definisi → LLM + gateway + UI | Single source of truth, tidak drift |
| T2 | `hostlist`/`url` divalidasi bentuk di gateway | Nilai bersih + chaining sebelum eksekusi |
| T3 | Wordlist embed | Perilaku konsisten; tidak tergantung disk user |
| T4 | SYN scan opt-in + fallback connect | Jalan tanpa admin, upgrade bila ada privilege |
| T5 | `TaskInterface`/`WriteOutput` bukan tool | Task manager otomatis; model tidak perlu "mengelola UI" |
| T6 | Raw output tidak masuk konteks LLM | Biaya + injection (konsisten R2) |
