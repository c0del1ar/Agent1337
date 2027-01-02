# M2 · Satu alur desktop pada Wails v3

**Keputusan 2 Januari 2027** · Lanjutkan M3 pada `integration/wails-v3`. Kode M2 ada di `9b2f7ef`, berbasis [M1](WAILS_V3_M1_DESKTOP_ADAPTER.md) pada `2589ab7`. Pertahankan jalur rilis v2 sampai syarat [M6](WAILS_V3_IMPLEMENTATION_PLAN.md) terpenuhi.

## Menyiapkan build

Gunakan Go 1.27 dan Wails v3.2.0. CLI, go.mod dan runtime npm menggunakan versi yang sama. Pembanding dibuat dengan `wails3 init -n ref -t react -skipgomodtidy` di direktori sementara. Ikon, plist, installer dan script rilis v2 tetap di tempatnya. Wake tidak diaktifkan.

```sh
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
export PATH="$(go env GOPATH)/bin:$PATH"
wails3 doctor
export WAILS_BIN_DIR=build/bin/m2
wails3 build
git status --short -- frontend/bindings
```

[Taskfile utama](../../Taskfile.yml) memilih Linux, Windows atau Darwin. [Task bersama](../../build/Taskfile.yml) memeriksa versi CLI, menjalankan `npm ci` saat diperlukan, menyiapkan index sementara bila belum ada, menghasilkan interface TypeScript, memeriksa kedua tsconfig, membangun React lalu mengompilasi aplikasi. Tag `production` berlaku untuk generator dan biner produksi. Tanpa override, nama keluaran adalah `build/bin/agent1337` atau `build/bin/agent1337.exe`. Gunakan direktori terpisah selama migrasi.

Untuk pengembangan jalankan `wails3 dev` dengan workspace sintetis. [Konfigurasi dev](../../build/config.yml) menyiapkan biner, memulai Vite di loopback dan meluncurkan aplikasi. Port standar 9245. Jalankan dev dan produksi bergantian karena keduanya menulis ke direktori generator dan dist yang sama.

## Bukti Linux

Pengujian memakai aplikasi GTK 4.24.2 dan WebKitGTK 2.54.6 pada X11 virtual dengan bus sesi privat, HOME dan `AGENT1337_WORKSPACE` sementara, tema gelap, ukuran 1180 × 820 dan `AGENT1337_SOFTWARE_RENDER=1`. Tidak ada akun atau data pengguna. Peluncuran awal memakai profil kosong tanpa provider. Jaringan host tidak dinonaktifkan secara global.

| Uji | Hasil |
|---|---|
| Bootstrap | Pembukaan pertama menampilkan React dan SQLite siap. Tes dengan direktori menggantikan app.db memastikan kunci dilepas saat inisialisasi gagal. |
| Instance kedua | Proses kedua selesai tanpa membuka DB kedua. Proses pertama tetap memegang kunci. Kunci tersedia lagi setelah keluar dan `PRAGMA quick_check` mengembalikan `ok`. |
| Dialog | Pemilih berkas produksi mendaftarkan agenda.txt dari direktori sementara. Cancel pada dialog dev menutupnya. Cancel pada konfirmasi keluar saat A aktif membiarkan A berjalan. |
| Jalur chat | Jalankan langkah di bawah melalui `wails3 dev` dan biner produksi. Kedua run berstatus `executing` sebelum Stop. Sesudah Stop B, B menjadi `canceled` sementara A tetap `executing`. A kemudian menjadi `completed`. |
| Buka ulang | Jawaban lengkap A muncul saat percakapan dibuka lagi di dev dan setelah proses produksi dimulai ulang dengan provider loopback dimatikan. |
| Aset | `go test -tags production . -run TestProductionDesktopServesEmbeddedIndexWithCSP` membaca index tertanam melalui handler dan middleware aplikasi serta memeriksa CSP dan nosniff. Pemeriksaan header di dalam setiap webview masih di M4. |

