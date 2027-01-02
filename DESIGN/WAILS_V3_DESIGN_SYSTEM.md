# Sistem desain desktop Agent1337 untuk Wails v3

**Usulan implementasi · acuan `main` pada `b61766a` · 1 Januari 2027**

[Blueprint desktop](../docs/developer/WAILS_V3_BLUEPRINT.md) · [Rencana M0–M7](../docs/developer/WAILS_V3_IMPLEMENTATION_PLAN.md) · [Kontrak IPC](../docs/developer/WAILS_V3_CONTRACTS.md)

## Tujuan dan batas keputusan

Pengguna yang menjalankan beberapa pekerjaan harus selalu bisa menjawab tiga pertanyaan. Percakapan mana yang sedang saya lihat? Pekerjaan mana yang memerlukan keputusan? Apa yang akan terpengaruh jika saya menekan Stop atau menutup jendela?

[Phantom Purple V2](PHANTOM_PURPLE_V2.md) tetap menentukan identitas visual. [Anti-Nested Surfaces](ANTI_NESTED_SURFACES.md) menentukan hierarki permukaan. [Behavior map](../docs/UI_UX_BEHAVIOR_MAP.md) menentukan perilaku yang harus dipertahankan. Versi Wails mengacu pada framework desktop. Spesifikasi ini menghubungkan ketiganya lewat kontrak komponen, perilaku native, dan tes. Perubahan pengalaman yang disengaja dicatat terpisah beserta hasil perbandingan v2 dan v3.

Pekerjaan migrasi memprioritaskan kesetaraan antarmuka. Hindari penulisan ulang semua CSS, penggantian UI kit, atau pembukaan fitur multi-window sekaligus. Komponen usulan di bawah dibuat bertahap ketika ada pemakai nyata.

## 1. Komposisi ruang kerja

Pertahankan rel kiri, sidebar proyek, workspace tile, panel Tasks & Agents dan status bar. Penanda ungu tipis mengikuti pilihan aktif. Warna status mengarahkan perhatian ke keputusan dan kegagalan. Judul dan teks rata kiri, angka diperbandingkan pada kolom yang sama. Garis waktu pekerjaan menghubungkan aktivitas yang berurutan. Jawaban akhir tetap terbaca setelah aktivitas dilipat.

Contoh tata letak Split pada jendela lebar, dengan data sintetis.

```text
Rail   Projects               Labs / Review notes                 Tasks & Agents
       Labs                   --------------------------------    ------------------
  1    ▏Review notes          [notes.md]                           Approval needed
  2     Running               Summarize the open questions.         Export report
  3     Compare drafts                                             Review request
        Needs approval        ▸ Work · 3 steps
                              Two questions remain …               Running
       No project             Copy response     16.20               Review notes
        Outline · Queued
                              [Write a follow-up…              ]
                              Attach    Model ▾    Effort ▾   Stop
       Split                  Active · not checked                 2 running
```

Pada tile sempit, utamakan konteks percakapan, isi dan kontrol pekerjaan. Gunakan drawer yang sudah ada untuk navigasi. Preview file dapat berpindah dari panel ke dialog dengan file dan posisi baca yang sama.

```text
Menu   Labs / Review notes               Tasks
       [notes.md]
       Summarize the open questions.
       ▸ Work · 3 steps
       Two questions remain …
       Copy response                    16.20

       [Write a follow-up…                  ]
       Attach      Model ▾      More ▾   Stop
       Active · not checked          2 running
```

Sketsa menunjukkan prioritas informasi. Perubahan posisi atau pengelompokan kontrol seperti More harus diuji dengan keyboard sebelum diadopsi. Satu baris chat cukup untuk judul dan satu baris tambahan untuk status. Hindari duplikasi panel status untuk setiap pekerjaan.

