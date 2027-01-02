# Baseline Wails v2 untuk migrasi desktop

**1 Januari 2027 · `b61766acd497b18602efa3c2de527db83a654f92`**

[Blueprint](WAILS_V3_BLUEPRINT.md) · [Rencana implementasi](WAILS_V3_IMPLEMENTATION_PLAN.md) · [Kontrak](WAILS_V3_CONTRACTS.md) · [Sistem desain](../../DESIGN/WAILS_V3_DESIGN_SYSTEM.md)

## Acuan build

Kode aplikasi berasal dari `main` setelah PR #122. Pembanding menambahkan fixture, tes dan dokumentasi. Metadata workspace build mencatat working tree yang berisi dokumen baru. [CI commit acuan](https://github.com/c0del1ar/Agent1337/actions/runs/53145935017) lulus di Ubuntu dan Windows.

| Lingkungan | Bukti M0 |
|---|---|
| Linux amd64 | Arch, GTK 3.24.52, WebKitGTK 2.54.6, Wails CLI dan modul 2.16.0. Go 1.27.5, Node 26.15.1 dan npm 12.2.3 lokal. |
| Windows | CI native Go dan cross-build lulus. Installer, WebView2, tray, autostart dan pengujian GUI menunggu mesin Windows. |
| macOS | Cross-build lulus. Build CGO native, WKWebView, DMG dan tanda tangan menunggu mesin macOS. |
| GitHub Actions | Node 22 untuk frontend. Ada peringatan runtime Node 20 pada beberapa action. Evaluasi versi action saat M5. |

Biner pembanding Linux memakai aset Vite produksi, CSP produksi, stripping dan `trimpath`. Nama artefak lokal `agent1337-linux-amd64`. SHA-256 `7faea10325f00bf27ec5ddb89e667f5a6fa868416da5add289e9e6ddef8dc248`. Artefak ini membuktikan pembukaan ulang data pada v2. Verifikasi paket distribusi dan jalur downgrade setelah v3 masih dijadwalkan pada M5–M6.

```sh
(cd frontend && npm ci && npm run build)
go build -tags webkit2_41,production -trimpath -ldflags='-s -w' -o /tmp/agent1337-linux-amd64 .
sha256sum /tmp/agent1337-linux-amd64
go version -m /tmp/agent1337-linux-amd64
```

Untuk uji desktop lokal, gunakan direktori kosong sebagai `AGENT1337_WORKSPACE` dan display X11 terisolasi dengan session bus tersendiri. Buka aplikasi, ubah tema, tutup melalui pengelola jendela dan pastikan proses keluar sebelum menyalin workspace. Buka salinannya dengan biner acuan. Bandingkan `sqlite3 app.db '.schema'` sebelum dan sesudah serta jalankan `PRAGMA quick_check`. Periksa bahwa tema masih sama. Jangan arahkan uji ke workspace pengguna.

## Kontrak yang bisa diulang

- [Tes Go](../../desktop_contract_test.go) membandingkan 156 signature ekspor dengan [snapshot](../../frontend/src/test/fixtures/wails-v2/signatures.txt). Nama parameter dipertahankan agar perubahan urutan antara argumen bertipe sama tetap terdeteksi.
- [Fixture JSON](../../frontend/src/test/fixtures/wails-v2/chat.json) memeriksa bentuk submit, receipt, queue, detail percakapan dengan playback, dan daftar task kosong pada pembanding Go dan [adapter TypeScript](../../frontend/src/test/DesktopContract.test.ts). Adapter juga mencocokkan 155 pemanggilan domain dengan binding v2. `DesktopAction` tetap terdaftar sebagai metode yang dipakai dari Go.
- Mutasi sementara yang tertangkap mencakup nama metode keliru, urutan Stop di TypeScript, pertukaran parameter Stop di Go, perubahan nama field `messageId` dan pembungkusan tambahan pada event. Semua file produksi dikembalikan setelah uji.
- Gunakan fixture yang sama saat port binding v3. Ubah cara tes mengintersep transport saat generator v2 dihapus. Perubahan kontrak yang disengaja harus direview dan dicatat sebelum memperbarui snapshot.

```sh
go test -race -tags webkit2_41 . -run '^TestDesktop(BindingSignatures|ChatWireContract)$'
(cd frontend && npm test -- DesktopContract useRuntimeEvents ParallelChatStore ComposerSubmission)
```

## Hasil pengujian

