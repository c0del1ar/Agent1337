# M4 · Penutupan desktop, dialog dan pemulihan data

**2 Januari 2027** · Implementasi `e0d194c` di `integration/wails-v3` melanjutkan [M3](WAILS_V3_M3_CONTRACTS.md). Pengujian Linux mendukung kelanjutan pekerjaan build M5. Penerimaan lintas platform M4 masih terbuka. Rilis tetap di v2 mengikuti [rencana migrasi](WAILS_V3_IMPLEMENTATION_PLAN.md).

## Keputusan saat keluar

[Koordinator desktop](../../desktop_lifecycle.go) menghitung permintaan HTTP ke `/wails/runtime` dan pekerjaan yang berlanjut sesudah panggilan kembali. Saat pengguna menutup jendela, [pemeriksaan aktivitas](../../app_lifecycle.go) juga membaca task, chat aktif dan antrean. Jika permintaan baru masuk selama pemeriksaan, aplikasi meminta konfirmasi. Ini dapat mencakup permintaan baca singkat. Dialog pemilih dan konfirmasi keluar memakai satu penanda agar tidak bertumpuk.

Setelah Quit diterima, permintaan runtime baru mendapat HTTP 503. Pembersihan berjalan sekali di luar thread UI. Aplikasi membatalkan produsen dan I/O task sebelum menunggu penulis menyelesaikan pekerjaan. Setelah worker berhenti, aplikasi menutup layanan, membersihkan sesi privat dan menutup SQLite. Bila penantian melampaui 20 detik, proses melaporkan kegagalan dan keluar. Kunci workspace dipertahankan sampai proses keluar agar penulis yang masih aktif tidak kehilangan perlindungan. Peluncuran berikutnya menjalankan recovery.

[Pengelola task](../../internal/taskmgr/manager.go) menandai task yang terputus saat keluar paksa sebagai `failed` dengan alasan `interrupted`. [Playbook](../../playbooks_binding.go) memeriksa pembatalan sebelum langkah selanjutnya dan sebelum memanggil gateway. Pembatalan eksplisit dari pengguna tetap punya status sendiri.

## Bukti

| Kasus | Yang diuji | Batas |
|---|---|---|
| T09 · Jendela | Dua permintaan tutup saat dua chat aktif menghasilkan satu konfirmasi. Escape mempertahankan keduanya. Stop B hanya menghentikan B. A selesai dengan jawaban lengkap. Penutupan saat idle keluar normal. | GTK4 dan WebKitGTK 6.0 di Xvfb. Pilihan Quit paksa diuji di Go. |
| T09 · Pembersihan | [Tes aplikasi](../../desktop_lifecycle_test.go) menahan penulis SQLite, menguji deadline yang sudah lewat, dua pemanggil shutdown, pesan antre, purge dan pembukaan ulang. Playbook dua langkah lokal ditahan setelah langkah pertama. [Tes task](../../internal/taskmgr/lifecycle_test.go) menguji gate pending dan proses anak sintetis hingga `Wait` kembali. | Batas waktu diuji lewat deadline sintetis. Proses anak menjalankan biner tes sendiri. |
| T09 · Windows | [Tes host](../../desktop_host_test.go) mencakup pemulihan setelah tray hilang, Show/Hide dan rollback pengaturan login. Tray memakai ikon aplikasi. | Cross-build saja. Jalankan [checklist Windows](../DESKTOP-SHELL-WINDOWS.md) di Windows 10 dan 11. |
| T10 · File | Pemilih Attach file memiliki parent yang benar. Meminta tutup lalu menekan Escape mempertahankan jendela dan tidak membuat lampiran. Ekspor audit mengalir ke file sementara lalu mengganti tujuan. Tes memeriksa log sumber, alias hard link bila didukung, tujuan Unicode dan pembersihan file sementara. | Dialog folder, overwrite dan fokus setelah Cancel perlu diuji di tiap OS dengan window manager. |
| T10 · Webview | [Tes produksi](../../desktop_assets_test.go) memeriksa HTML tertanam, CSP dan nosniff. [Navigasi](../../frontend/src/lib/wails/navigation.ts) menangani klik utama, klik tengah dan drop. Adapter memvalidasi URL HTTP(S). Cut mempertahankan teks ketika clipboard menolak penulisan. Kamera, mikrofon, lokasi dan notifikasi web ditolak di opsi jendela. | Belum ada bukti seluruh navigasi programatik, popup, izin OS, clipboard native dan DevTools dibatasi pada setiap mesin webview. |
| T11 · Data | Workspace sementara v2 → v3 → v2 mempertahankan pesan lama dan jawaban v3. Setelah SIGKILL, v3 membersihkan sesi privat dan mengubah pesan antre menjadi interrupted tanpa Run baru. Pemeriksaan `quick_check` dan `foreign_key_check` lulus. | Pesan awal v2, sisa sesi privat dan antrean disisipkan sebagai fixture SQLite. Pesan A dan B diketik melalui Composer. Pengujian memakai biner lokal, belum mencakup installer. |
| T12 · Tampilan | Tema terang dan zoom 110% tetap ada saat upgrade dan rollback. Kedua kebijakan GPU diuji di X11 dengan rendering software. | GPU fisik, HiDPI, IME, fokus, scroll, pembaca layar dan matriks [V01–V05](../../DESIGN/WAILS_V3_DESIGN_SYSTEM.md) masih perlu pemeriksaan native. |