| Keputusan layout | Aturan |
|---|---|
| Jendela | Pertahankan minimum 520 × 580 dan default 1180 × 820. Uji tinggi pendek, DPI monitor dan perubahan ukuran saat overlay terbuka. |
| Tile | Ukur luas konten tile setelah sidebar dan splitter, termasuk pada jendela lebar. Pakai container query untuk perubahan visual lokal dan satu pengukur bila perlu mengubah perilaku React. |
| Konten | Gunakan `min-inline-size: 0` pada anak flex/grid dan `minmax(0, 1fr)` pada kolom fleksibel. ID model, path, judul dan error panjang boleh membungkus. Pertahankan nilai utuh untuk copy dan nama aksesibel. |
| Scroll | Satu pemilik scroll utama per pane. Tabel, kode dan log panjang boleh scroll lokal. Fokus, footer dan aksi approval harus tetap dapat dicapai. Jangan menyembunyikan overflow global untuk meloloskan tes. |
| Pengurangan ruang | Urutkan pengurangan dari metadata sekunder, label tambahan dan panel opsional. Pertahankan identitas target, status kritis, Stop dan jalan menuju approval. Simpan pilihan lebar pengguna saat ruang kembali tersedia. |
| Settings | Pertahankan sidebar yang menyempit di 1100 px dan kategori horizontal serta AI Runtime bertumpuk di 900 px ke bawah. Jangan menyalin breakpoint Settings ke tile chat. |

## 2. Token dan tema

[design/tokens.css](../frontend/src/design/tokens.css) adalah sumber nilai. Tabel berikut mencatat sampel baseline untuk review. Komponen menggunakan nama token. Hindari duplikasi palet dalam TypeScript atau Go.

| Peran | Token | Phantom Void | Moonlit Lilac |
|---|---|---|---|
| Kanvas | `--bg-app` | `#0b0814` | `#efeaf8` |
| Workspace | `--bg-surface` | `#151020` | `#fbf9ff` |
| Output teknis | `--bg-inset` | `#0d0917` | `#e6ddf4` |
| Teks utama | `--text-primary` | `#f4efff` | `#1b1230` |
| Aksen | `--accent` | `#9270f5` | `#7047c6` |
| Kegagalan | `--error` | `#f1849f` | `#a12645` |

- **Alur token.** Nilai dasar → peran semantik → variabel lokal bila komponen memerlukannya. Gunakan `--surface-workspace`, `--surface-selected`, `--surface-elevated`, `--surface-inset` dan pasangan warna teks. Aksen bukan jaminan kontras untuk label kecil. Ukur warna hasil komposisi termasuk hover dan transparansi.
- **Permukaan.** Kanvas → workspace datar → satu lapisan konteks bila perlu → satu inset teknis per area yang dibuka. Pisahkan isi dengan jarak, indentasi dan hairline. Bayangan hanya untuk elemen mengambang. Gunakan dialog konfirmasi di atas pemiliknya tanpa membungkus isinya dalam kartu lagi.
- **Tipografi.** Inter untuk teks dan kontrol, Space Grotesk untuk judul workspace atau dialog, JetBrains Mono untuk kode dan data teknis. Skala awal 12 px minimum pada 100%, isi 15 px, kode 13 px, judul 21 px. Warisi `--font-scale` dari [useSettings](../frontend/src/features/settings/useSettings.ts). Uji 50%, 100%, 125%, 150% dan 200%. Periksa pembesaran ganda dari zoom webview dan DPI.
- **Ukuran.** Gunakan skala jarak 4, 8, 12, 16, 24, 32 px dan radius 6–12 px dari token. Tinggi tombol normal 36 px. Untuk kontrol ringkas 30 px, targetkan area interaksi minimal 32 px tanpa menumpuk hit area. Target 44 px untuk switch beserta label.
- **Gerak.** Gunakan durasi 130/160 ms dari token. Batasi animasi pada transisi yang membantu orientasi. Spinner berhenti saat gagal, menunggu keputusan atau selesai. Mode reduced motion mempertahankan label status tanpa gerakan berulang. Jangan memulai ulang animasi setiap delta.
- **Tema.** SQLite menyimpan preferensi. Terapkan `data-theme`, `color-scheme` dan skala sebelum menampilkan isi. Pertahankan pilihan manual saat tema OS berubah. Hindari kilatan gelap saat membuka tema terang, termasuk [background awal HTML](../frontend/index.html) dan warna native awal. Jika cache awal diperlukan, batasi ke preferensi visual dan sinkronkan lagi setelah backend siap. Jaga CSP produksi.

