# 05 — UI & Design System

> Draft v1.0 · 2026-10-01 · Arah visual: **Charcoal + Muted Teal, dark-first**

## 1. Prinsip desain

Karakter produk: **quiet security workspace** — tenang, presisi, modern.
Bukan terminal hacker, bukan dashboard SOC yang penuh grafik.

1. **Chat adalah kontrol utama**, task card adalah objek visual utama.
2. **Warna sebagai fungsi, bukan dekorasi.** Satu aksen teal; warna status
   hanya untuk status.
3. **Densitas informasi terkontrol** — elegan datang dari hierarki dan
   spacing konsisten, bukan ornamen.
4. **Hormati data:** angka, path, IP selalu monospace dan tidak di-wrap
   secara agresif.
5. **Aksesibilitas sejak awal**, bukan tempelan.

## 2. Design tokens

> Nilai awal — akan dikalibrasi dengan kontrast checker sebelum final.

### 2.1 Warna — Dark theme (default)

```css
:root[data-theme="dark"] {
  /* surfaces */
  --bg-app:        #111315;   /* latar aplikasi            */
  --bg-sidebar:    #0D0F10;   /* sidebar sedikit lebih gelap */
  --bg-surface:    #191D21;   /* card / panel              */
  --bg-raised:     #22282E;   /* hover, input, table header */
  --bg-inset:      #0F1113;   /* kode, log shell           */

  /* lines */
  --border-subtle: #262C31;
  --border-strong: #303840;

  /* text */
  --text-primary:  #EDF1F5;
  --text-secondary:#A7B2BE;
  --text-muted:    #6B7684;

  /* accent — muted teal */
  --accent:        #54B8AD;
  --accent-hover:  #6BC9BF;
  --accent-fg:     #0B1512;   /* teks di atas accent        */

  /* status */
  --ok:            #5DBB7B;
  --warn:          #D9A441;
  --error:         #D96A5F;
  --info:          #5FA8D3;

  /* status bg (10% tint untuk pill) */
  --ok-bg:     rgba(93,187,123,.12);
  --warn-bg:   rgba(217,164,65,.12);
  --error-bg:  rgba(217,106,95,.12);
}
```

### 2.2 Warna — Light theme

```css
:root[data-theme="light"] {
  --bg-app:        #F7F8F9;
  --bg-sidebar:    #EEF0F2;
  --bg-surface:    #FFFFFF;
  --bg-raised:     #F1F3F5;
  --bg-inset:      #F4F5F6;

  --border-subtle: #E3E7EA;
  --border-strong: #C9D1D7;

  --text-primary:  #1A2430;
  --text-secondary:#52616F;
  --text-muted:    #8A97A4;

  --accent:        #1F8A7D;
  --accent-hover:  #17756A;
  --accent-fg:     #FFFFFF;

  --ok:    #2E9E5B;
  --warn:  #B07C1F;
  --error: #C24A3F;
  --info:  #2D7CA8;
}
```

### 2.3 Tipografi

| Peran | Font | Ukuran |
|---|---|---|
| UI umum | System sans (`Inter` jika dibundel) | 14–15 px |
| Monospace (IP, port, path, log) | `JetBrains Mono` / fallback mono | 12.5–13.5 px |
| Heading section | Sans, weight 600 | 12 px uppercase + tracking |
| Task title | Sans 600 | 15 px |

Skala: `12 / 13 / 14 / 15 / 17 / 20 / 24` — tanpa ukuran aneh di antaranya.

### 2.4 Spacing, radius, elevation

- Spacing basis 4 px: `4 8 12 16 20 24 32 40 48`.
- Radius: `6` (input, pill) · `10` (card) · `14` (panel besar).
- Shadow hanya untuk layer mengambang (dropdown, modal, drawer):
  `0 8px 24px rgba(0,0,0,.35)` — panel statis memakai border, bukan shadow.
- Border 1 px `--border-subtle` adalah pemisah default.

### 2.5 Motion

- Durasi: 120 ms (hover/press) · 200 ms (panel/tab) · 300 ms (drawer).
- Easing: `cubic-bezier(0.2, 0, 0, 1)`.
- `prefers-reduced-motion: reduce` → semua transisi ke 0 kecuali opacity.
- **Tidak ada** typing effect pada log, particles, atau glow beranimasi.

## 3. Layout shell

