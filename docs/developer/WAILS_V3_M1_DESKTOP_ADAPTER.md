# M1 · Adapter desktop dan katalog komponen

Pengujian lokal 2 Januari 2027 pada branch `prep/wails-v3-baseline`, berbasis `b61766a`. Aplikasi masih memakai Wails v2.16.0. Gunakan [pembanding M0](WAILS_V3_M0_BASELINE.md) untuk kontrak publik dan [rencana](WAILS_V3_IMPLEMENTATION_PLAN.md) untuk batas migrasi v3.

Kode aplikasi M1 berakhir di `22f380c`. Biner Linux diuji dari working tree sebelum pemisahan commit. Biner lokal `build/bin/m1/agent1337-linux-amd64` memiliki SHA-256 `ae74214fda427971a3373b4f3d7b173ba9785d544aa60e0e6e0f9922f70a2511`. Jalankan `(cd build/bin/m1 && sha256sum -c SHA256SUMS)` pada mesin build. Biner, tangkapan layar dan workspace sintetis tidak masuk Git. Paket instalasi untuk rollback lintas OS masih terbuka.

## Kepemilikan kode

| Tanggung jawab | Pemilik | Kontrak |
|---|---|---|
| Bootstrap dan penyimpanan | [main.go](../../main.go), [workspace lock](../../internal/desktop/workspace_lock.go) | Ambil kunci sebelum membuka log, SQLite atau menjalankan recovery. Kegagalan menutup sumber daya yang sudah dibuka. |
| Dialog, jendela, peramban dan event | [desktopHost](../../desktop_host.go), [implementasi v2](../../desktop_wails_v2.go) | Context Wails hanya tersedia di adapter. Untuk pengujian tanpa jendela, dialog mengembalikan error dan event diabaikan. |
| Startup dan shutdown | [app_lifecycle.go](../../app_lifecycle.go), [tray](../../desktop_tray.go) | Satu sink per produsen. Aplikasi memiliki context sendiri dan menunggu watcher serta playbook sebelum menutup DB. |
| Binding, event dan URL frontend | [transport.ts](../../frontend/src/lib/wails/transport.ts) | Fasad domain stabil. Disposer hanya melepas pelanggan terkait. Jika runtime atau sebagian objek Go sudah ada, binding yang hilang menghasilkan error. Mode browser mandiri tetap memakai fallback lokal. |
| Token dan urutan CSS | [tokens.css](../../frontend/src/design/tokens.css), [main.tsx](../../frontend/src/main.tsx) | Periksa kedua tema melalui DesignTokens dan urutan stylesheet melalui StyleLayers. Samakan impor CSS di entri katalog bila urutannya berubah. |
| Status koneksi | [providerStatus.ts](../../frontend/src/lib/providerStatus.ts), [ProviderState](../../frontend/src/components/ProviderState.tsx), [providerState.css](../../frontend/src/components/providerState.css) | Domain memilih label dan tone. Komponen menampilkan teks, keterangan dan indikator warna. |
| Dialog proyek | [CreateProjectModal](../../frontend/src/components/CreateProjectModal.tsx), [focusTrap](../../frontend/src/lib/focusTrap.ts), [08-overlays.css](../../frontend/src/app/phantom/08-overlays.css) | Rekam pemicu sebelum fokus ke nama proyek. Esc mengembalikan fokus ke pemicu. |
| Model dan effort | [ModelFlyout](../../frontend/src/components/composer/ModelFlyout.tsx), [03-chat.css](../../frontend/src/app/phantom/03-chat.css) | Pemilih mengelola pencarian, navigasi dan fokus. Store provider menyimpan pilihan. Aksi desktop lintas panel mengikuti [handler keyboard](../../frontend/src/app/keyboard/useKeyboardShortcuts.ts). |

## Peluncuran dan penutupan

Kunci `.agent1337.launch.lock` menutup celah sebelum Wails mendaftarkan identitas native. Pada Linux, `OnStartup` dapat berjalan sebelum pendaftaran D-Bus selesai. Lepaskan kunci peluncuran saat `OnDomReady` atau ketika peluncuran gagal. Instans yang datang terlalu awal hanya menampilkan petunjuk menunggu. Setelah webview siap, peluncuran kedua menggunakan mekanisme fokus bawaan Wails. Bila penerusan tidak tersedia, tampilkan petunjuk yang sama tanpa membuka DB.

Kunci `.agent1337.lock` melindungi satu root kanonis sampai shutdown dan penutupan log selesai. OS melepaskan kunci saat proses berhenti, termasuk setelah crash. Biarkan kedua file tetap ada. Menghapus file saat aplikasi aktif dapat memisahkan pemilik kunci. Biner lama sebelum M1 belum mengikuti protokol ini dan harus ditutup sebelum upgrade.