## 3. Kontrak komponen dan kepemilikan

```text
Komponen dasar dan token
  └─ Pola bersama untuk status, daftar, overlay dan output
       └─ Fitur chat, proyek, Operations, Library, Workbench, Settings
            └─ Shell React yang menghubungkan aksi pengguna dengan adapter desktop
```

Dependensi tampilan mengarah ke lapisan yang lebih dasar. Komponen dasar menerima props, slot dan callback. Jangan impor Wails, store domain, OS atau API provider di dalamnya. Adapter menerjemahkan event menjadi state domain. Fitur menentukan label, kemampuan dan aksi yang sah. Satu sumber status dipakai ulang di semua tampilan.

| Pola usulan | Kontrak minimum | Pemakai pembuktian |
|---|---|---|
| Button dan IconButton | Label aksesibel, tipe tombol eksplisit, pending yang mencegah aksi ganda, disabled beserta alasan, focus-visible | Kirim, Stop, Copy, Simpan |
| Field, Switch dan Select | Label, hint, error yang terhubung, value terkontrol, pembatalan tanpa menimpa nilai lama | Settings, pilihan model, mode dan effort |
| StatusText dan Notice | Teks, tone, detail, aksi opsional, kebijakan announcement. Domain membedakan gagal, belum dicek dan tidak aktif | [ProviderState](../frontend/src/components/ProviderState.tsx), sidebar, status bar, status Run |
| Menu dan pemilih berfilter | Nilai dipilih berbeda dari item berfokus, keyboard, IME, hasil kosong, error, retry dan pengembalian fokus | [ModelFlyout](../frontend/src/components/composer/ModelFlyout.tsx), command palette, pilihan skill |
| Dialog, Drawer dan Popover | Pemilik, pemicu, alasan penutupan, kebijakan klik luar, fokus awal dan pemulihan. Trap hanya untuk modal | Settings, approval, preview, detail task |
| Disclosure dan Output | Label ringkas, aria-expanded, status terbaca saat tertutup, batas tinggi dan scroll lokal | Langkah kerja, konteks, tool, diagnostik |
| ListRow dan DataTable | Kunci stabil berbasis ID, seleksi, navigasi keyboard, keadaan kosong dan pemulihan posisi | Proyek, daftar task, Library dan Workbench |

Mulai dari komponen yang sudah ada. Ekstrak ke `frontend/src/design/` setelah dua pemakai membutuhkan perilaku yang sama atau bila ada aturan aksesibilitas kritis. Contoh pertama adalah memisahkan render indikator status dari [penentuan status provider](../frontend/src/lib/providerStatus.ts), lalu menggunakannya pada sidebar dengan pemetaan status chat tersendiri. Hindari parameter bernama khusus layar seperti `isSettings` pada komponen generik.

### Keadaan dan pemulihan

| Keadaan | Informasi dan aksi | Hal yang dilarang |
|---|---|---|
| Startup atau sinkronisasi | Tampilkan keadaan menunggu. Saat reconnect pertahankan konten terakhir dengan penanda yang jelas. | Menganggap daftar kosong atau provider belum dikonfigurasi sebelum request selesai |
| Antre | Bedakan antre giliran di chat yang sama dan menunggu kapasitas. Cancel mengacu ke ID pesan. | Menampilkan posisi perkiraan sebagai angka pasti |
| Streaming | Stop terikat ke Run. Tampilkan aktivitas latar tanpa mengalihkan fokus atau memaksa scroll. | Membuat pekerjaan baru saat remount atau mengumumkan setiap token |
| Perlu jawaban atau approval | Tampilkan identitas percakapan dan konsekuensi. Tombol tetap terlihat saat alasan panjang. | Fokus otomatis ke keputusan berisiko, persetujuan dari toast atau tombol default berbahaya |
| Gagal, parsial, belum tersimpan | Pakai alasan dan aksi dari kontrak backend. Pertahankan jawaban parsial dan draft. | Menawarkan pengiriman ulang ketika hanya penyimpanan yang gagal |
| Selesai | Pisahkan langkah yang bisa dilipat dari jawaban akhir. Waktu dan Copy berada di akhir jawaban. | Menyembunyikan kegagalan yang belum ditangani saat aktivitas dilipat |