```text
┌─────────────────────────────────────────────────────────────────────────┐
│ ⬢ Agent1337                                    workspace ▾    ⚙  ◫ theme │
├──────────────┬──────────────────────────────────────────────────────────┤
│              │  Chat header: judul percakapan + status provider         │
│  SIDEBAR     ├──────────────────────────────────────────────────────────┤
│  (dapat      │                                                          │
│  dilipat)    │   AREA PERCAKAPAN (scroll)                              │
│              │                                                          │
│  + New chat  │   [user bubble blok]                                    │
│  ──────────  │   [assistant blok + task card]                          │
│  Recent      │                                                          │
│  Tasks ▾     │                                                          │
│  Results ▾   │                                                          │
│  ──────────  ├──────────────────────────────────────────────────────────┤
│  Scope:      │  Composer: [📎] [input autosize]            [Send ⏎]     │
│  10.10.0.0/24│                                                          │
└──────────────┴──────────────────────────────────────────────────────────┘
```

- Sidebar 260 px, bisa dilipat ke rail ikon 56 px.
- **Task detail bukan kolom ketiga tetap** — drawer kanan (480–560 px)
  atau full-page saat "View details"; < 900 px lebar → drawer jadi sheet
  full-width.
- Pengguna bisa mengecilkan/minimize task card di chat tanpa menghentikan
  task (collapse, bukan cancel — ikon & label dibedakan jelas).

## 4. Komponen inti

### 4.1 Task Card (komponen terpenting)

```text
┌─────────────────────────────────────────────────────────────┐
│ ⛭ Port Scan                                    ● Running    │
│ 38 hosts · top1000 · conc 64                                 │
│                                                              │
│ ▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓░░░░░░░░░░░░░░░░░  152 / 512                 │
│ 87 open      210 closed      3 errors                        │
│                                                              │
│ ▸ Recent activity                       [Details] [Cancel]   │
│   14:32:01  10.10.0.12   2 ports open                       │
│   14:32:02  10.10.0.18   timeout                            │
└─────────────────────────────────────────────────────────────┘
```

Anatomi wajib: **(1) nama tool + status, (2) ringkasan parameter, (3)
progress atau counter, (4) aktivitas terakhir (3 baris), (5) aksi.**

Status pill memakai warna + ikon + teks (bukan warna saja).

### 4.2 Task Detail (drawer/page) — tab: Overview · Results · Logs · Files

**Overview:** tool + versi, parameter lengkap, scope yang dipakai, waktu
mulai/durasi, counters, error pertama bila ada.

**Results:** tabel virtualized — kolom mengikuti tool:

```text
Target         Port   State   Service   Banner
10.10.0.12     22     open    ssh       OpenSSH 8.9
10.10.0.12     443    open    https     nginx
10.10.0.18     —      error   —         connection timeout
```

Search box, filter state (open/closed/error), sort kolom, klik baris →
detail flyout. Pagination dari SQLite (50 baris/halaman).

**Logs:** virtualized, timestamp + level chip + msg, filter level,
auto-follow toggle (ikon "⏸ pause scroll" ≠ "■ stop task"), indikator
"N new lines" saat tidak follow, copy line, unduh `task.log`.

**Files:** daftar artifact — nama, ukuran, jumlah entri, `[Open]` `[Show in folder]`.

### 4.3 Komponen chat

- **Blok, bukan bubble menggembung:** nama pengirim kecil (You/Assistant),
  teks penuh lebar. Bubble hanya untuk pesan pendek user.
- **Attachment chip:** ikon file + nama + jumlah baris. Klik → flyout preview
  (maks 200 baris, monospace).
- **Utility chip:** kartu kecil untuk `read_input` dsb — satu baris: ikon,
  nama, ringkasan hasil ("targets.txt · 256 entries").
- **Param form mini:** muncul saat AI meminta parameter angka/pilihan —
  input + tombol Start; bisa juga dijawab lewat chat teks biasa.
- **Result summary block:** setelah task selesai — counters dalam kartu
  kecil + daftar artifact + tombol aksi.
- **Status line thinking:** satu baris ikon + teks ("Menyiapkan scan…")
  — bukan narasi panjang; multi-langkah tampil sebagai checklist ringkas
  (lihat 4.4).

### 4.4 Plan/step indicator (saat merangkai tool)

```text
Steps
  ✓ Read target list        done
  ⟳ Discover live hosts     running · 152/256
  · Check HTTP services     pending
```

Berbasis task nyata (bukan teks AI): setiap baris = task ID; klik =
buka detail.

### 4.5 Landing screen (empty state)

