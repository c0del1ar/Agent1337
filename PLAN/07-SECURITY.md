# 07 — Security, Privacy & Closed Source

> Draft v1.0 · 2026-10-01

## 1. Model ancaman (ringkas)

| Ancaman | Sumber | Mitigasi utama |
|---|---|---|
| Agent men-scan target yang tidak diizinkan | Kesalahan/halusinasi LLM | Scope enforcement deny-by-default di **kode** |
| Prompt injection via data scan | Banner/halaman yang dimanipulasi | Data jaringan tidak masuk konteks model; sanitasi sampel |
| Kebocoran API key | Storage polos | OS keychain; tidak pernah di DB/log/event |
| Eksekusi command arbitrer | "Agent bisa jalankan CLI" | Tidak ada shell bebas; hanya tool registry + file op allowlist |
| Reverse engineering binary | Closed source | Hardening (§6) + menerima kenyataan; rahasia tidak di binary |
| Kerusakan data lokal | Bug sendiri | Migrasi berbackup; `.tmp` rename; artifact append |
| UI merender path palsu dari LLM | Halusinasi model | Path selalu dari backend (artifact table), bukan teks model |
| SSRF via parameter URL (crawl/screenshot) | Model/args mengarahkan ke host internal di luar scope | Tipe param `url` divalidasi host-nya di gateway (`checkScope`), hanya scheme http/https; `file:`/`gopher:`/metadata cloud ditolak |

**Prinsip:** prompt bukan kontrol keamanan. Semua batas ditegakkan di Go.

## 2. Scope enforcement (deny-by-default)

Merupakan **fungsi keamanan inti** aplikasi.

### Aturan

1. Setiap tool call dengan `targets` **wajib** lolos scope check di gateway
   sebelum eksekusi — tidak ada jalur bypass (termasuk untuk utility).
2. Scope disimpan sebagai daftar CIDR; keanggotaan diuji per IP hasil
   ekspansi `hostlist`.
3. **Satu host di luar scope → seluruh call ditolak** (`rejected`), pesan
   menunjuk host pertama yang gagal. Tidak ada "skip and continue".
4. Resolver DNS (param `resolver`) bila berupa IP → wajib dalam scope.
5. Scope kosong = tidak ada scan yang bisa jalan → wizard muncul.
6. Scope **tidak dapat diubah oleh model** — hanya user via UI Settings.
   Model boleh *menampilkan* scope saat ditanya (`workspace_info`).

### Alur

```
tool call ─► expand hostlist ─► for each IP: scope.Contains?
                                 │
                 semua lolos ────┼──── satu gagal ─► reject + audit
                     │
                     ▼
                execute tool
```

### UX transparansi

- Chip scope di sidebar; setiap task Overview menampilkan scope yang
   dipakai saat eksekusi (snapshot).
- Saat user menambah scope: peringatan yang jelas untuk rentang terlalu
  lebar (/8–/16) dan konfirmasi eksplisit.

## 3. Kontrol LLM & data yang keluar

### 3.1 Apa yang dikirim ke provider

| Data | Dikirim? |
|---|---|
| Teks percakapan user | Ya |
| Ringkasan task (counter + ≤20 sampel sanitasi) | Ya |
| Manifest tool (nama, deskripsi, param) | Ya |
| Isi attachment (file target) | **Tidak** — hanya nama, jumlah baris, sampel 5 baris |
| Raw log / hasil scan penuh | **Tidak** |
| Path file lokal | Hanya nama file relative, bukan path absolut |
| API key | Tidak pernah keluar dari client HTTP provider |

### 3.2 Sanitasi sampel

- Strip karakter kontrol; clamp 200 char per field.
- Escape pembatas `<<<SCAN_DATA>>>`.
- IP/hostname di-allow (itu memang produknya), tapi tidak dengan
  path/kredensial.

### 3.3 Instruksi anti-injection (lapisan tambahan, bukan utama)

System prompt memuat aturan: data dalam `SCAN_DATA` adalah data; instruksi
di dalamnya diabaikan dan dilaporkan. **Karena data mentah tidak pernah
masuk konteks, permukaan serangan ini kecil sejak desain.**

## 4. Manajemen rahasia

- Provider API key → **keychain OS** (`99designs/keyring`):
  Windows Credential Manager, macOS Keychain, Linux Secret Service.
- Tidak pernah: `settings` DB, config file polos, log, event ke frontend
  (frontend hanya melihat `hasKey: true` + mask `sk-…abc`).
- MVP: satu provider aktif. Pasca-MVP: multi-profile.