### Preferensi sidebar

Dalam HOME sementara yang sama, kedua biner bernama `agent1337`. Tutup sidebar v2, pilih tema terang, naikkan zoom satu tingkat, tutup aplikasi, lalu jalankan v3 dan kembali ke v2. SQLite tetap menyimpan tema dan skala. Profil WebKit v2 memakai `wails://wails` dan menyimpan `agent1337_sidebar_open=false`. Profil v3 memakai `wails://localhost` dan membuka sidebar pada peluncuran pertama. Saat kembali ke v2, sidebar tetap tertutup.

Sebelum rilis, tentukan apakah preferensi ini perlu dibawa melalui rilis persiapan v2. Jika diperlukan, simpan hanya boolean tersebut lewat pengaturan aplikasi dan impor sekali ketika v3 belum memiliki pilihan sendiri. Jangan menyalin profil atau menghapus penyimpanan webview pengguna.

## Mengulang pengujian Linux

Gunakan toolchain [M2](WAILS_V3_M2_NATIVE.md), biner [M1](WAILS_V3_M1_DESKTOP_ADAPTER.md), Python 3 dengan sqlite3, Xvfb, xdotool, xprop, dbus-daemon, cc dan header Xlib. Jalankan dari root proyek.

```sh
export WAILS_BIN_DIR="$PWD/build/bin/m4"
wails3 build
git diff --exit-code -- frontend/bindings
(cd build/bin/m1 && sha256sum -c SHA256SUMS)
python3 -B build/linux/smoke.py "$WAILS_BIN_DIR/agent1337"
python3 -B build/linux/recovery.py build/bin/m1/agent1337-linux-amd64 "$WAILS_BIN_DIR/agent1337"
go test -tags production . -run TestProductionDesktopServesEmbeddedIndexWithCSP
go test -race -tags webkit2_41 ./...
```

[Smoke](../../build/linux/smoke.py) memakai instalasi bersih dan kebijakan GPU Never. [Recovery](../../build/linux/recovery.py) memakai OnDemand dan [pesan penutupan X11](../../build/linux/close-window.c). Keduanya membuat HOME, bus sesi, tampilan dan workspace sementara. Provider berjalan di loopback tanpa kunci dan tool dinonaktifkan. Tidak ada isolasi jaringan tingkat OS. Koordinat klik memakai ukuran awal 1180 × 820, skala 1 dan label Inggris. Pemeriksaan preferensi di atas dilakukan terpisah.

SHA-256 biner v2 yang diuji adalah `ae74214fda427971a3373b4f3d7b173ba9785d544aa60e0e6e0f9922f70a2511`. Untuk v3 hasilnya `8526c6689a0cfc7ec188593b8dc55a4c0df936305d44da6c2e0d93d82521fff5`. Build Linux GTK3, cross-build Windows dan Darwin dengan `-tags purego` melengkapi uji GTK4. Windows dan macOS belum dijalankan.