```text
                    What would you like to check?

  ┌────────────────┐ ┌────────────────┐ ┌────────────────┐
  │ 📡 Discover    │ │ 🔌 Check TCP   │ │ 🌐 Probe HTTP  │
  │ live hosts     │ │ ports          │ │ services       │
  └────────────────┘ └────────────────┘ └────────────────┘
  ┌────────────────┐ ┌────────────────┐
  │ 🔒 Inspect TLS │ │ 🧭 Enumerate   │
  │ certificates   │ │ subdomains     │
  └────────────────┘ └────────────────┘

  Recent tasks: Host Discovery · 2h ago · 38 live hosts

  [📎] Describe your task…                        [Send]
```

Quick action = shortcut ke intent; setelah itu alurnya sama dengan chat
(agent tetap mengklarifikasi paramater). **Bukan implementasi scanner kedua.**

### 4.6 Scope & provider status

- Footer sidebar: chip scope aktif; klik → scope manager.
- Header chat: titik status provider (ok/warn/error) + nama model; klik →
  Settings. Tooltip: "Tools run locally. Chat and tool summaries are sent
  to the configured AI service."

### 4.7 Settings

Bagian: **Provider** (base URL, key via keychain, model, tombol Test),
**Defaults** (concurrency, timeout, workspace path), **Appearance** (theme,
font size), **Privacy** (data yang dikirim ke provider — penjelasan +
tombol export audit log), **About** (versi, tool versions dari registry).

### 4.8 Scope wizard

First-run atau saat scope kosong dan user minta scan:

```text
Targets allowed to be scanned
┌──────────────────────────────────────────────┐
│ 10.10.0.0/24                        [✕]      │
│ + Add CIDR / IP                               │
└──────────────────────────────────────────────┘
☑ I confirm these ranges belong to my organization
                              [Save scope]
```

Validasi: CIDR valid, dedup, overlap di-merge, warning untuk /8–/16.

## 5. State management frontend

| Store (zustand) | Isi |
|---|---|
| `chatStore` | Pesan aktif, streaming buffer, status giliran |
| `taskStore` | Task map by ID (dari event + query awal), subscribed IDs |
| `settingsStore` | Theme, provider meta, defaults |
| `scopeStore` | Scope list + status |

- Semua event Wails masuk lewat `lib/wails.ts` → dispatch ke store —
  komponen tidak subscribe event mentah.
- Re-render aman volume tinggi: task card subscribe selector sempit
  (`task.counters.open`), bukan objek task penuh.
- Persist kecil (UI prefs) via localStorage; data bisnis selalu dari Go.

## 6. Aksesibilitas

- Kontras: teks utama ≥ 7:1, sekunder ≥ 4.5:1 (audit dengan axe).
- Focus ring 2 px `--accent` dengan offset — tidak pernah dihapus.
- Status selalu warna + ikon + teks (mis. pill `● Running`).
- Shortcut: `Ctrl+N` chat baru · `Ctrl+K` command palette (pasca-MVP) ·
  `Esc` tutup drawer · `Ctrl+Enter` kirim · `Ctrl+Shift+C` cancel task fokus.
- Log dan tabel: navigasi keyboard, `aria-live=polite` untuk status task.
- Ukuran font opsional 90–110%.

## 7. Performa UI

- Virtualisasi: log (`@tanstack/react-virtual`), tabel hasil, daftar task.
- Streaming teks: buffer `chat:delta` → flush per frame (`requestAnimationFrame`),
  bukan setState per token.
- Batas DOM: maksimum 500 node baris log/hasil ter-render.
- Task card update selector-based; progress bar pakai CSS transform.
- Dev mode: React StrictMode + event listener audit (EventsOff leak check).

## 8. Hal yang sengaja TIDAK ada (MVP)

Grafik dashboard, node editor workflow, marketplace plugin, terminal shell
umum, avatar agent besar, animasi thinking panjang, pause/resume (backend
belum support), multi-window.

## 9. Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| U1 | Dark-first + light theme penuh | Preferensi user security tools + fleksibilitas |
| U2 | Task detail = drawer, bukan kolom 3 | Ruang untuk tabel/log; responsif lebih baik |
| U3 | Collapse ≠ Cancel | Kesalahan umum; ikon+label dibedakan keras |
| U4 | Quick action = intent, bukan scanner kedua | Satu jalur eksekusi (chat), tidak ada fork |
| U5 | Virtualisasi log & tabel wajib | Volume scan internal bisa besar |
| U6 | Param form mini opsional di chat | Input presisi tanpa memaksa form penuh |