Tombol tutup memeriksa task nonterminal, giliran chat aktif dan antrean. Jika pemeriksaan gagal atau dialog gagal, pertahankan jendela dan laporkan masalah. Saat ada pekerjaan, jawaban Yes pada pertanyaan keluar menghentikan pekerjaan, No mempertahankannya. Di Windows, Close to tray memerlukan tray yang siap. Quit eksplisit dari tray menawarkan Yes untuk keluar, No untuk tetap di tray dan Cancel untuk mempertahankan tampilan. Jika autostart tersembunyi tidak memperoleh tray dalam lima detik setelah startup, tampilkan jendela.

## Katalog khusus pengujian

Jalankan `npm run dev -- --host 127.0.0.1 --port 5184 --strictPort` di `frontend/`. Buka [katalog lokal](http://127.0.0.1:5184/src/test/fixtures/desktop/index.html) di browser biasa. [Entri katalog](../../frontend/src/test/fixtures/desktop/main.tsx) memuat komponen produksi dengan data sintetis, menolak host desktop dan tidak menjadi entri build rilis.

1. Coba Phantom Void dan Moonlit Lilac, teks 100% dan 125%, tile 640 dan 360 px. Gunakan emulasi reduced motion browser untuk memeriksa preferensi OS.
2. Bandingkan empat status. Buka model lewat keyboard. Periksa pencarian, ID panjang, keadaan Pending, Empty, Error dan Disabled serta pemulihan fokus.
3. Buka dialog proyek. Nama kosong menonaktifkan Create project. Pengiriman nama menghasilkan status sementara lalu kegagalan sintetis. Tekan Esc untuk kembali ke tombol pembuka.
4. Tambahkan variasi di [DesktopCatalog](../../frontend/src/test/fixtures/desktop/DesktopCatalog.tsx) dan tes perilaku di [DesktopCatalog.test.tsx](../../frontend/src/test/DesktopCatalog.test.tsx). Periksa perubahan layout di browser dan webview asli secara terpisah.

## Bukti dan pengulangan

```sh
go test -race -tags webkit2_41 . -run 'Test(Desktop|HeadlessDesktop|WindowCloseWhileChatActive|BootstrapFailure|LinuxOptions)'
go test -race -tags webkit2_41 ./internal/desktop ./internal/housekeeping ./internal/programs
go test -race -tags webkit2_41 ./internal/agent -run '^TestParallelChatSubmissionAndScopedStop$'
(cd frontend && npm test -- DesktopCatalog DesktopContract DesktopTransport ComposerSubmission MCPPanelPresets DesignTokens StyleLayers FocusTrap ModelPicker)
```

- Frontend lulus 963 tes dalam 106 file, build produksi, dan audit npm. Katalog tidak masuk bundle. Vite memperingatkan bahwa chunk utama melampaui 500 kB.
- Go lulus tes terarah dengan race detector untuk desktop, lifecycle, chat paralel, housekeeping dan watcher. Build Windows dan Darwin, gooslint, gofmt, vet, staticcheck, govulncheck serta doccheck lulus. Jalankan seluruh suite race sebelum push.
- Tes proses anak memeriksa root sama, alias symlink bila tersedia, root berbeda dan pelepasan kunci setelah proses keluar tanpa menutup handle. Tes Go juga mencakup bootstrap gagal, event setelah pelepasan sink dan konfirmasi selama chat tertahan.
- Linux amd64, WebKitGTK 2.54.6, Xvfb dan session bus privat. Tahan kunci peluncuran di workspace kosong dan buka aplikasi. Dialog konflik muncul tanpa pembuatan DB atau pengambilan nama D-Bus. Lepas kunci dan buka pemilik saat dialog masih ada. Setelah siap, jalankan lagi. Instans tambahan keluar melalui D-Bus, pemilik tetap hidup. Dalam fixture terpisah dari data pengguna, satu baris task sintetis berstatus running mengaktifkan dialog. No mempertahankan proses, Yes menutupnya. Kunci dapat diambil lagi dan SQLite `PRAGMA quick_check` menghasilkan `ok` setelah penutupan dan pembukaan ulang.
- Chromium pada 900 × 780 dan 520 × 650 memperlihatkan pilihan model panjang terbungkus pada kedua tema. Pengujian keyboard menangkap dan memverifikasi perbaikan fokus Esc pada dialog proyek. Tes StrictMode melepas dan memasang ulang pelanggan 20 kali.
- Windows dan macOS baru melewati cross-build. Tray, dialog native di kedua OS tersebut, pembaca layar, paket rollback, kegagalan IPC tanpa session bus dan kontensi selama shutdown masih memerlukan verifikasi. Simpan bukti ini terpisah dari hasil M2.