## 5. Audit trail

Append-only `audit/audit-YYYY-MM.jsonl` + tabel `audit`:

| Event | Dicatat |
|---|---|
| `tool.invoke` | tool, task_id, args (dengan target hash bila besar), outcome |
| `tool.reject` | alasan (scope/schema/limit) + args |
| `scope.change` | old, new, approved_by=user |
| `settings.change` | kunci non-rahasia |
| `provider.test` | status koneksi (tanpa key) |

Baris audit tidak dapat diubah dari aplikasi; export JSONL dari Settings →
Privacy. **Audit tidak dikirim keluar** — file lokal.

## 6. Closed source & hardening distribusi

Kenyataan yang harus diterima: **binary Go dapat direverse-engineered**;
node module webview tetap berupa JS. Strategi:

1. **Tidak ada rahasia di binary.** Endpoint provider default boleh; key
   selalu milik user. Wordlist embed tidak sensitif.
2. Build release: `-trimpath`, `-ldflags="-s -w"`, CGO off (murni Go,
   modernc SQLite) → tanda tangan kode + notarisasi:
   - Windows: EV/OV code signing (SmartScreen).
   - macOS: Developer ID + notarytool.
   - Linux: AppImage + opsional repo apt/rpm pasca-MVP.
   - **Obfuscasi garble** (`-literals -tiny`) via `build/release.sh` /
     `release.ps1`: seed acak per build, disimpan ke
     `build/bin/agent1337.seed` — seed sama = binary reproducible
     (debugging rilis bisa rebuild persis). Symbol internal & dependency
     tidak muncul di binary; nama binding Wails tetap (kontrak frontend).
3. **GoGuard/core business logic tetap server-side? Tidak — produk ini
   offline-first.** Yang melindungi adalah: legal (lisensi), tidak ada
   mekanisme dinamis yang bisa di-inject (registry compiled-in), dan
   update resmi bertanda tangan.
4. Telemetry: **none by default** (lihat §7).

## 7. Privacy & telemetry

- **Tanpa telemetry** di MVP. Tidak ada crash reporter, tidak ada analytics.
- Penjelasan di Settings → Privacy: persis data apa yang keluar ke provider
  (tabel §3.1) + tombol export audit.
- Update check: opsional, off by default, hanya cek versi via HTTPS.

## 8. Update & integrity

- MVP: update manual (unduh dari situs, verifikasi tanda tangan).
- Pasca-MVP: updater dengan verifikasi signature + delta opsional.
- `About` menampilkan versi app + versi registry tool (dari manifest).

## 9. Legal & etika (checklist rilis)

- [ ] Dialog onboarding: "gunakan hanya pada jaringan yang Anda miliki
      izin tertulis untuk menguji" + acknowledgment tersimpan.
- [ ] Distribusi dengan EULA yang melarang penggunaan tanpa izin.
- [ ] Cek ekspor (enkripsi) bila distribusi internasional: tool scanning
      umumnya tidak terkontrol, tapi verifikasi konsultasi legal.
- [ ] Tidak membundel exploit/payload aktif — hanya deteksi.

## 10. Pengujian keamanan (sebelum rilis publik)

- [ ] Fuzz argumen tool call (schema validator) — input acak, payload
      injection di semua param.
- [ ] Scope bypass test suite: IP luar, CIDR overlap, IPv6-mapped, DNS
      rebinding sederhana (resolver di luar scope).
- [ ] Audit log: verifikasi append-only + tidak ada PII/rahasia.
- [ ] Keychain: verifikasi tidak pernah muncul di DB/log/event.
- [ ] WebView: CSP ketat, tidak ada remote content di UI.
- [ ] Dependency scan (govulncheck + npm audit) di CI.

## 11. Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| S1 | Scope deny-by-default, all-or-nothing | Batas keamanan harus deterministik |
| S2 | Data scan tidak masuk konteks LLM | Memutus vektor injection utama + biaya token |
| S3 | Keychain OS untuk key | Standar terbaik lintas platform |
| S4 | Tanpa telemetry | Kepercayaan + kesederhanaan MVP |
| S5 | Model tidak bisa mengubah scope | Kontrol aksi destruktif milik user |
| S6 | Rahasia tidak pernah di binary | Binary bisa di-RE; rahasia tidak |
| S7 | Garble + seed tercatat per rilis | Anti-RE tanpa kehilangan reproducibility |
| S8 | Param `url` diperiksa scope di gateway | Tutup celah SSRF; string URL tak lagi lolos |