## 4. Interaksi native dan aksesibilitas

- Satu pemilik perintah untuk keyboard, menu native, palette dan tray. Arahkan semuanya ke aksi yang sama dengan validasi konteks. Hindari eksekusi ganda antara shortcut native dan DOM. Pertahankan Workspaces 1–3, navigasi tile, pintasan aplikasi serta tombol edit standar OS. Gunakan [handler keyboard](../frontend/src/app/keyboard/useKeyboardShortcuts.ts) sebagai pembanding.
- Dialog native memegang interaksi sampai ditutup. Setelah kembali, pulihkan fokus sesuai aksi. Memilih lampiran mengembalikan caret ke draft, Cancel kembali ke pemicu. Bila pemicu hilang saat chat berpindah, pilih target aman dalam tampilan yang aktif. Jangan membuka dialog lintas chat.
- Escape ditangani lapisan teratas. IME menyelesaikan komposisi terlebih dahulu, kemudian menu lokal, konfirmasi dan overlay sesuai urutan buka. Lanjutkan ke aturan workspace bila tidak ada lapisan yang menangani. Gunakan [focus trap](../frontend/src/lib/focusTrap.ts) yang ada. Uji Tab, Shift+Tab, Enter dan Escape pada overlay bertumpuk.
- Fokus keyboard terlihat pada kontrol aktif. Hindari garis dekoratif di seluruh Composer. Kontras teks aktif minimal 4,5∶1 dan indikator fokus serta kontrol penting minimal 3∶1. Uji mode high contrast OS, reduced motion, screen reader dan nama aksesibel. Gunakan status polite untuk perubahan bermakna dan alert untuk kegagalan yang perlu tindakan.
- Ikuti preferensi OS untuk dialog sistem. Pastikan fallback saat kemampuan native tidak tersedia. Tray, toast dan autostart mengikuti dukungan platform dari backend. Tema aplikasi tidak boleh mengorbankan keterbacaan dialog OS.
- Siapkan kemungkinan banyak jendela lewat pemisahan state. Tema dan preferensi bersifat global. Riwayat, Run dan approval mengikuti identitas backend. Fokus, overlay, scroll, ukuran panel dan listener dimiliki tiap jendela. Saat fitur itu dirancang kelak, tetapkan satu pemilik draft dan satu pemenang tiap keputusan. Selama migrasi, gunakan satu jendela.

## 5. Evolusi CSS dan pengujian

Urutan aktif [main.tsx](../frontend/src/main.tsx) adalah tokens → base → shell → compositor → premium → [phantom.css](../frontend/src/app/phantom.css) dengan 11 modul → settings. Ada pula stylesheet yang diimpor komponen, seperti [providerState.css](../frontend/src/components/providerState.css). Tiga lembar lama berjumlah 22.038 baris pada acuan ini. Jangan menambah lembar override global untuk Wails v3.

1. **Catat pemilik.** Setiap pola punya satu sumber style utama. Gunakan scope root komponen dan token. Perluas cakupan pemindai CSS ke file milik komponen dan subfolder baru. Aturan baru tidak menambah warna mentah atau `!important` tanpa alasan migrasi.
2. **Pindahkan satu pola.** Rekam kondisi awal dan hasil computed style pada kedua tema. Pindahkan konsumen satu domain, hapus deklarasi lama yang sudah tidak diperlukan, lalu periksa selector, lazy loading dan urutan import. Jangan menerapkan CSS cascade layers hanya pada file baru tanpa menguji prioritas aturan lama.
3. **Sediakan katalog pengujian internal.** Gunakan komponen produksi dan fixture sintetis di harness khusus tes, terpisah dari bundle produksi. Setiap pola punya contoh default, fokus, disabled, pending, kosong, error, teks panjang dan ukuran sempit yang relevan. Tampilkan kedua tema, skala teks dan reduced motion. Katalog tidak memerlukan akun atau koneksi provider.
4. **Kelola perubahan.** Setiap PR perubahan token, props, shortcut atau perilaku menyebut pemilik, daftar konsumen, alasan, bukti sebelum/sesudah dan cara kembali. Untuk perubahan yang memutus kompatibilitas, sediakan alias sementara dan langkah migrasi. Hapus alias setelah pemanggil terakhir pindah dan tes lulus.

