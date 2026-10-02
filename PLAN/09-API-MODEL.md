# 09 — Model Produksi: API Developer & Sistem Kredit

> Draft v1.0 · 2026-10-02

Rencana transisi dari model BYO-key (interim) ke **API developer dengan
sistem kredit** — sesuai keputusan S11 (PLAN/07 §4).

## 1. Gambaran arsitektur

```
Agent1337 (klien desktop)
   │  1. login/aktivasi (akun atau license key)
   │  2. terima session token (revocable)
   ▼
Gateway API Developer (OpenAI-compatible)  ──── metering kredit ────► DB billing
   │  3. proxy /v1/chat/completions
   ▼
Provider LLM (key milik developer, tidak pernah ke klien)
```

Prinsip: **kredit dihitung server-side** — klien tidak dipercaya untuk
billing. Token bocor kerugiannya terbatas (revoke dari server), tidak
seperti key LLM pribadi user.

## 2. Endpoint minimal gateway

| Endpoint | Fungsi |
|---|---|
| `POST /api/auth/login` | akun/license key → session token (+expiry) |
| `POST /api/auth/logout` | revoke token |
| `GET  /api/me` | identitas + sisa kredit |
| `POST /v1/chat/completions` | proxy OpenAI-compatible (metering di sini) |
| `GET  /v1/models` | daftar model yang disediakan |

## 3. Perubahan klien

| Bagian | Sekarang (interim) | Produksi |
|---|---|---|
| Endpoint | diisi user (Settings) | konstan, bawaan binary |
| Autentikasi | API key user | login → session token |
| Penyimpanan token | — | settings DB (atau keychain bila perlu, keputusan saat implementasi) |
| UI Provider | base URL/model/key | layar login + indikator sisa kredit |
| Model | dipilih user | dari `/v1/models` gateway |

`llm.Client` tidak berubah — gateway cukup OpenAI-compatible.

## 4. Keamanan

- **S6 tetap:** tidak ada master key di binary — garble bukan perlindungan.
- Token: expiry pendek + refresh, revoke per-user dari panel developer.
- Rate limit + kuota per user di gateway.
- HTTPS wajib; sertifikat pinning opsional pasca-MVP.

## 5. Urutan implementasi (saat backend mulai dibangun)

1. Gateway: auth + proxy + metering (server).
2. Klien: layar login/aktivasi + penyimpanan token + indikator kredit.
3. Klien: pindahkan endpoint ke konstanta; sembunyikan UI Provider BYO-key
   (tandai deprecated, hapus di versi berikutnya).
4. Error mapping: 402/429 dari gateway → pesan kredit habis/limit yang
   ramah di chat bubble.
