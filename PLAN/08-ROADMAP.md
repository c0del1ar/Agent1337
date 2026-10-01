# 08 — Roadmap & Eksekusi

> Draft v1.0 · 2026-10-01

## 0. Prinsip eksekusi

- Fungsional vertikal dulu (satu tool end-to-end), baru lebar (tool lain).
- Setiap phase punya **demo yang bisa dijalankan** — bukan hanya kode yang
  compile.
- Testing menyertai tiap phase (lihat §5).

## 1. Fase

### Phase 0 — Fondasi (minggu 1–2)

**Tujuan:** skeleton aplikasi berjalan di 3 OS.

- [ ] Repo init: Wails v2 + React + TS + Vite, config CI.
- [ ] `internal/store`: SQLite + migrasi 0001_init + backup.
- [ ] Design tokens `05-UI-DESIGN.md` → `frontend/src/design/tokens.css`.
- [ ] Shell UI: sidebar + chat area + composer (dummy, tanpa LLM).
- [ ] Keychain stub + settings dasar (theme).
- [ ] Log `slog` + audit skeleton.

**Demo:** app terbuka, chat dummy, ganti theme, DB terbentuk.

### Phase 1 — Pipeline task tanpa LLM (minggu 3–5)

**Tujuan:** task manager + 1 tool (`discover_hosts`) end-to-end.

- [ ] Task manager penuh (lifecycle, worker, batching, ring buffer).
- [ ] Registry + manifest + gateway (schema + limits). *Scope check dibatalkan — PLAN/07 S9.*
- [ ] `discover_hosts` implement penuh (ICMP + fallback TCP ping).
- [ ] Task card + detail drawer (Overview/Logs dulu; Results/Files dasar).
- [ ] Event bus + typed wrapper `lib/wails.ts`.
- [ ] Cancel + crash recovery.
- [ ] **"Direct mode" dev**: tombol dev "Run discover_hosts" tanpa chat —
  memakai jalur gateway→taskmgr yang sama dengan produksi. Untuk testing;
  dihilangkan pada build rilis.

**Demo:** scan /24 di LAN lokal, live progress + log + artifact.

### Phase 2 — Agent + chat (minggu 6–8)

**Tujuan:** percakapan mengendalikan pipeline Phase 1.

- [ ] LLM client (OpenAI-compatible, streaming, retry).
- [ ] Agent loop (iteration cap, ledger injection, history budget).
- [ ] Function calling + fallback JSON; gateway wiring.
- [ ] Utility tools: `read_input`, `workspace_info`, `list_results`.
- [ ] Attachment flow (file dialog → copy workspace → chip di chat).
- [ ] Param clarification UX (form mini).
- [ ] Ringkasan pasca-task (chat bubble + tombol artifact).

**Demo:** full flow "scan hosts in this file" dari chat, persis skrip
contoh di `00-OVERVIEW.md` §3.

### Phase 3 — Scope + tool tambahan (minggu 9–11)

- [ ] Scope enforcement penuh (deny-by-default) + wizard + reject UX.
- [ ] `port_scan`, `http_probe` (+fingerprint Laravel/WP), `tls_inspect`.
- [ ] Tabel Results penuh (search/filter/sort/pagination).
- [ ] Multi-tool chaining via chat (ledger → input tool berikutnya).
- [ ] Audit log lengkap + Settings → Privacy.