### Gerbang desain per tahap

| Tahap | Bukti yang diwajibkan dalam rencana |
|---|---|
| M0 | Baseline kedua tema di Home, Chat Solo, Split, Tasks Solo, Settings, Project, Operations, Library dan Workbench. Rekam drawer, preview, picker dan approval. Simpan data sintetis dengan metadata OS, webview, DPI dan ukuran tile. |
| M1 | Petakan pemilik token, style, fokus dan aksi. Gunakan [katalog M1 dan peta pemilik](../docs/developer/WAILS_V3_M1_DESKTOP_ADAPTER.md) untuk indikator status, dialog dan pemilih model. Buktikan hasil v2 tetap setara. |
| M2 | Uji startup tema terang/gelap tanpa flash, font lokal offline, keyboard, dua stream dan fokus Cancel pada webview v3 asli. |
| M3 | Buktikan semua keadaan pada tabel status dengan event terurut, terlambat dan reconnect. Pastikan jumlah listener kembali ke baseline setelah 20 siklus buka/tutup. |
| M4 | Jalankan skenario visual dan native di bawah pada ketiga OS. Catat keterbatasan teknologi bantu secara eksplisit. |
| M5–M6 | Jalankan tes token, style, interaksi, screenshot dan pemeriksaan native. Review perbedaan per OS dan per tema. Tahan rilis bila aksi kritis tidak dapat diakses atau ada regresi data/fokus. |
| M7 | Periksa pemakaian alias dan deklarasi legacy, hapus hanya yang sudah tidak dipakai. Tambahkan contoh pola baru bersama setiap fitur berikutnya. |

### Skenario visual yang harus bisa diulang

- **V01** — Kedua tema pada lebar 520, 760, 900, 1024 dan 1440 px, termasuk 520 × 580 dan 520 × 650. Resize splitter sampai tile lebih sempit dari jendela. Verifikasi scroll dokumen, overlap, fokus, area klik dan keterjangkauan Stop.
- **V02** — Model `idrry/cop-freeai-id/mistral/glm-5.3-flash`, path Unicode panjang, error multi-baris, tool gagal dan approval terbuka. Teks tidak bertumpuk. Copy mempertahankan nilai asli.
- **V03** — Scroll ke riwayat A, B selesai di latar, A meminta jawaban, preview dibuka, ubah ukuran, tutup preview lalu kembali ke draft. Fokus dan posisi baca konsisten. Announcement hanya sekali.
- **V04** — Toggle tema dan skala saat picker terbuka. Pindahkan jendela ke monitor dengan DPI berbeda. Buka dialog native, Cancel, lalu uji IME dan shortcut. Tidak ada perintah ganda.
- **V05** — Pulihkan dari startup lambat dan kegagalan binding. Simulasikan window hide/show, toast, tray gagal dan konfirmasi Quit ketika dua Run aktif. Cegah jendela hilang tanpa cara membuka kembali.

Gunakan [DesignTokens](../frontend/src/test/DesignTokens.test.ts), [StyleLayers](../frontend/src/test/StyleLayers.test.ts), [FocusTrap](../frontend/src/test/FocusTrap.test.tsx), [ModelPicker](../frontend/src/test/ModelPicker.test.tsx) dan [ParallelChatStore](../frontend/src/test/ParallelChatStore.test.ts) sebagai dasar. Tambahkan tes negatif yang sengaja menghilangkan fokus, menurunkan kontras dan memanjangkan label. Simpan pembanding gambar per mesin render dan DPI. Mask waktu dan data berubah saja. Tinjau perbedaan secara manual sebelum mengganti baseline. Bukti dari browser, webview native dan pembaca layar dicatat terpisah.
