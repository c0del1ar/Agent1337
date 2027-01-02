# Rencana implementasi Wails v3 untuk Agent1337

**Status per 2 Januari 2027** · Implementasi build dan distribusi M5 di `integration/wails-v3` mencapai `cb1acc2`. Pengujian workflow tanpa publikasi, penerimaan native lintas platform dan keputusan preferensi sidebar masih terbuka. Rilis tetap memakai v2 sampai penerimaan M6. Acuan terakhir M1 di `prep/wails-v3-baseline` adalah `2589ab7`.

[Blueprint](WAILS_V3_BLUEPRINT.md) · [Inventaris metode dan event](WAILS_V3_CONTRACTS.md) · [Hasil M0](WAILS_V3_M0_BASELINE.md) · [Hasil M1](WAILS_V3_M1_DESKTOP_ADAPTER.md) · [Hasil M2](WAILS_V3_M2_NATIVE.md) · [Hasil M3](WAILS_V3_M3_CONTRACTS.md) · [Hasil M4](WAILS_V3_M4_DESKTOP.md) · [Hasil M5](WAILS_V3_M5_PACKAGING.md) · [Aturan CI](../../AGENTS.md)

## Kriteria desain lintas tahap

Setiap tahap memakai [sistem desain desktop dan skenario V01–V05](../../DESIGN/WAILS_V3_DESIGN_SYSTEM.md). Sertakan bukti perubahan visual dan interaksi bersama hasil backend pada SHA yang sama. Jika suatu tahap hanya mengubah transport, buktikan alur yang dilalui pengguna tetap setara.

- [ ] M0 merekam acuan tampilan, ukuran tile, tema, skala teks dan navigasi keyboard.
- [x] M1 menetapkan pemilik style dan komponen serta menyiapkan katalog fixture khusus pengujian.
- [ ] M2–M3 menguji tema awal, input, fokus, status dan pemulihan stream melalui IPC desktop.
- [ ] M4–M6 menjalankan V01–V05 dan T01–T12. Tinjau perbedaan lintas OS, DPI, webview dan teknologi bantu sebelum menerima baseline baru.
- [ ] M7 memeriksa konsumen terakhir sebelum menghapus token atau style kompatibilitas. Perluasan komponen wajib menambah contoh dan tes perilaku.

## Cara memulai

Mulai dari **M0**. Tahap pertama menghasilkan pembanding v2, tes kontrak dan bukti kelayakan yang dapat diulang. Jangan mengganti dependensi aplikasi pada tahap itu. Gunakan repository utama dan satu branch aktif untuk tiap PR. Simpan fixture serta artefak sementara di luar workspace pengguna.

| Tahap | Prasyarat | Hasil yang diserahkan | Lokasi integrasi |
|---|---|---|---|
| M0 | `main` pada `b61766a` | Kontrak, angka pembanding dan fixture | PR ke main, masih v2 |
| M1 | M0 | Adapter desktop dan lifecycle yang dapat diuji | PR ke main, masih v2 |
| M2 | M0, M1 | Uji satu alur lengkap v3, keputusan lanjut atau tunda | Branch integrasi v3 |
| M3 | M2 lulus | Seluruh binding, event dan pemulihan chat | Branch integrasi v3 |
| M4 | M3 | Dialog, tray, shutdown, keamanan dan data | Branch integrasi v3 |
| M5 | M2 untuk mulai, M4 untuk lulus | CI, paket native dan uji upgrade | Branch integrasi v3 |
| M6 | M3–M5 lulus | Kandidat rilis, review dan perpindahan ke v3 | Satu PR integrasi ke main |
| M7 | M6, masa observasi selesai | Pembersihan dan evaluasi fitur berikutnya | PR terpisah |

M2–M5 dapat direview sebagai commit terpisah pada satu branch. Bila dipecah menjadi PR bertingkat, targetkan branch integrasi. Sejak M5, konfigurasi CI di branch ini mencakup push dan PR ke main maupun branch integrasi. Jalankan workflow rilis manual pada SHA yang sama dengan CI. Jangan terbitkan tag `v*` untuk eksperimen karena [workflow rilis](../../.github/workflows/release.yml) otomatis memublikasikan aset.