| Pemeriksaan | Hasil |
|---|---|
| Go dengan race detector | 30 paket lulus, `TZ=UTC go test -p 3 -race -tags webkit2_41 ./...`. |
| Analisis dan cross-build | gooslint, gofmt, vet, staticcheck, govulncheck, build Windows dan Darwin lulus. govulncheck melaporkan 0 kerentanan yang dapat dijangkau. |
| Frontend | 959 tes di 104 file lulus. Build production, typecheck setelah penambahan tes dan npm audit lulus. Audit menemukan 0 kerentanan. |
| Locale id_ID | 69 tes kontrak, desain, fokus, keyboard dan chat paralel lulus. Hasil ini mencakup delapan suite yang dipilih. |
| Dokumen | doccheck dan pemeriksaan whitespace lulus. |

## Bukti visual dan perilaku

Gunakan `native/` di direktori artefak lokal sebagai referensi. Xvfb menggunakan X11, resolusi 1600 × 1000 dan rendering perangkat lunak. AT-SPI tidak tersedia pada session bus pengujian. Penilaian pembaca layar dan GPU masih terbuka.

| Skenario | Bukti dan batas |
|---|---|
| Home, Chat Solo, Split, Tasks Solo, Settings | Screenshot Phantom Void dan Moonlit Lilac. Shortcut Ctrl+1 hingga Ctrl+3, escape dan peralihan tema dicoba melalui jendela asli. Ada tangkapan split 520, 760, 900, 1024 dan 1440 px serta Settings pada 520 × 580 dan 520 × 650. Pada 520 px, strip kategori Settings bisa digulir horizontal sesuai perilaku desain. |
| T01 dan bagian pembukaan ulang T11 | Jendela dibuka dan ditutup secara normal. Salinan workspace sintetis dibuka ulang, tema bertahan, `PRAGMA quick_check` menghasilkan `ok` dan skema identik. Pengujian persaingan proses kedua saat shutdown dan downgrade dari v3 masih terbuka. |
| T02 dan T04 | Pada WebKitGTK, provider loopback menahan chat agenda A saat chat draft B mengirim prompt dan menyelesaikan jawaban. Setelah kembali ke A, Stop menandai A `canceled` dan B tetap `completed` di SQLite. Provider dibatasi ke respons teks dan fixture memakai deny list semua tool. Bekerja pada dua chat tanpa proyek di GUI. Tes Go `TestParallelChatSubmissionAndScopedStop` juga mencakup proyek sama, proyek berbeda, antrean dan Stop. |
| T03 dan T05–T08 | Cakupan parsial melalui tes scheduler, playback, penerimaan persetujuan, pengiriman lampiran, isolasi provider dan batas preview. Menunggu rekaman GUI lengkap saat pengujian paritas. |
| T09, T10, T12 dan V01–V05 | Ada pembanding visual Linux dan tes fokus. Tray, toast, autostart, dialog file, IME, HiDPI dan pembaca layar masih perlu eksekusi native. Project, Operations, Library, Workbench serta overlay approval belum memiliki rangkaian tangkapan lengkap pada acuan ini. |

Untuk mengulang pembanding chat, siapkan workspace sintetis dengan dua percakapan dan OpenAI-compatible loopback tanpa kunci nyata. Atur deny list semua tool. Provider mengirim jawaban teks dari dua prompt tetap, dengan request A ditahan sampai tindakan Stop. Pastikan B selesai sebelum A dilepas. Periksa status Run dan isi pesan di SQLite setelah jendela ditutup. Simpan fixture provider dan screenshot pada direktori artefak pengujian.

Saat startup dengan pengaturan provider berisi data, percobaan pertama pada session bus standar tertahan saat aktivasi Secret Service. Uji loopback berhasil dengan session bus privat yang tidak mengaktifkan layanan host. Pertahankan uji terpisah untuk alur keyring desktop sesungguhnya. Backup workspace dan pemindahan mesin memiliki kebutuhan berbeda jika kunci disimpan di keyring OS.

### Pengukuran awal Linux

Sepuluh proses baru dibuka berurutan pada Xvfb dengan cache OS yang sama. Median dari spawn sampai jendela pertama tampil adalah **540,5 ms**. Median jumlah RSS proses aplikasi dan turunannya satu detik setelah jendela tampil adalah **652.542 KiB**, sekitar **637 MiB**. Jumlah RSS dapat menghitung halaman bersama beberapa kali. Angka waktu ini mengukur jendela terlihat. Pengukuran sampai Composer siap, latensi token pertama, penggunaan memori dua stream dan latensi Stop masih memerlukan pengambilan sampel yang simetris pada v2 dan v3. Jangan gunakan angka dari Xvfb sebagai ambang produksi lintas OS.

## Lokasi bukti pada mesin yang dipakai

Direktori kerja sementara `/tmp/agent1337-wails-m0.9PtArDeX/` berisi biner, log CI lokal, screenshot pada `native/`, CSV sampel startup, dan probe loopback pada `native/chat-probe/`. File sementara dikecualikan dari Git. Gunakan perintah di atas untuk membuat artefak baru bila direktori sementara dibersihkan.