**Demo:** permintaan multi-langkah ("find live hosts, then check their
HTTP") berjalan sebagai 2 task ter-chain.

### Phase 4 — Sisanya + hardening (minggu 12–14)

- [ ] `dns_enum`, `service_banner`.
- [ ] Light theme pillus + audit kontras (axe).
- [ ] Onboarding + acknowledgment legal.
- [ ] Signing/notarization ketiga OS; installer (MSI, DMG, AppImage).
- [ ] Perf pass: volume tinggi (uji 4.096 IP), memory profiling.
- [ ] Security test checklist `07-SECURITY.md` §10.
- [ ] E2E suite otomatis.

**Demo:** installer masing-masing OS, seluruh MVP checklist `00-OVERVIEW.md` §8.

### Pasca-MVP (backlog, tidak berkomitmen)

Laravel/WP deep check, `reverse_ip`, headless worker & CLI mode,
multi-workspace, command palette, updater, riwayat export laporan
(PDF/HTML), pause/resume task, IPv6 penuh.

## 2. Kriteria selesai per phase

| Phase | Definisi "done" |
|---|---|
| 0 | `wails dev` jalan di 3 OS; DB + theme bekerja |
| 1 | Task discover_hosts dari UI dev: progres live, cancel, artifact, recovery |
| 2 | Skrip contoh overview berjalan penuh via chat, tanpa sentuhan dev |
| 3 | Multi-tool + validasi bentuk teruji (scope dihapus, S9) |
| 4 | MVP checklist penuh + installer signed 3 OS |

## 3. Struktur tim (asumsi solo dev + review)

| Peran | Tanggung jawab |
|---|---|
| Dev utama | Semua implementasi |
| Reviewer eksternal (paruh waktu) | Review security (injection, validasi) & UX |

Bila tim lebih besar: pemisah frontend/backend sehat di Phase 2+.

## 4. Definisi resiko utama & mitigasi

| Risiko | Dampak | Mitigasi |
|---|---|---|
| Volume event membekukan webview | Tinggi | Batching + virtualisasi sejak Phase 1; uji 4k IP |
| Function calling tidak stabil di provider tertentu | Sedang | Fallback JSON sejak awal; test matrix provider |
| Wails v2 keterbatasan (mis. drag-drop) | Sedang | Deteksi dini Phase 0; fallback: file dialog |
| Reverse engineering toolset | Sedang | Tidak ada rahasia di binary; lihat 07 §6 |
| Scope bug → scan keluar izin | Kritis | Test suite bypass + audit + no-bypass jalur |
| LLM biaya token membengkak | Sedang | Summary-only; budget riwayat; tak ada raw log |
| SQLite di banyak filesystem user | Rendah | modernc pure-Go; WAL mode |
| Burnout scope creep (MVP → pentest platform) | Tinggi | Non-goals dipegang ketat; backlog pasca-MVP |

## 5. Strategi testing

### 5.1 Piramida

```
E2E (Wails + testcontainers server)      ← sedikit, alur kritis
  ▲
Integrasi (gateway+taskmgr+tool, SQLite in-mem)
  ▲
Unit (schema, hostlist/url parse, summarizer, event batch)
```

### 5.2 Target cakupan (unit+integrasi)

| Modul | Target |
|---|---|
| `gateway` (schema/bentuk target) | ≥ 90% — keamanan |
| `tools/*` | ≥ 80% |
| `agent` (loop, budget) | ≥ 80% |
| `taskmgr` | ≥ 75% (race test `-race`) |
| `store` | migrasi round-trip 100% |

### 5.3 Test server lokal (untuk E2E)

Repo test berisi compose: nginx + SSH container + host dummy di
`127.0.0.0/8`-style local alias — E2E menjalankan tool nyata terhadap
server ini (target loopback); scope dihapus — PLAN/07 S9.

### 5.4 CI (GitHub Actions, matriks 3 OS)

- `go vet`, `staticcheck`, `gofmt` check.
- `go test -race ./...`.
- `npm run build` + `tsc --noEmit`.
- `govulncheck` + `npm audit` (non-fatal dulu, jadi fatal setelah rilis beta).
- Build artifact per OS pada tag.

## 6. Definition of Done (per PR)

- [ ] Unit/integration test sesuai target modul.
- [ ] Tanpa `-race` violation.
- [ ] `gofmt`/`staticcheck`/`tsc` bersih.
- [ ] Dokumen PLAN terkait di-update bila perilaku berubah.
- [ ] Untuk perubahan tool: manifest + test + checklist `03-TOOLS.md` §7.

## 7. Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| E1 | Vertical slice dulu (`discover_hosts`) | Risiko teknis terbesar (event volume) diuji awal |
| E2 | Dev "direct mode" memakai jalur produksi | Tidak ada jalur eksekusi kedua yang bisa drift |
| E3 | Fallback JSON function calling sejak Phase 2 | Provider matrix luas |
| E4 | Scope enforcement Phase 3 (setelah pipeline stabil) | Dikerjakan bersama test bypass menyeluruh |
| E5 | Signing/notarization Phase 4 | Menghindari pemborosan cert saat iterasi cepat |
