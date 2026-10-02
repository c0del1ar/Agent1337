# 00 — Overview Produk

> Draft v1.0 · 2026-10-01

## 1. Ringkasan produk

Agent1337 adalah aplikasi desktop lintas platform (Windows/macOS/Linux) untuk
**red teaming jaringan internal**. Ia menggantikan pola interaksi scanner CLI
berbasis menu dengan **antarmuka chat**: user menyampaikan kebutuhan dalam
bahasa natural, AI memilih tool yang tepat, mengumpulkan parameter yang
kurang, menjalankannya, lalu meringkas hasilnya.

Yang **tidak** berubah adalah pekerjaan intinya: seluruh kemampuan scanning
diimplementasikan sebagai **package Go internal yang deterministik** dan
ter-bundled di dalam aplikasi. AI hanya mengorkestrasi pemanggilan, bukan
menggantikan logika scan.

```
Scanner CLI biasa:      pilih menu → isi parameter → scan → baca output file

Agent1337:              ceritakan kebutuhan → AI klarifikasi →
                        tool berjalan + log live di UI → ringkasan + artifact
```

## 2. Masalah yang diselesaikan

| Friksi pada scanner CLI menu | Solusi Agent1337 |
|---|---|
| User harus hafal menu dan urutan tool | User cukup menyatakan tujuan |
| Parameter salah format (file/threads/timeout) sering membalikkan proses | AI memvalidasi via schema dan bertanya jika kurang |
| Output hanya file teks, progres hanya di terminal | Task card + tabel hasil + log live terstruktur di UI |
| Merangkai beberapa scan = copy-paste output manual | Agent memakai hasil task sebelumnya sebagai input task berikutnya |
| Hasil tercecer di banyak file tanpa metadata | Setiap task menyimpan parameter, progres, hasil, dan artifact |
| Tool eksternal versi acak di mesin user | Tool internal ter-bundled, versi terkendali |

## 3. Contoh interaksi target (spesifikasi perilaku)

```
User:      i want to scan hosts in this subnet, then check open ports
AI:        (jika file target belum ada) which file / subnet do you mean?
User:      [melampirkan targets.txt] 10.10.0.0/24
AI:        [panggil read_input → discover_hosts]
           → UI menampilkan task card "Host Discovery" dengan progres live
AI:        38 live hosts ditemukan. Sekarang saya periksa port-nya.
           [panggil port_scan dengan targets dari hasil discover_hosts]
           → task card kedua "Port Scan"
AI:        Selesai. 87 port terbuka pada 38 host. Hasil:
           Results/2026-10-01/<task_id>/open-ports.txt
```

Perilaku yang harus dipenuhi:

1. AI **tidak mengarang hasil** — semua angka berasal dari summary task.
2. Progres dan log **tidak menunggu LLM** — event langsung dari task manager
   ke UI.
3. File hasil ditulis oleh task manager meskipun percakapan/API LLM putus.
4. Target yang gagal diperiksa dilaporkan terpisah dari "tidak ada temuan".

## 4. Pilar produk

1. **Chat sebagai kontrol, bukan hiasan.** Seluruh kemampuan diakses lewat
   percakapan; tidak ada form scanner paralel yang menjadi "jalan kedua".
2. **Fixed native toolset + shell.** Daftar tool native ditetapkan
   developer dan dibundel (tanpa plugin dinamis); di atasnya agent boleh
   menjalankan shell perintah apa pun — teraudit dan tergerbang risiko.
   Closed source.
3. **Deterministik di eksekusi.** LLM mengusulkan, kode Go yang memutuskan:
   validasi schema, batas numerik, audit (tanpa scope — PLAN/07 S9).
4. **Transparansi task.** Setiap eksekusi terlihat: parameter, progres, log,
   hasil per-target, dan artifact yang dihasilkan.
5. **Lokal by default.** Tool dan hasil berjalan/disimpan di perangkat user.
   Hanya percakapan dan ringkasan terstruktur yang dikirim ke provider LLM.
6. **Target ditentukan user (tanpa allowlist).** Aplikasi dapat memindai
   target apa pun — internal maupun eksternal — yang diberikan user lewat
   chat/attachment (IP/CIDR/domain/URL). Batas penggunaan = kebijakan dan
   tanggung jawab pengguna; lihat PLAN/07 §2 (keputusan S9).

## 4b. Arah produk diperluas (revisi 2026-10-02)

Produk berevolusi menjadi **toolkit serbaguna 4 domain** (pentest & red
team, reverse engineering, obfuscation & hardening, threat analysis) —
lihat `10-ALLINONE-TOOLKIT.md`. Prinsip tetap: tool Go native
compiled-in untuk tool native, **plus shell execution teraudit** untuk
tugas bebas, AI mengorkestrasi, audit lengkap. Diferensiasi produk ada di
**purple layer** (ATT&CK mapping, detection rating, laporan) di atas agent
generik.

## 5. Non-goals (eksplisit)

- ❌ Spamming/flooding, DoS/DDoS, credential stuffing, malware menyebar —
  **permanen** (lihat `10-ALLINONE-TOOLKIT.md` §0).
