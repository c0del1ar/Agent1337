# M5 · Build, CI dan paket Wails v3

**2 Januari 2027** · Implementasi `cb1acc2` di `integration/wails-v3` melanjutkan [M4](WAILS_V3_M4_DESKTOP.md). Pengujian lokal lulus. **Penerimaan M5 masih terbuka** sampai workflow tanpa publikasi dan pengujian native selesai. Pertahankan rilis v2 di main sesuai [rencana migrasi](WAILS_V3_IMPLEMENTATION_PLAN.md).

## Alur build

[CI](../../.github/workflows/ci.yml) memeriksa versi modul Go dan CLI Wails v3.2.0. [Pemeriksaan binding](../../build/check-bindings.sh) membandingkan seluruh hasil generator di direktori baru dengan file yang dicatat di Git. Penambahan, perubahan dan penghapusan file terlihat sebelum tes frontend. Ubuntu 22.04 juga menjalankan generator dengan tag GTK3.

Frontend dibangun sekali per eksekusi CI. Nama artefak dan kunci cache memuat SHA, ID eksekusi dan nomor percobaan. Setiap runner backend memeriksa penanda SHA, menghapusnya, lalu menjalankan tes race, build produksi dan tes CSP pada HTML tertanam. Jalur rilis membangun ulang aplikasi pada masing-masing platform dari checkout yang sama.

[Workflow rilis](../../.github/workflows/release.yml) menyediakan pengujian manual dengan `sign=false` sebagai pilihan awal. Hanya push tag `v*` yang dapat memublikasikan paket setelah semua job platform berhasil. Daftar artefak eksplisit mengecualikan marker lokal dan berkas sementara. Ikuti [panduan build](../BUILDING.md) untuk menghasilkan paket lokal, menjalankan pemeriksaan, dan menyiapkan penandatanganan bila kredensial tersedia.

## Bukti lokal

| Pemeriksaan | Hasil dan batas bukti |
|---|---|
| Kontrak | Generator Linux GTK4 dan GTK3, Windows serta Darwin dengan `purego` cocok dengan binding Git. Generator untuk kedua OS terakhir berjalan di Linux dengan target GOOS. |
| Seluruh modul | `gooslint`, format, vet, staticcheck, govulncheck, doccheck, serta cross-build Windows dan Darwin lulus. Tes race, build produksi dan pemeriksaan CSP lulus di Linux GTK4 dan GTK3. Workflow lolos actionlint. |
| Pengulangan | Tiga kelompok regresi Go di [daftar M5](WAILS_V3_IMPLEMENTATION_PLAN.md) lulus masing-masing 20 kali. Kelompok chat memakai CPU 1, 2, 4 dan 8. |
| Frontend | 107 berkas dengan 974 tes lulus di Node 22.24.0 dan Node 26.15.1. Dua kelompok terpisah untuk chat dan interaksi desktop lulus dengan 92 dan 60 tes. Audit npm dan build TypeScript/Vite lulus. Vite masih memperingatkan ukuran chunk. |
| Linux GTK4 | Paket uji amd64 versi `v1.2.3-beta` dibuat lokal tanpa tag. Metadata Debian `1.2.3~beta`. Pemeriksaan library menemukan GTK4 dan WebKitGTK 6.0. Biner hasil ekstraksi Debian dan instalasi tarball di HOME yang mengandung spasi identik dengan biner sumber. |
| Linux GTK3 | `wails3 build -tags gtk3` menghasilkan biner yang terhubung ke GTK3 dan WebKitGTK 4.1. Varian ini diuji untuk kompatibilitas. Hanya GTK4 dikemas untuk distribusi. |
| Interaksi Linux | [Smoke](../../build/linux/smoke.py) lulus untuk ketiga biner di Xvfb dengan HOME dan SQLite sementara. Dua percakapan memanggil provider loopback secara paralel. Stop menghentikan B, A selesai, hasil tersimpan dan pemeriksaan SQLite lulus. |
| Windows x64 | Cross-build dengan ikon, manifest dan versi uji `1.2.3.0`. NSIS menyertakan bootstrapper WebView2. Wine menjalankan instalasi, instalasi ulang versi yang sama dan uninstall dalam profil sementara. Isi executable cocok dan berkas tambahan pengguna tetap ada. Registry uji menyimulasikan WebView2 yang sudah terpasang. PowerShell Linux berhasil mengurai kedua skrip dan memverifikasi isi ZIP secara terpisah. |
| macOS | Cross-build Darwin `purego`, pembacaan plist dan validasi sintaks skrip Python lulus. Bundle memakai ID `com.wails.agent1337` dan target minimum macOS 13 sesuai toolchain Go 1.27. Pembuatan DMG dan eksekusi native belum diuji. |

## Syarat penerimaan yang tersisa

1. Jalankan CI dan **release** manual pada satu SHA integrasi tanpa membuat tag. Simpan tautan eksekusi, SHA, nama serta hash paket. Pastikan tidak terbentuk GitHub Release.
2. Periksa instalasi Debian melalui apt pada Ubuntu 24.04 bersih beserta peluncuran dari menu. Uji upgrade dari instalasi v2, rollback dan pelestarian data. Pastikan matriks Ubuntu 22.04 lulus.
3. Jalankan PowerShell dan installer di Windows asli, termasuk bootstrap WebView2 pada mesin yang belum memilikinya, ZIP portabel, upgrade dari v2, uninstall dan [checklist desktop Windows](../DESKTOP-SHELL-WINDOWS.md).
4. Uji CGO macOS, kedua arsitektur, DMG, peluncuran bundle, Cmd-Q dan pemulihan data. Uji tanda tangan Windows dan macOS secara terpisah dari build tanpa sertifikat. Verifikasi notarization, stapling dan Gatekeeper bila kredensial tersedia. Kebijakan distribusi tepercaya masih dilacak di [issue #102](https://github.com/c0del1ar/Agent1337/issues/102).
5. Tuntaskan penerimaan native dan keputusan preferensi sidebar dari M4 sebelum menilai M6. Jangan gunakan data pribadi pengguna untuk pengujian upgrade.