Untuk mengulang, pilih provider OpenAI-compatible loopback dengan respons SSE sintetis yang bisa ditahan hingga dilepaskan oleh penguji. Gunakan model demo, tanpa kredensial. Tetapkan daftar tool yang dilarang ke pola `.*` dan pastikan dua permintaan utama tidak membawa tool.

1. Buat chat A berisi `meeting A`. Kirim beberapa fragmen teks, tahan akhir stream dan periksa teks parsial yang tampil.
2. Buat chat B berisi `meeting B` melalui New chat. Kirim fragmen berbeda. Pastikan kedua koneksi aktif dan kedua run berbeda.
3. Tekan Stop di B. Periksa bahwa hanya koneksi B terputus. Akhiri A dengan teks `Agenda saved for A.`, alasan `stop` dan penanda akhir SSE.
4. Buka kembali A, lalu tutup dan jalankan ulang aplikasi dengan workspace yang sama. Cocokkan jawaban dengan riwayat dan status run di SQLite.

Alur ini memakai [adapter desktop](../../desktop_wails_v3.go), [runtime frontend](../../frontend/src/lib/wails/native.ts) dan binding hasil generator. Startup memuat pengaturan dan antrean. Composer serta riwayat memakai ConversationCreate, ChatSubmit, ChatStopRun dan ConversationGet. Event turn, delta dan done diteruskan melalui `event.data`. Pengamatan UI dan SQLite melengkapi [tes kontrak](../../frontend/src/test/DesktopContract.test.ts). Uji IPC otomatis yang menghitung tiap panggilan masih di M3.

Biner Linux dari working tree kode M2 memiliki SHA-256 `898e95a6a23f0cccef01dfb8dccf26deb341b34d9ca1b7d94315bc8ba8ff9a63`. Biner dan tiga tangkapan layar lokal disimpan di `build/bin/m2` di luar Git. Periksa dengan `(cd build/bin/m2 && sha256sum -c SHA256SUMS)`.

## Pemeriksaan dan batas bukti

- Hasil generator dev dan produksi identik pada 30 file, satu service, 156 metode dan 124 model. Nama event masih dikelola oleh aplikasi. Pertahankan format asli generator termasuk spasi pada baris komentar kosong. Git membatasi pengecualian whitespace ke TypeScript hasil generator.
- Build Linux GTK4 dan GTK3, cross-build Windows tanpa CGO serta Darwin dengan `CGO_ENABLED=0` dan `-tags purego` lulus. Perintah Darwin tanpa tag di CI v2 gagal pada buildguard Wails v3. M5 harus menambahkan build CGO native macOS beserta pemeriksaan cross-build yang sesuai. Windows dan macOS belum dijalankan.
- `npm test` lulus 963 tes pada 106 file. Build dan audit npm lulus. Vite memperingatkan chunk App di atas 500 kB serta impor MarkdownBody yang bercampur statis dan dinamis.
- gofmt, gooslint, vet, staticcheck dan govulncheck lulus. Tes Go dengan detektor race lulus untuk paket utama, internal/desktop dan internal/agent. Pengujian ini belum mencakup seluruh matriks CI rilis.

## Temuan untuk M3

- Setelah Stop, sidebar sempat menampilkan `Failed` dan pesan pengguna menampilkan `Turn failed` meskipun status run `canceled` dan panel pemulihan menampilkan `Turn Stopped`. Uji pembeda kegagalan provider dan interupsi pengguna.
- Startup berlangsung sebelum `WindowRuntimeReady`. Event awal seperti `workspace:recovered` dapat hilang sebelum React memasang listener. Sediakan pembacaan ulang status dan uji urutan startup serta reload.
- Bandingkan tema terang, fokus setelah dialog, skala teks dan latensi streaming dengan [pembanding v2](WAILS_V3_M0_BASELINE.md). Pengujian Linux ini belum mencakup Wayland atau pembaca layar native.