- ⚠️ Agent pentest otonom dengan analisis lanjutan / exploit chaining —
  direvisi: explo**deteksi** & emulasi teknik (server-side) diizinkan di
  dalam batas §0, eksekusi exploit penuh atas pihak tanpa izin tidak.
- ❌ Marketplace plugin, custom skill, atau user-defined tool.
- ❌ Wrapper tool eksternal (nmap, sqlmap, nuclei, masscan, dsb).
- ❌ Eksekusi di cloud / remote worker (MVP; headless worker mungkin pasca-MVP).
- ❌ Aplikasi mobile / sinkronisasi lintas perangkat.
- ⚠️ ~~Shell bebas untuk agent~~ → **direvisi** (PLAN/11 Q1/Q2): shell
  perintah apa pun **diperbolehkan**, dengan audit lengkap + klasifikasi
  risiko + gerbang konfirmasi user untuk perintah berbahaya. Non-goal ini
  dibatalkan atas keputusan produk; konsekuensinya didokumentasikan di
  `11-SHELL-AND-MULTIAGENT.md` (tanpa klaim sandbox).

## 6. Ringkasan stack

| Lapisan | Pilihan | Alasan |
|---|---|---|
| Shell desktop | **Wails v2** | UI berbasis web + backend Go satu proses, ringan, 3 OS |
| Frontend | **React + TypeScript + Vite** | Ekosistem komponen kuat, tipe ketat untuk event payload |
| Backend tool | **Go 1.22+** | Concurrency matang, static binary, sesuai keinginan produk |
| Database lokal | **SQLite** via `modernc.org/sqlite` (pure Go) | Build lintas platform tanpa kerumitan CGO ekstra |
| LLM | **API OpenAI-compatible** (base URL + key + model dikonfigurasi) | Provider-agnostic; developer menentukan endpoint |
| Logging backend | **`log/slog`** (stdlib) | Tanpa dependensi ekstra |
| Secret | ~~OS keychain~~ → settings lokal + env (S11); produksi: API developer + kredit | Keychain dihapus — friksi > manfaat; token revocable server-side nanti |

> Catatan Wails: v2 adalah versi stabil. Wails v3 masih alpha — dievaluasi
> ulang saat Phase 0, tapi rencana ini ditulis untuk v2.

## 7. Prinsip rekayasa

1. **"LLM proposes, Go disposes."** Setiap tool call divalidasi ulang di kode:
   schema, batas numerik, bentuk target. Prompt bukan lapisan keamanan.
2. **UI tidak pernah menunggu LLM untuk progres.** Event task mengalir
   langsung dari worker ke frontend.
3. **Log besar tidak lewat LLM.** Model hanya menerima ringkasan terstruktur
   (counter + sampel temuan + referensi artifact).
4. **Semua tool punya schema input/output eksplisit** — sumber tunggal untuk
   validasi runtime, render form UI, dan manifest LLM.
5. **Aksi berisiko tinggi selalu punya jejak audit.** Setiap invokasi tool
   dicatat ke audit log append-only.
6. **Kegagalan LLM tidak membatalkan pekerjaan.** Task yang sudah berjalan
   tetap selesai dan tersimpan meskipun percakapan gagal.

## 8. Definisi MVP

MVP dianggap selesai bila seluruh ini terpenuhi:

- [ ] Installer berjalan di Windows, macOS, Linux.
- [ ] Chat: kirim permintaan → klarifikasi parameter → streaming jawaban.
- [ ] 6 tool MVP berfungsi penuh (lihat `03-TOOLS.md`).
- [ ] Task card + detail (Overview/Results/Logs/Files) dengan live update.
- [ ] Merangkai ≥2 tool dari satu permintaan user.
- [ ] Attachment file target: pilih file → dipakai sebagai input tool.
- [x] Target ditentukan user (tanpa allowlist) — scope dihapus, PLAN/07 S9.
- [ ] API key tersimpan di OS keychain.
- [ ] Audit log semua invokasi tool.
- [ ] Cancel task berfungsi (status `canceling` → `canceled`).
- [ ] Pemulihan crash: task yang terputus ditandai `failed (interrupted)`
      tanpa kehilangan artifact.
- [ ] E2E otomatis terhadap test server lokal.

## 9. Glosarium

| Istilah | Arti |
|---|---|
| **Tool** | Satu unit kemampuan (mis. `port_scan`) dengan schema tetap |
| **Utility tool** | Tool cepat/sinkron (baca file, daftar file) |
| **Scanner tool** | Tool lama/async yang dieksekusi sebagai task |
| **Task** | Satu eksekusi tool dengan lifecycle, progres, log, dan hasil sendiri |
| **Artifact** | File output task (`open-ports.txt`, `open-ports.jsonl`, `task.log`) |
| **Attachment** | File yang dilampirkan user ke percakapan (mis. daftar target) |
| **Target** | IP/CIDR/domain/URL yang diberikan user; tanpa allowlist (PLAN/07 S9) |
| **Gateway** | Komponen validasi tool call: schema, bentuk target, batas numerik, audit |
| **Provider** | Endpoint LLM OpenAI-compatible yang dikonfigurasi developer |
| **Task ledger** | Ringkasan seluruh task dalam satu percakapan, disuntik ke konteks LLM |
