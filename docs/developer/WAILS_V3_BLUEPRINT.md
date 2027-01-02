# Blueprint migrasi desktop Agent1337 ke Wails v3

**Status usulan teknis · 1 Januari 2027 · acuan `main` pada `b61766a`**

[Rencana implementasi dan pengujian](WAILS_V3_IMPLEMENTATION_PLAN.md) · [Inventaris kontrak](WAILS_V3_CONTRACTS.md) · [Panduan build yang berlaku](../BUILDING.md)

## Keputusan yang disarankan

Mulai persiapan sekarang. Pertahankan rilis v2 selama pembuktian v3. Pindahkan aplikasi desktop sebagai satu kesatuan setelah uji kompatibilitas dan pemulihan lulus. Pengguna tetap membuka **satu jendela React**, dengan riwayat, proyek, pengaturan, shortcut, dan perilaku percakapan yang sama. Sasaran pertama adalah menjalankan dua chat sungguhan melalui jembatan v3 dengan provider lokal sintetis, lalu menghentikan salah satunya dan membuka ulang yang lain tanpa kehilangan atau menggandakan pesan.

[PR #122](https://github.com/c0del1ar/Agent1337/pull/122) sudah masuk ke [`main` pada `b61766a`](https://github.com/c0del1ar/Agent1337/commit/b61766acd497b18602efa3c2de527db83a654f92). Acuan ini memuat scheduler chat paralel dan perbaikan pembatalan task. Mulai M0 di repo utama dengan branch tersendiri dari `main`. Jika kode berubah sebelum pengukuran, catat SHA yang diuji dan periksa ulang kontrak yang terdampak.

[Wails menyatakan desktop v3 stabil](https://v3.wails.io/migration/v2-to-v3/). [Kebijakan pemeliharaan v2](https://v3.wails.io/blog/monthly-update-december-2026/) menetapkan 26 April 2027 sebagai akhir periode perbaikan bug umum, dengan perawatan keamanan berlanjut. Pakai tanggal itu untuk evaluasi dukungan. Kesiapan rilis ditentukan oleh hasil uji.

### Batas perubahan

- Pertahankan Go, React 19, TypeScript, Zustand, Vite, data SQLite, nama aplikasi dan direktori pengguna. Seluruh komunikasi dengan provider, akses file, keputusan izin, audit, dan eksekusi tetap di Go.
- Pertahankan [scheduler](../../internal/agent/scheduler.go) dengan dua percakapan aktif pada mode normal, satu pada Smart Agent, dan satu giliran per percakapan. Pesan lain mengantre. Membuka proyek atau workspace lain tidak membuat runtime baru.
- Tunda pengaturan kapasitas di **Settings → Execution**, mode tanpa batas, multi-window, fitur tray baru untuk Linux/macOS, updater, FluidUI, mobile dan perubahan visual besar. Semuanya punya keputusan produk tersendiri.
- Tidak ada migrasi skema data, perubahan format kredensial, perubahan kebijakan retry/Continue, atau penggantian mesin browser pengguna dalam pekerjaan ini.

### Integrasi sistem desain

[Sistem desain desktop](../../DESIGN/WAILS_V3_DESIGN_SYSTEM.md) menerapkan Phantom Purple pada komponen React, navigasi tile, dialog native dan status pekerjaan. Adapter Wails menyediakan kemampuan platform dan meneruskan hasil interaksi. Tema, pola fokus dan kontrol bersama dikelola di lapisan tampilan. Perubahan versi framework tidak boleh memerlukan penulisan ulang komponen domain.

Gunakan satu alur pembuktian lintas lapisan. Saat A berjalan dan B menunggu keputusan, buka picker pada tile sempit, pilih lampiran melalui dialog native, lalu kembali ke A. Periksa bahwa identitas target tetap jelas, fokus dan draft pulih, B tetap menunggu keputusan, dan Stop hanya memengaruhi A. Ulangi pada kedua tema sebelum menerima perubahan.

## Kelayakan yang sudah diperiksa

Kandidat awal adalah [modul dan CLI Wails v3.2.0](https://github.com/wailsapp/wails/tree/v3.2.0/v3) pada revisi `4dadd11894d3` dan [@wailsio/runtime 3.2.0](https://www.npmjs.com/package/@wailsio/runtime/v/3.2.0). Pin ketiganya dan lockfile. Konfirmasi kembali advisory serta versi patch sebelum mengunci kandidat rilis. Gunakan Go 1.27 sesuai proyek dan Node 22 sesuai CI. Perubahan mayor frontend hanya jika dibutuhkan oleh hasil uji kompatibilitas.

Uji kecil di luar repo memakai Go 1.27.5 pada Linux amd64, satu service `Ping` dan satu webview. Hanya kompilasi. Belum ada eksekusi GUI, generator binding proyek, migrasi dependensi Agent1337 atau pengujian installer.

| Target contoh | Hasil kompilasi | Implikasi |
|---|---|---|
| Linux CGO, default GTK4 + WebKitGTK 6.0 | Lulus | Jalur distribusi utama yang diusulkan. Uji di Ubuntu 24.04 dan desktop nyata. |
| Linux CGO, `-tags gtk3`, GTK3 + WebKit2GTK 4.1 | Lulus di Arch | Uji kompatibilitas Ubuntu 22.04 secara terpisah. Jangan mengasumsikan dukungan jangka panjang. |
| Windows amd64, CGO mati | Lulus | Pertahankan cross-build dan uji native WebView2. |
| Darwin amd64, CGO mati, tanpa tag | Gagal di `internal/buildguard` | Perintah CI v2 saat ini tidak bisa dipakai begitu saja. |
| Darwin amd64, CGO mati, `-tags purego` | Lulus | Pemeriksaan kompilasi tambahan. Wajib uji build CGO native pada runner macOS untuk kandidat distribusi. |

Ada perbedaan antara [panduan Linux](https://v3.wails.io/guides/build/linux/) dan [source GTK3 v3.2.0](https://github.com/wailsapp/wails/blob/v3.2.0/v3/pkg/application/linux_cgo_gtk3.go). Panduan menyebut penghapusan jalur lama pada v3.1. Kode yang dipin masih menyediakannya. Pertahankan artefak v2 bagi pengguna lama sampai jalur GTK3 lulus penuh atau pemilik produk menyetujui perubahan minimum OS. Untuk Darwin, lihat [syarat CGO pada versi yang dipin](https://github.com/wailsapp/wails/blob/v3.2.0/v3/internal/buildguard/guard.go).

<details>
<summary>Cara mengulang uji kompilasi terisolasi</summary>

Di direktori kosong di luar repo, simpan contoh berikut sebagai `main.go`.

```go
package main

import "github.com/wailsapp/wails/v3/pkg/application"


type App struct{}

func (*App) Ping() string { return "pong" }

func main() {
	a := application.New(application.Options{Name: "Probe"})
	a.RegisterService(application.NewService(&App{}))
	a.Window.NewWithOptions(application.WebviewWindowOptions{Title: "Probe"})
	if err := a.Run(); err != nil {
		panic(err)
	}
}
```

Jalankan setiap perintah terpisah di Linux amd64 dengan kedua rangkaian pustaka GTK terpasang. Baris Darwin tanpa tag sengaja mereproduksi kegagalan CI lama. Perintah terakhir menguji alternatifnya.

```sh
go mod init example.com/desktop-probe
go mod edit -require=github.com/wailsapp/wails/v3@v3.2.0
CGO_ENABLED=1 go build -mod=mod -o linux-gtk4.bin .
CGO_ENABLED=1 go build -mod=mod -tags gtk3 -o linux-gtk3.bin .
GOOS=windows CGO_ENABLED=0 go build -mod=mod -o windows.exe .
GOOS=darwin CGO_ENABLED=0 go build -mod=mod -o darwin.bin .
GOOS=darwin CGO_ENABLED=0 go build -mod=mod -tags purego -o darwin-purego.bin .
```

</details>

## Arsitektur sasaran

```mermaid
flowchart TB
  UI["React dan Zustand"] --> F["lib/wails.ts dan modul domain"]
  F --> C["Adapter panggilan TypeScript"]
  C --> G["Binding v3 hasil generator"]
  G --> S["Service Go App"]
  S --> D["Runtime, scheduler, task manager dan penyimpanan"]
  D --> E["Sink event aplikasi"]
  E --> N["Kebijakan notifikasi desktop"]
  E --> W["Wails Event"]
  W --> L["Adapter event dan pemulihan state"]
  L --> UI
  S --> H["Antarmuka desktop internal"]
  H --> V["Jendela, dialog, browser OS dan tray"]
```

### 1. Pisahkan masa hidup aplikasi dari panggilan UI

Pada [M1](WAILS_V3_M1_DESKTOP_ADAPTER.md), [main.go](../../main.go) mengambil kunci workspace sebelum recovery dan bootstrap. [App](../../app.go) memiliki context aplikasi sendiri. Adapter desktop v2 menangani context Wails, event, dialog, tautan eksternal dan kontrol jendela. Hindari ekspor helper baru pada `*App`.

Pertahankan satu instance `*App` sebagai service pertama agar 156 metode dapat dibandingkan. Daftarkan melalui `app.RegisterService(application.NewService(bridge))` sebelum `Run`. Taruh koordinasi lifecycle di tipe internal tersendiri. Audit metode ekspor saat generator berjalan. Pemecahan service per domain bisa dilakukan kemudian tanpa merombak konsumennya.

| Umur objek | Pemilik | Akhir masa hidup |
|---|---|---|
| Workspace, SQLite, manager dan registry | Proses utama | Setelah semua penulis selesai dan sesi privat dibersihkan |
| Context layanan dan watcher | Koordinator lifecycle | Saat shutdown disetujui |
| Panggilan UI tunggal | Adapter panggilan | Selesai, gagal, atau dibatalkan secara eksplisit |
| Giliran aktif dan antrean | Runtime per percakapan | Terminal, Stop yang cocok, penghapusan atau shutdown |
| Listener, tampilan, batch stream | Sesi frontend | Cleanup hook atau reload, tanpa membatalkan Run |
| Dialog dan fokus | Jendela utama | Hasil, Cancel, atau penutupan terkendali |

Pembatalan promise atau unmount setelah `ChatSubmit` diterima tidak membatalkan pekerjaan. Bila balasan IPC hilang, cocokkan ID pengajuan di riwayat sebelum mencoba ulang dengan ID yang sama. Hanya aksi Stop/Cancel yang sesuai identitas boleh membatalkan eksekusi.

### 2. Startup dan satu pemilik workspace

1. Resolve lokasi dari `AGENT1337_WORKSPACE` atau `~/Agent1337`. Baca flag `--autostart`. Buat `application.New` dengan aset, kebijakan keluar dan `SingleInstance` sebelum operasi pemulihan. Pertahankan identitas `Agent1337.Desktop` setelah pengujian lintas OS. Jika instans kedua datang lebih awal, simpan satu permintaan fokus sampai jendela siap.
2. Lindungi kepemilikan workspace sampai DB benar-benar ditutup. Gunakan kunci OS per root kanonis yang dilepas saat proses mati. Terapkan juga di jalur v2 yang dipakai untuk rollback. Bila sedang dipakai, jangan menjalankan recovery. Perlihatkan petunjuk menunggu atau membuka jendela yang sudah ada. Jangan mengandalkan keberadaan file kosong. Untuk biner v2 lama tanpa kunci bersama, syarat upgrade adalah aplikasi lama sudah keluar sepenuhnya.
3. Bangun dependensi sekali. Pertahankan urutan recovery task → worker → Run, pembersihan sesi privat, rekonsiliasi proyek terkelola dan penyiapan skill sebelum pembacaan UI. Pertahankan toleransi startup saat server MCP tidak tersedia. Kegagalan DB membatalkan startup dan melepas sumber daya yang sudah dibuat.
4. Pasang sink, resolver workspace, handler OAuth dan callback sebelum produsen aktif. Jalankan worker/watcher sekali. Buat jendela utama 1180 × 820, minimum 520 × 580, menu konteks bawaan nonaktif, dengan kebijakan GPU yang menghormati `AGENT1337_SOFTWARE_RENDER`. Start hidden hanya bila cara membuka kembali tersedia.
5. Frontend memasang listener, lalu mengambil snapshot. Event awal seperti `workspace:recovered` dan aktivasi toast harus bisa diambil setelah UI siap. Gunakan daftar terbatas dengan ID dan pengakuan penerimaan, atau rekonstruksi dari state yang sudah ada. Jangan menahan seluruh stream sambil menunggu jendela.

Alasan kunci tambahan penting. Di [source aplikasi v3.2.0](https://github.com/wailsapp/wails/blob/v3.2.0/v3/pkg/application/application.go), Linux dapat berjalan tanpa kunci Wails bila session bus tidak tersedia. Saat cleanup, framework membatalkan context dan melepas kunci instance sebelum hook shutdown selesai. Uji dua proses yang tumpang tindih tepat selama penutupan. Lihat juga [single instance](https://v3.wails.io/guides/single-instance/).

### 3. Kontrak panggilan dan event

- Pertahankan [fasad frontend](../../frontend/src/lib/wails.ts). Ganti akses `window.go.main.App` di [transport.ts](../../frontend/src/lib/wails/transport.ts) dengan pemetaan statis ke fungsi hasil generator, diketik berdasarkan nama dan parameter. Jangan membuat global v2 tiruan. Uji perbedaan `null`, array kosong, field opsional, embedding Go, waktu, `json.RawMessage`, integer besar dan error. Pertahankan klasifikasi provider, penyamaran dan pesan domain.
- Pilih mode desktop atau pratinjau browser secara eksplisit saat bootstrap. Dalam desktop yang gagal menghubungi Go, tampilkan kegagalan dan tindakan coba lagi. Jangan masuk ke fallback `localStorage` yang dapat memberi kesan pengaturan berhasil disimpan. Pertahankan browser dev dan Vitest tanpa memuat runtime desktop secara paksa.
- Gunakan satu payload per `app.Event.Emit(name, payload)`. [events.ts](../../frontend/src/lib/wails/events.ts) mengadaptasi `Events.On(name, event => receive(event.data))` dan mengembalikan fungsi unsubscribe spesifik milik listener. Hindari pemanggilan `Off(name)` saat sebuah komponen dilepas. [API event](https://v3.wails.io/reference/events/) dan [implementasi Emit](https://github.com/wailsapp/wails/blob/v3.2.0/v3/pkg/application/event_manager.go) menjelaskan kedua kontrak.
- Satukan jalur sink task, run, chat, playbook, program dan desktop. Publikasi ke UI tidak boleh menunggu thread UI sambil memegang kunci scheduler atau task. Pisahkan efek notifikasi OS agar satu event menghasilkan maksimal satu notifikasi sesuai preferensi. Event terminal tidak boleh diikuti regresi ke status nonterminal.
- Gunakan [batcher dan hidrasi](../../frontend/src/app/runtime/useRuntimeEvents.ts) yang ada. Gabungkan `ConversationGet.activeTurn.playback` dengan event masuk berdasarkan identitas percakapan, Run/pesan dan `sequence` jika tersedia. [Playback](../../internal/agent/live_chat.go) menyimpan paling banyak 384 event atau 512 KiB per giliran. Bila bagian awal terpotong, tandai keterbatasan itu dan sinkronkan ke riwayat terminal. Jangan menyimpulkan semua event memiliki nomor urut. Pertanyaan, approval, antrean dan elicitation memerlukan snapshot tersendiri bila event awal terlewat.
- Flush delta sebelum tool, context, retry, pertanyaan, elicitation dan done. Saat reset, buang fragmen lama khusus percakapan itu. Uji event terlambat, ganda, tertukar dan event bersamaan dengan snapshot. Bila transport v3 mengubah urutan, serialkan per aliran dan uji ulang. Hindari serialisasi seluruh percakapan lewat satu antrean blocking.

### 4. Penutupan dan pengalaman desktop

Sejak M1 [beforeClose](../../app_lifecycle.go) menghitung task nonterminal, giliran chat aktif serta pesan antre. Uji perilaku ini kembali melalui hook native v3.

| Kondisi | Hasil yang harus terlihat |
|---|---|
| Tutup tanpa pekerjaan aktif | Keluar seperti v2. |
| Tombol X, ada pekerjaan dan Close to tray aktif di Windows | Sembunyikan jendela, pekerjaan tetap berjalan. |
| Quit dari tray atau menu dengan pekerjaan aktif | Satu dialog. Cancel mempertahankan pekerjaan. Keep running hanya bila tray berfungsi. Quit anyway memulai shutdown. |
| Tidak ada tray atau inisialisasi tray gagal | Jendela tetap dapat diakses. Sediakan Cancel dan Quit, tanpa opsi menyembunyikan ke tray. |
| Gagal membaca aktivitas atau membuka dialog | Batalkan penutupan interaktif dan beri tahu pengguna. |
| Klik berulang atau dua sumber Quit | Maksimal satu keputusan dan satu pembersihan. |
| OS memaksa keluar atau proses crash | Simpan sebisanya. Recovery berikutnya menandai pekerjaan terputus dan membersihkan sesi privat, tanpa pengiriman ulang otomatis. |

Gabungkan [hook WindowClosing](https://v3.wails.io/features/windows/basics/) dan jalur quit aplikasi di satu koordinator. Batalkan penutupan selama keputusan tertunda. Saat pengguna menyetujui, cegah dialog berulang dan tutup penerimaan baru secara atomik. Lakukan penantian berat di luar thread UI. Pisahkan hide dari quit.

Urutan cleanup yang harus dibuktikan melalui tes adalah menutup penerimaan → membatalkan giliran, menghentikan watcher dan produsen lain → menunggu worker, task dan playbook dengan dependensi yang masih dibutuhkan → menutup MCP, browser dan proxy → purge sesi privat → tutup DB → lepas kunci. Gunakan `StopInterrupted` pada jalur paksa. Pastikan pembatalan I/O yang diperlukan untuk melepas worker terjadi sebelum menunggunya. Gunakan context cleanup mandiri berbatas waktu. Bila timeout, jangan menutup DB di bawah penulis aktif. Catat kegagalan tanpa konten percakapan dan andalkan recovery saat restart.

### 5. Keamanan dan data pengguna

| Permukaan | Ketentuan dan bukti |
|---|---|
| Aset produksi | Pertahankan `//go:embed all:frontend/dist`, `production`, [CSP](../../csp_production.go) dan `nosniff`. Uji respons HTML final, font lokal, aset lazy, runtime dan IPC di webview sesungguhnya. Tidak ada skrip remote, wildcard, atau pelemahan CSP untuk mengatasi layar kosong. |
| Mode pengembangan | [Middleware dev](../../csp_dev.go) terpisah. Batasi Vite ke loopback, port eksplisit, HMR hanya dev. Jangan memaketkan dev server atau membuka akses binding dari origin remote. |
| Navigasi dan izin | Pertahankan jalur [MarkdownBody](../../frontend/src/components/MarkdownBody.tsx) melalui adapter. URL HTTP(S) yang valid dibuka di browser sistem. Pertahankan validasi OAuth dan preview lokal terotorisasi. Tolak navigasi asing dalam webview yang memiliki binding. Tetapkan [izin webview](https://v3.wails.io/features/windows/options/) minimal secara eksplisit. |
| Dialog file dan ekspor | Pertahankan filter, pilihan direktori, nama default, konfirmasi overwrite dan semantik Cancel per metode. Cancel tidak membuat file atau mengirim data. Uji Unicode, spasi, path Windows, symlink dan kepemilikan preview per percakapan. |
| Penyimpanan | Pertahankan root, app.db beserta WAL, audit, Results, Attachments, Projects, .skills dan browser-profile. Bandingkan preferensi SQLite dengan preferensi webview seperti zoom dan sidebar. Perubahan origin dapat mereset localStorage. Bila perlu, pindahkan hanya preferensi UI yang diizinkan lewat rilis persiapan v2. |
| Privasi | Uji key masking, data lampiran yang disetujui, tujuan provider, sesi privat, recovery dan log. Gunakan data sintetis. Jangan salin kredensial, profile browser atau payload percakapan ke artefak CI. |
| Windows | Pertahankan [kebijakan desktop](../../internal/desktop/shell.go), toast, klik task, fokus, Run key dan `--autostart`. Uji satu pemilik tray. Evaluasi tray v3 jika loop `systray` lama berbenturan. Jangan mengaktifkan fitur Windows otomatis di platform lain. |

## Rilis dan pemulihan

Gunakan build v2 yang sudah lulus sebagai pembanding tetap. Kandidat v3 dibuat dari SHA terpisah, memakai workspace uji tersendiri sampai tes upgrade. Gunakan satu distribusi untuk satu versi framework. Pastikan ID bundle, jalur instalasi, shortcut, ikon, registry, nama artefak dan perilaku uninstall tetap kompatibel. Verifikasi arsitektur macOS dengan isi biner sebelum memakai nama universal.

Tahan publikasi bila ada perbedaan data, regresi keamanan, duplikasi eksekusi, stream silang, kebuntuan exit, kegagalan instalasi atau jalur kembali ke v2 belum dibuktikan. [Rencana implementasi](WAILS_V3_IMPLEMENTATION_PLAN.md) menentukan urutan PR, tes negatif, pembuktian native dan prosedur rollback.
