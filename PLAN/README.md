# Agent1337 — Rencana Produk & Teknis

> Status: **Draft v1.0** · Dibuat: 2026-10-01 · Nama kerja sementara: **Agent1337**

Rencana lengkap untuk aplikasi desktop red teaming berbasis chat dengan tool
internal deterministik, **ditambah shell execution teraudit dan runtime
multi-agent** — intinya: **agent generik + purple-team tooling** sebagai
pembeda. Lihat `11-SHELL-AND-MULTIAGENT.md` dan `10-ALLINONE-TOOLKIT.md`.

## Cara membaca dokumen ini

| Urut | Dokumen | Isi |
|---|---|---|
| 1 | `00-OVERVIEW.md` | Visi produk, masalah yang diselesaikan, pilar, non-goals, definisi MVP |
| 2 | `01-ARCHITECTURE.md` | Arsitektur sistem, model proses, layanan inti, event bus, struktur repo |
| 3 | `02-AGENT-RUNTIME.md` | Loop agen, kontrak tool call, konteks LLM, guardrail, penanganan error |
| 4 | `03-TOOLS.md` | Registry tool, format manifest, spesifikasi detail seluruh tool MVP |
| 5 | `04-TASK-MANAGER.md` | Lifecycle task, worker, progres, pipeline log, pembatalan, pemulihan crash |
| 6 | `05-UI-DESIGN.md` | Design system, layout, komponen, state, interaksi, aksesibilitas |
| 7 | `06-DATA-MODEL.md` | Skema SQLite, layout filesystem, format artifact, siklus attachment |
| 8 | `07-SECURITY.md` | Scope enforcement, prompt injection, keychain, audit, closed source, legal |
| 9 | `08-ROADMAP.md` | Fase eksekusi, kriteria selesai, strategi testing, CI, risiko |

## Ringkasan satu halaman

**Produk:** aplikasi desktop (Windows/macOS/Linux) — **toolkit keamanan
serbaguna yang diorkestrasi agen**. Antarmuka utama adalah chat. AI (LLM)
memilih tool dan mengumpulkan parameter; pekerjaan sebenarnya dijalankan
**tool Go native yang ter-bundling** (untuk tugas yang memang kita
implementasikan sendiri) **maupun shell perintah apa pun** yang dijalankan
teraudit oleh agent. Model: agent generik sebagai fondasi, purple-team
tooling sebagai diferensiasi. Arah lengkap: `10-ALLINONE-TOOLKIT.md` (pentest/red team,
reverse engineering, obfuscation & hardening, threat analysis), dengan
batas cakupan eksplisit (tanpa spam/DoS/stuffing/malware).

**Alur inti:**

```
User input → agent berpikir → panggil tool → tampilkan progres live →
simpan hasil → agent meringkas
```

**Batasan produk yang disepakati:**

- Tidak ada plugin/skill tambahan dari user (closed source) — tetapi agent
  **boleh menjalankan shell perintah apa pun** (teraudit + gerbang risiko).
  ~~Tidak ada shell bebas~~ dibatalkan, lihat `11-SHELL-AND-MULTIAGENT.md` Q1/Q2.
- Batas tetap: tanpa spam/flooding/DoS/credential stuffing/penyebaran
  malware (`10-ALLINONE-TOOLKIT.md` §0, `11` §0).
- Semua eksekusi tool, network, dan penyimpanan hasil berjalan lokal.
- Agent boleh merangkai beberapa tool untuk satu tujuan user.
- Agent tidak melakukan analisis pentest otonom lanjutan — cukup eksekusi,
  ringkasan hasil, dan klarifikasi parameter.

**Stack inti:** Wails v2 (Go + WebView) · React + TypeScript · SQLite
(pure Go) · LLM via API OpenAI-compatible yang dapat dikonfigurasi.

## Konvensi perubahan

- Semua keputusan besar dicatat di dokumen terkait pada bagian "Keputusan".
- Perubahan arsitektur besar → update dokumen + catat tanggal revisi di sini.
- Identifier kode, nama event, dan nama tool selalu dalam **Inggris**;
  narasi dokumen dalam Bahasa Indonesia.