## M0 · Kunci pembanding v2

- [x] Verifikasi [merge PR #122](https://github.com/c0del1ar/Agent1337/pull/122) pada `b61766acd497b18602efa3c2de527db83a654f92`. Isi commit identik dengan acuan inventaris sebelum merge.
- [x] [CI untuk SHA hasil merge](https://github.com/c0del1ar/Agent1337/actions/runs/53145935017) lulus pada 1 Januari 2027 untuk Lint & Security, frontend, backend Ubuntu dan backend Windows. Catat peringatan runtime Node 20 pada GitHub Actions untuk peninjauan M5.
- [x] Periksa ulang inventaris 156 metode, 155 pemanggil unik berdasarkan nama metode dan 29 nama event. Tujuh suite frontend terkait desain dan interaksi lulus lokal dengan 63 tes pada kode v2.
- [x] Catat kondisi awal dengan gate [AGENTS.md](../../AGENTS.md) dan simpan hasil lokal. Uji kontrak, desain dan interaksi terpilih juga lulus pada locale id_ID.
- [x] Tambahkan pembanding otomatis berdasarkan [inventaris](WAILS_V3_CONTRACTS.md). Uji perubahan urutan argumen, nama metode, field JSON dan bentuk event untuk memastikan pembanding mendeteksi perubahan.
- [x] Siapkan dan buka biner v2 Linux dengan salinan workspace sintetis. Rekam hash biner, WebKitGTK dan toolchain. Pengecekan SQLite serta pembukaan ulang dengan skema dan tema yang sama lulus.
- [x] Rekam baseline parsial pada Linux. Bukti mencakup peralihan tema, ukuran jendela, beberapa shortcut, dua chat melalui provider loopback, Stop dan pengukuran peluncuran awal.
- [ ] Lengkapi bukti T01–T12 yang belum tercakup. Catat hasil startup sampai Composer siap, latensi token pertama dan Stop serta penggunaan memori saat dua stream aktif untuk perbandingan v2/v3.
- [ ] Bekukan paket distribusi v2 berikut identitas bundle, installer, shortcut, arsitektur dan hash pada platform target. Uji v3 → v2 dengan paket tersebut pada M5–M6.

**Lulus** bila ada SHA acuan, paket dan skenario uji yang dapat diulang, beserta daftar selisih yang diketahui. Jika kontrak berubah saat main bergerak, perbarui acuan terlebih dahulu. Tidak ada perubahan runtime untuk di-rollback.

## M1 · Pisahkan ketergantungan desktop di v2

[Implementasi, katalog dan bukti Linux](WAILS_V3_M1_DESKTOP_ADAPTER.md). Pemeriksaan paket pemulihan dan platform native lain masih terbuka.

**Go**

- [x] Ekstrak konstruksi dependensi dari [main.go](../../main.go) menjadi bootstrap yang dapat mengembalikan error dan cleanup. Uji kegagalan di tengah proses. Jaga urutan registrasi, recovery dan start watcher. Hindari inisialisasi ganda dari konstruktor dan hook.
- [x] Tambahkan dependensi internal pada [Deps](../../app.go) untuk event, dialog, jendela, browser OS dan status desktop. Pindahkan ketergantungan v2 ke implementasi adapter. Pertahankan context aplikasi untuk operasi Go. Hapus pengecekan string `ctx.Value("events")` dari kode domain.
- [x] Alihkan emisi langsung pada app, lifecycle, chat, playbooks dan desktop ke adapter, termasuk callback runstate. Uji sink headless, notifikasi sekali, dan sink yang dipanggil saat shutdown.
- [x] Pisahkan kebijakan penutupan dan penentuan aktivitas dari panggilan native. Tambahkan perlindungan satu penulis workspace pada build pembanding v2. Uji dua proses, alias path, crash dan pelepasan kunci setelah DB ditutup.

**Frontend**

- [x] Pertahankan ekspor [lib/wails.ts](../../frontend/src/lib/wails.ts). Jadikan pemanggilan, ketersediaan backend, langganan event dan pembukaan URL sebagai adapter yang dapat diganti. Pindahkan akses langsung [MarkdownBody](../../frontend/src/components/MarkdownBody.tsx).
- [x] Perbaiki cleanup per pelanggan dengan disposer individual atau multiplexing di v2. Pasang dua pelanggan `programs:delta`, lepas satu, pastikan yang lain tetap menerima tepat satu callback. Ulangi setelah remount React StrictMode.
- [x] Jalankan tes yang menyentuh `window.go` asli di v2, khususnya [ComposerSubmission](../../frontend/src/test/ComposerSubmission.test.tsx) dan [MCPPanelPresets](../../frontend/src/test/MCPPanelPresets.test.tsx). Tambahkan uji desktop tidak siap dan browser dev tanpa backend.

**Pemulihan**

- [x] Pisahkan perubahan perilaku dialog untuk chat aktif pada commit `5c10c61`. Simpan biner pembanding Linux beserta checksum.
- [ ] Bekukan paket distribusi v2 terakhir per platform untuk rollback.

**Lulus** bila v2 tetap bisa dibangun, semua tes pembanding lulus, dan tidak ada ketergantungan Wails di logika scheduler, provider atau penyimpanan. Bekukan paket v2 terakhir sesudah M1 sebagai jalur pemulihan. Revert commit adapter secara individual bila ada regresi.

## M2 · Buktikan satu alur lengkap di v3

- [x] Gunakan [CLI Wails](https://v3.wails.io/guides/cli/) yang dipin sesuai modul. Buat referensi React TypeScript di direktori temporer. Bandingkan konfigurasi, lalu salin hanya bagian yang dibutuhkan. Hindari menjalankan generator template di atas sumber proyek atau menimpa ikon, plist dan installer.
- [x] Gunakan `Taskfile.yml`, `build/config.yml`, `build/Taskfile.yml` dan task per platform sesuai [template default v3.2.0](https://github.com/wailsapp/wails/blob/v3.2.0/v3/internal/commands/init_manifest_test.go). Jangan aktifkan eksperimen Wake. Pertahankan nama `agent1337`, asset root, metadata, output yang diharapkan release script dan build tag `production`.
- [x] Ubah `go.mod` dan `go.sum` pada branch integrasi. Gunakan `application.New`, single instance lebih awal, `AssetFileServerFS` plus middleware, satu service `*App`, satu webview utama dan satu pemilik cleanup. Uji init gagal, launch kedua dan tampilan awal tanpa koneksi internet.
- [x] Pin `@wailsio/runtime` pada package.json dan lockfile. Integrasikan [plugin Vite](https://github.com/wailsapp/wails/blob/v3.2.0/v3/internal/templates/react/frontend/vite.config.ts) dengan port loopback, tanpa membuang manualChunks atau konfigurasi Vitest. Verifikasi resolusi ESM pada kedua tsconfig. Gunakan mode bundler bila subpath plugin tidak ter-resolve.
- [x] Hasilkan TypeScript interface hanya di `frontend/bindings/`. Jaga folder ini khusus generator karena opsi clean menghapus isi lama. Commit hasil yang deterministik, periksa file berubah dan untracked setelah regenerasi. Jangan edit kode generated dengan tangan.
- [x] Hubungkan SettingsGet, ConversationCreate, ChatSubmit, ConversationGet, ChatQueueList, ChatStopRun, satu dialog file dan event turn/stream/done. Jalankan A dan B bersamaan lewat backend asli dengan provider loopback. Stop B, reload A, periksa hasil tersimpan. Ulangi pada paket produksi dengan CSP aktif.

Urutan build aktual dan bukti ada di [hasil M2](WAILS_V3_M2_NATIVE.md). `go:embed` perlu target yang sudah ada saat analisis Go awal. Buat placeholder hanya bila dist belum tersedia. Hasil akhir harus memakai aset React asli.

```sh
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
wails3 doctor
mkdir -p frontend/dist
test -f frontend/dist/index.html || printf '<!doctype html><title>placeholder</title>' > frontend/dist/index.html
WAILS_BIN_DIR=build/bin/m2 wails3 build
```

Jalankan `wails3 dev` terpisah untuk pengujian interaktif. Jika Taskfile juga mengelola instalasi, generator dan build, tetapkan satu urutan eksplisit agar rilis tidak menimpa dist yang sudah diuji. Gunakan flag generator yang sama dengan build untuk metode bersyarat. Bandingkan kontrak dev dan production.

**Keputusan lanjut** hanya bila webview v3 menampilkan aplikasi, call dan event tiba, CSP tetap berlaku, dua chat terisolasi, satu instance memiliki DB dan bukti kompilasi untuk setiap OS tersedia. Jika gagal, tahan branch integrasi dan tetap rilis dari v2. Jangan menonaktifkan CSP atau menurunkan minimum pengujian sebagai jalan pintas.

## M3 · Migrasikan seluruh kontrak

[Bukti M3](WAILS_V3_M3_CONTRACTS.md) memisahkan tes kontrak, uji aplikasi Linux dan skenario native yang belum dijalankan. Centang menandai pekerjaan implementasi pada branch integrasi.

- [x] Uji ulang temuan [M2](WAILS_V3_M2_NATIVE.md) pada status Stop dan event pemulihan sebelum webview siap. Bedakan Stop yang disengaja dari kegagalan provider di sidebar serta pesan pengguna.
- [x] Pindahkan seluruh modul di [inventaris](WAILS_V3_CONTRACTS.md) ke pemetaan binding hasil generator. Gunakan fungsi hasil generator secara langsung atau peta statis bertipe. Tambahkan pemeriksaan parameter di tempat pemanggilan. Hilangkan pencarian fungsi global dengan string bebas.
- [x] Urutkan review mulai dari chat, antrean, workspace, lampiran dan preview. Lanjutkan ke task, Run, desktop dan settings, kemudian provider, MCP, playbook, skills dan modul lain sampai seluruh tabel tercakup.
- [x] Normalisasi error di satu tempat tanpa kehilangan kode domain. Uji respons kosong, error Go, error transport, hasil terlambat setelah pindah chat, dan perubahan tujuan provider saat lampiran menunggu. Jangan menampilkan stack atau credential.
- [x] Adaptasi event v3 ke payload domain. Pertahankan urutan flush, drop saat reset per percakapan, dan deduplikasi playback dengan event live. Sediakan cara mengambil kembali state interaktif yang terlewat ketika frontend belum siap. Catat setiap API tambahan dalam inventaris.
- [x] Perbarui tes yang sebelumnya memalsukan global v2. Intersep panggilan di sisi runtime yang benar-benar dipakai binding generated. Pertahankan tes lintas Composer → input Go → loopback → receipt setelah reopen. Tambahkan satu smoke test yang melewati IPC desktop asli.
- [x] Pastikan tidak ada dependensi runtime v2 di binary atau bundle kandidat. Tes harus gagal jika sebuah metode hilang, data dibungkus dua kali, sebuah unsubscribe menghapus pelanggan lain atau event lama menimpa Run baru.

**Lulus** bila seluruh metode dan event dapat dipertanggungjawabkan, T02–T08 lulus dan bundle desktop tidak pernah masuk ke mode browser secara diam-diam. Bila gagal, perbaiki adapter pada branch integrasi. Jangan mengirim sebagian domain ke v2 dalam proses v3 yang sama.

## M4 · Selesaikan desktop dan keamanan

[Bukti dan batas pengujian M4](WAILS_V3_M4_DESKTOP.md) memisahkan hasil di Linux dari penerimaan setiap platform.

- [x] Serialisasi dialog dan keputusan Quit. Tolak penulisan ekspor audit ke log sumber.
- [x] Tutup penerimaan pekerjaan baru, tunggu penulis, periksa hasil task dan playbook yang terputus, lalu tutup DB. Uji proses anak, approval, antrean chat, sesi privat, dan batas waktu.
- [x] Jalankan uji jendela Linux untuk penutupan berulang, Cancel, Stop per chat, pemulihan crash dan rollback dengan data sintetis.
- [ ] Putuskan penanganan `agent1337_sidebar_open` sebelum rilis. Pada Linux, tema dan zoom pulih dari SQLite tetapi origin baru tidak membawa pilihan sidebar v2.

- [ ] Port dialog pada attachments, chat preview, workspaces dan reports. Pertahankan pilihan folder, jenis file, pembukaan preview, ekspor laporan serta audit. Uji dialog di atas jendela yang benar, fokus setelah Cancel dan dialog saat Quit.
- [ ] Lengkapi matriks penutupan di [blueprint](WAILS_V3_BLUEPRINT.md). Tahan worker sintetis saat quit, lepaskan dengan sinyal, pastikan tidak ada I/O DB setelah close. Kasus wajib mencakup shutdown saat request antre, approval, playbook, proses anak dan sesi privat.
- [ ] Jalankan [checklist Windows](../DESKTOP-SHELL-WINDOWS.md) penuh. Prioritaskan kompatibilitas implementasi platform existing. Bila mengganti systray, pisahkan commit dan buktikan tidak ada dua tray atau dua message loop yang bersaing.
- [ ] Verifikasi popup, fokus, clipboard, tautan yang dibuka di luar app, izin webview, CSP, header HTML aktual, devtools, tema, font, zoom, shortcut, input IME dan scroll. Uji kedua kebijakan GPU pada Linux. Pertahankan pemisahan [profil browser pengguna](../adr/0005-multi-family-browser-drivers.md) dan profil webview desktop.
- [ ] Bandingkan hasil instalasi bersih dengan upgrade. Uji origin localStorage, lokasi root custom, pemulihan setelah crash dan akses ulang sesi privat. Jangan melakukan reset profil secara otomatis ketika ada ketidaksesuaian.

**Lulus** bila T01 dan T06–T12 lulus pada platform yang berlaku. Bila desktop kehilangan akses jendela, data, kontrol Stop, atau izin menjadi lebih luas, hentikan distribusi kandidat. Pulihkan build v2 dengan prosedur di bawah.

## M5 · Build, CI dan paket distribusi

[Catatan M5](WAILS_V3_M5_PACKAGING.md) memisahkan hasil lokal, simulasi dan syarat penerimaan yang tersisa.

- [x] Periksa binding, build produksi dan suite race lokal untuk GTK4 dan GTK3.
- [x] Uji hasil ekstraksi Debian, instalasi tarball dan isi ZIP di Linux. Jalankan siklus installer NSIS di Wine.
- [ ] Jalankan CI dan workflow rilis manual tanpa publikasi dari SHA yang sama.
- [ ] Uji instalasi, upgrade dari v2 dan rollback pada OS asli. Pisahkan bukti penandatanganan dari hasil tanpa sertifikat.

| Bagian | Perubahan dan bukti |
|---|---|
| [ci.yml](../../.github/workflows/ci.yml) | Tambahkan pekerjaan generator dengan Go dan versi CLI yang dipin sebelum frontend. Periksa drift binding dan pastikan backend mengunduh dist dari SHA yang sama. Pertahankan fallback cache, race detector, analisis statis dan doccheck. |
| Linux | Usulkan Ubuntu 24.04 dengan `libgtk-4-dev`, `libwebkitgtk-6.0-dev` serta pkg-config. Verifikasi nama paket runner, library hasil link dan dependensi .deb di mesin bersih. Jalankan matriks kompatibilitas Ubuntu 22.04 dengan `-tags gtk3` sejak generator sampai tes dan build. Bedakan nama artefak bila kedua varian dikirim. |
| Windows | Pertahankan cross-build, tes race native, WebView2, manifest, ikon dan installer NSIS. Periksa kode keluar PowerShell sesudah build. Buktikan instalasi, upgrade, uninstall dan ZIP portabel. |
| macOS | Tambahkan runner native untuk build CGO dan smoke. Uji cross-build tambahan dengan `purego`. Validasi plist, bundle ID, arsitektur, DMG, signing dan notarization bila kredensial tersedia. Uji Cmd-Q. |
| [release.yml](../../.github/workflows/release.yml) | Ganti CLI, urutan generate/build dan pemanggilan [shell](../../build/release.sh) serta [PowerShell](../../build/release.ps1). Jangan meneruskan flag v2 seperti `-s` dan `-nsis` secara mekanis. Pertahankan nama akhir di `build/bin`, paket dan kebijakan signing. Periksa isi artefak, bukan sekadar glob sukses karena file .seed. |
| Dokumentasi | Sinkronkan AGENTS.md, README, CONTRIBUTING, [BUILDING](../BUILDING.md), [DEVELOPMENT](DEVELOPMENT.md), [behavior map](../UI_UX_BEHAVIOR_MAP.md) dan panduan desktop dengan perubahan aktual. Script v2 menggunakan stripping dan marker `standard-release`. Hindari klaim obfuscation tanpa bukti. |

Selama M0–M1 gunakan seluruh perintah v2 yang ada. Untuk v3, ubah aturan CI dan panduan dalam perubahan yang sama. Tabel berikut adalah target yang harus dibuktikan pada **seluruh modul**. Pada Linux GTK4, jalankan pemeriksaan tanpa tag v2. Untuk varian GTK3 tambahkan tag konsisten.

```sh
go run ./cmd/gooslint .
GOOS=windows CGO_ENABLED=0 go build ./...
GOOS=darwin CGO_ENABLED=0 go build -tags purego ./...
test -z "$(gofmt -l .)"
go vet ./...
staticcheck ./...
govulncheck ./...
go test -race ./...
go build -tags production ./...
go run ./cmd/doccheck .
(cd frontend && npm ci && npm test && npm audit --audit-level=high && npm run build)
```

Perintah di atas mengasumsikan generator dan dist sudah siap sesuai M2. Di CI, jalankan frontend sekali sebelum backend. Tambahkan paket native via task build/packaging v3. Jalankan tes berikut terpisah dari beban berat lain untuk melacak regresi intermiten.

```sh
go test -race ./internal/taskmgr -run 'TestCancelDoesNotPublishCancelingAfterFinalize|TestConcurrentCancelDoesNotDuplicateFinalization' -count=20
go test -race ./internal/agent -run 'TestParallelChatSubmissionAndScopedStop|TestQueuedAttachmentCannotChangeProviderDestination|TestStoppedRunLeavesRunningTaskActive' -count=20 -cpu=1,2,4,8
go test -race . -run 'TestComposerDisclosureMatchesProviderPayloadAndReopenedReceipt|TestSelectedImageIsSentOnlyInItsOwnTurn|TestChangedOrMissingImageIsRejectedOnRetry|TestProviderBoundaryMatchesDocumentedDisclosure' -count=20
(cd frontend && npm test -- ParallelChatStore useRuntimeEvents ComposerSubmission MCPPanelPresets ChatConversationOwnership ChatPreviewWorkspace)
(cd frontend && npm test -- DesignTokens StyleLayers FocusTrap ModelPicker FontScaleShortcut useKeyboardShortcuts)
```

**Lulus** bila workflow tanpa publikasi menghasilkan seluruh paket yang diharapkan dari SHA yang sama, pemeriksaan di atas lulus dan instalasi dari paket nyata berhasil. Pisahkan tes unsigned dan signed. Jangan berikan secret signing ke PR. Bila lintas platform gagal, pertahankan workflow rilis v2 pada main sampai perbaikan selesai.

## Matriks penerimaan

Gunakan provider loopback, data sintetis dan sinyal penyelesaian eksplisit. Bandingkan v2 dengan v3 pada mesin dan fixture yang sama. Catat hasil per OS sebagai lulus, gagal, belum diuji atau tidak berlaku disertai alasan. Cross-compile dan jsdom tidak mengisi kolom native.

| ID | Skenario | Bukti lulus |
|---|---|---|
| T01 | Cold start, relaunch, dua instance bersamaan, relaunch saat shutdown dan Linux tanpa D-Bus | Satu pemilik DB, satu recovery, tidak ada proses kedua yang mengubah pekerjaan instans pertama. |
| T02 | Tahan A di Labs. Jalankan B di Labs, proyek berbeda, lalu tanpa proyek dalam pengulangan terpisah | B mencapai loopback sebelum A dilepas. Pesan, konteks, navigasi dan fokus terisolasi. |
| T03 | A dan B aktif. Antre A2 dan C. Lepas A dahulu. Ulangi dengan Smart Agent | C berjalan sebelum A2. FIFO per chat, Cancel hanya satu item dan batas 2/1 dipatuhi. |
| T04 | Stop B, retry B, kirim Stop lama. Selesaikan A saat melihat B | Stop lama tidak mengenai Run baru. Task independen tetap dikendalikan sendiri. Tidak ada transisi terminal mundur. |
| T05 | Reload saat streaming, event saat snapshot, reset A saat B punya delta, buffer melebihi batas | Tidak ada duplikasi atau pencampuran. Bagian awal yang hilang tidak ditampilkan sebagai riwayat lengkap. Hasil terminal cocok dengan SQLite. |
| T06 | Dua approval, ask, elicitation, notifikasi recovery dan event sebelum subscribe | Keputusan sekali untuk ID yang benar. Tidak ada prompt hilang, stale atau persetujuan otomatis. |
| T07 | Lampiran teks, paste, gambar, folder dan preview. Ubah provider saat mengantre | Request dan receipt cocok dengan persetujuan. Perubahan tujuan diblokir. Gambar lama tidak terkirim ulang. |
| T08 | Managed, OpenAI-compatible dan Anthropic-compatible lokal. Uji error IPC dan peralihan rute | Key tetap terisolasi dan tersamarkan. Ringkasan mengikuti rute Run. Error tidak mengubah status menjadi sukses. |
| T09 | X, tray, autostart, notifikasi, Quit, dialog ganda, kegagalan tray dan shutdown paksa | Tidak ada aplikasi tersembunyi tanpa akses. Status interrupted tersimpan sesuai kebijakan. Cleanup sekali. |
| T10 | Dialog native, ekspor, tautan luar, navigasi ditolak dan CSP production | Cancel tanpa efek samping. UI offline tetap termuat. Tidak ada perluasan izin atau akses path. |
| T11 | Upgrade v2 → v3 → v2 dengan pesan baru dari v3, crash dan sesi privat | Data yang disimpan tetap terbaca lintas versi. Tidak ada pengulangan pesan antre atau sesi privat muncul kembali. |
| T12 | Kedua tema, 520×580, 520×650, 760, 900, 1024 dan 1440 px, HiDPI, keyboard dan pembaca layar | Tidak ada clipping atau scroll horizontal baru. Fokus kembali setelah dialog, Stop terjangkau dan status diumumkan. |

### Ukuran kinerja yang diusulkan

Gunakan minimal 10 peluncuran dingin, 30 pengiriman berpasangan dan 20 siklus buka/tutup chat per OS. Catat median startup sampai input siap, p95 kirim sampai token pertama, p95 Stop sampai pembatalan diterima Go, serta memori seluruh pohon proses saat idle dan dua stream aktif. Pertahankan fixture, kebijakan GPU, durasi respons dan ukuran pesan yang sama. Pisahkan cold start dari warm start.

Ambang investigasi awal adalah kenaikan median startup atau memori stabil lebih dari 15%, atau kenaikan p95 latensi lebih dari 20% sekaligus lebih dari 100 ms. Kalibrasi terhadap variasi v2 di M0 sebelum menjadi syarat rilis. Duplikasi pesan, kebocoran data, pertumbuhan listener tanpa batas dan UI macet selalu menggagalkan pengujian.

## M6 · Keputusan rilis dan rollback

- [ ] Review diff kumulatif terhadap SHA M1. Bandingkan kontrak, hasil negatif, log race, isi paket dan hasil T01–T12 untuk Linux, Windows dan macOS native. Catat bukti pembaca layar secara terpisah. Baris belum diuji tidak dihitung lulus.
- [ ] Buat kandidat internal tanpa tag publik. Uji instalasi bersih, pembaruan, peluncuran kedua, penghentian normal, restart dan downgrade. Catat hash biner, versi library, tautan log tersanitasi, risiko tersisa dan pemilik keputusan.
- [ ] Minta persetujuan eksplisit untuk perubahan minimum OS, perilaku yang disengaja dan publikasi. Merge PR integrasi hanya setelah perbaikan masuk, CI SHA final hijau dan prosedur kembali ke v2 berhasil. Uji ulang SHA merge sebelum distribusi.
- [ ] Rilis bertahap ke penguji internal, kelompok sukarela, lalu distribusi umum. Pantau laporan gagal start, kehilangan fokus, notifikasi ganda, data, shutdown dan performa. Gunakan laporan sukarela tanpa mengirim percakapan atau menambah telemetri otomatis.

**Bila perlu kembali ke v2**

1. Hentikan perluasan rilis. Catat versi dan platform. Simpan paket v3 yang bermasalah untuk diagnosis tanpa data pribadi.
2. Keluar sepenuhnya, termasuk tray dan proses anak. Pastikan kunci workspace telah dilepas. Simpan salinan konsisten workspace saat ini termasuk file pendamping SQLite dan data proyek yang relevan di lokasi privat.
3. Instal ulang paket v2 dari M1 yang hash-nya cocok. Gunakan workspace yang sama setelah kompatibilitas T11 dibuktikan. Periksa pesan terbaru v3, pengaturan, proyek, status antrean, sesi privat dan tray.
4. Bila data tidak dapat dibuka, berhenti menulis. Pertahankan salinan terbaru. Uji pemulihan pada salinan terpisah. Jangan menimpa pekerjaan pengguna dengan backup lama secara otomatis.
5. Kembalikan jalur distribusi ke v2 lewat revert PR integrasi atau rilis korektif dari acuan v2. Pertahankan riwayat tag dan ulangi CI sebelum publikasi ulang.

## M7 · Tutup migrasi

- [ ] Setelah satu siklus rilis stabil dan rollback tetap tersedia, hapus sisa adapter, konfigurasi `wails.json`, runtime generated v2 dan dependensi yang sudah tidak dipakai. Jika harus dihapus lebih awal untuk kompilasi, simpan referensi historis ke SHA v2. Periksa `go mod tidy`, lockfile, tautan dan dokumentasi pada clean checkout.
- [ ] Dokumentasikan keputusan framework, target OS dan lifecycle dalam ADR setelah keputusan disetujui.
- [ ] Baru evaluasi kapasitas percakapan yang bisa diatur di Settings → Execution melalui metrik memori, waktu antre, rate limit, latensi dan respons Stop. Uji perubahan kapasitas saat Run aktif tanpa menghentikan Run lama. Multi-window membutuhkan rancangan terpisah untuk distribusi event, privasi dan kepemilikan dialog.

### Format bukti per tahap

| SHA dan versi | OS, arch, WebView | Skenario atau perintah | Hasil v2 | Hasil v3 | Bukti, selisih dan keputusan |
|---|---|---|---|---|---|
| Belum diisi | — | — | — | — | — |
