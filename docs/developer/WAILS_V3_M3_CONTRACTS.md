# M3 · Kontrak IPC dan pemulihan percakapan

**2 Januari 2027** · Kode `6e468e8` pada `integration/wails-v3`, setelah [M2](WAILS_V3_M2_NATIVE.md). Implementasi kontrak siap untuk pekerjaan desktop M4. Pertahankan rilis v2 sampai [penerimaan M6](WAILS_V3_IMPLEMENTATION_PLAN.md).

## Yang berubah

[Inventaris](WAILS_V3_CONTRACTS.md) mencatat 157 metode dan 29 nama event. Generator v3.2.0 menghasilkan satu service dengan 128 model dan tiga enum. Event aplikasi tetap diteruskan secara dinamis, sehingga generator melaporkan nol event. Pemeriksaan AST mencocokkan semua nama metode, dan TypeScript memeriksa jumlah serta tipe argumen setiap pemanggil terhadap fungsi hasil generator. Tiga field opsional memakai nilai nol sesuai tipe Go saat tidak diisi, yakni model provider, state finding dan waktu delta scope. Pemeriksaan statis ini tidak menjalankan semua metode yang punya efek samping.

[Runtime event](../../frontend/src/app/runtime/useRuntimeEvents.ts) memasang listener sebelum membaca snapshot. Penutupan formulir dan penyelesaian giliran yang terjadi selama pemuatan mendapat prioritas. ID yang sudah dijawab hilang dari daftar pending di Go. Pemulihan hanya berlaku selama proses backend yang sama hidup. Setelah proses baru dimulai, pemberitahuan pemulihan berasal dari ID task yang ditemukan saat startup.

[Chat store](../../frontend/src/stores/chatStore.ts) menolak awal giliran yang lebih lama dan menggabungkan event dari riwayat aktif dan stream memakai nomor urut. Batas backend tetap 384 event atau 512 KiB. Jika sebagian data tidak tertampung, pengguna melihat peringatan saat streaming. Setelah selesai, aplikasi memuat riwayat tersimpan. Stop pada pesan dari Composer mempertahankan Retry. Pembaruan ini tidak mengubah status pesan lama di SQLite.

## Cara menguji

Gunakan toolchain [M2](WAILS_V3_M2_NATIVE.md) dan pastikan `Xvfb`, `xdotool`, `dbus-daemon` dan Python 3 dengan sqlite3 tersedia di PATH. Jalankan dari root.

```sh
export WAILS_BIN_DIR="$PWD/build/bin/m3"
wails3 build
git diff --exit-code -- frontend/bindings
go version -m "$WAILS_BIN_DIR/agent1337"
python3 build/linux/smoke.py "$WAILS_BIN_DIR/agent1337"
go test -race -tags webkit2_41 ./...
(cd frontend && npm test)
```

[Uji Linux](../../build/linux/smoke.py) membuka WebKitGTK produksi di X11 virtual dengan HOME, bus sesi dan workspace sementara. Peluncuran pertama membuat DB. Penguji kemudian menyiapkan provider loopback tanpa kunci dan menonaktifkan tool dalam DB sementara. Pada peluncuran kedua, penguji mengetik dua pesan dari Composer dan menunggu dua koneksi aktif sebelum menekan Stop di B. Kedua Run, status pesan B dan integritas DB diperiksa melalui SQLite. SIGTERM mengakhiri proses melalui penanganan sinyal Wails. Jalur tombol X dan tray diuji tersendiri di M4.

Koordinat klik bergantung pada tata letak awal 1180 × 820, skala 1, tema awal dan rendering perangkat lunak. Kegagalan klik setelah perubahan tata letak perlu diperiksa di jendela. Semua pesan bersifat sintetis. Tidak ada isolasi jaringan tingkat OS. SHA-256 biner Linux yang diuji adalah `fb10b19db5d86075550352f5fc24ddc19dd069d217a95651af7e51e833393dbf`.

## Bukti per skenario

| Skenario | Bukti dan cakupan |
|---|---|
| T02 | Uji desktop membuktikan dua chat mandiri berjalan bersamaan. [Tes scheduler](../../internal/agent/scheduler_test.go) memakai proyek sama, berbeda dan tanpa proyek. [Tes navigasi](../../frontend/src/test/ParallelChatStore.test.ts) memeriksa isolasi saat berpindah. |
| T03 | Pada dua slot, C mendahului A2 saat A dilepas. Pada Smart Agent, tes menahan satu slot dan membuktikan urutan B1, C1, A2, A3 setelah membatalkan satu pesan. |
| T04 | Di desktop, Stop B menghasilkan Run canceled, pesan interrupted dan jenis stopped, sementara A tetap berjalan lalu selesai. Tes Go mengulang Retry lalu mengirim Stop dengan ID lama. Retry baru tetap selesai. |
| T05 | Tes Go memeriksa eviksi buffer. Tes store dan [handler](../../frontend/src/test/useRuntimeEvents.test.ts) mencakup event saat memuat snapshot, pesan terlambat, reset lintas chat dan peringatan replay parsial. |
| T06 | Tes Go dan React mencakup pertanyaan, formulir, penutupan selama snapshot dan pemulihan awal. [Koordinator keputusan](../../frontend/src/test/gateDecisionCoordinator.test.ts) menguji dua ID dan keputusan ganda. |
| T07 | Fixture Composer, loopback Go dan receipt saat dibuka ulang mencakup lampiran dan larangan mengirim ulang gambar lama. Tes antrean memblokir perubahan tujuan untuk kutipan yang sudah disetujui. |
| T08 | Tes provider dan rute ringkasan memakai fixture lokal. [Tes runtime](../../frontend/src/test/DesktopRuntime.test.ts) menjalankan binding dan dispatcher v3 dengan respons HTTP simulasi, termasuk error domain dan dua listener independen. |

## Hasil dan batas verifikasi

- Binding dev dan produksi identik. Metadata biner menunjukkan Wails v3.2.0. Pemeriksaan bundle JavaScript tidak menemukan referensi global v2 atau impor wailsjs. File v2 di repository tetap menjadi pembanding hingga M7.
- Build GTK4 produksi dan GTK3 lulus. Cross-build Windows tanpa CGO dan Darwin dengan `-tags purego` lulus. Perintah lama untuk Darwin tanpa tag tetap perlu disesuaikan di M5.
- Seluruh 30 paket Go yang memiliki tes lulus dengan race detector. Tes Smart Agent dan Stop saat Retry juga lulus lima pengulangan. Pemeriksaan gofmt, gooslint, vet, staticcheck, govulncheck, doccheck dan tes handler aset produksi dengan CSP lulus.
- Frontend lulus 972 tes dalam 107 file. Delapan suite terpilih juga lulus 63 tes di locale id_ID. Build dan audit npm lulus. Vite masih memberi peringatan ukuran chunk.
- Belum ada pengujian native Windows, macOS, Wayland atau pembaca layar. Belum seluruh variasi T02–T08 dijalankan lewat GUI. Ulangi reload saat streaming, approval dan formulir bersamaan, pemulihan setelah crash, dialog file, perbandingan dua tema, fokus dan latensi dengan baseline v2 pada matriks desktop M4–M6.
