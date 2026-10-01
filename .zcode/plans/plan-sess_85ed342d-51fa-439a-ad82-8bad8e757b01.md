# Rencana: tool `web_crawl` (Chromium headless via go-rod) + screenshot

## Ringkasan

Menambah satu tool baru **`web_crawl`** yang menjalankan **Chromium headless milik aplikasi** (via `go-rod`) untuk merender halaman ber-JS, mengumpulkan link/title/form, dan — bila diminta — menyimpan screenshot PNG. Binary Chromium **dideteksi dari yang sudah ada di sistem user** (termasuk cache Playwright), bukan diunduh diam-diam.

Sekaligus **menutup celah keamanan** yang ditemukan saat eksplorasi: param bertipe `string` saat ini lolos dari pemeriksaan scope, sehingga URL apa pun bisa jadi SSRF/scope-bypass. Solusinya menambah tipe param **`url`** yang divalidasi scope di gateway.

> Catatan jujur: ini melanggar satu non-goal literal di `00-OVERVIEW.md` §5 ("wrapper tool eksternal"). Chromium di sini bukan tool scanning eksternal, melainkan **engine render** yang di-bundle/dideteksi seperti halnya WebView — sama semangat dengan keputusan Wails. Saya akan catat ini sebagai keputusan baru di `PLAN/07-SECURITY.md` saat implementasi.

## 1. Keamanan: tipe param `url` + scope check

**`internal/registry/registry.go`**
- Tambah `ParamURL ParamType = "url"`.

**`internal/gateway/schema.go`**
- Validasi `ParamURL`: harus string, parse via `net/url`, **hanya scheme `http`/`https`**, wajib punya host. Simpan string URL yang sudah dinormalkan. Dukung juga nilai `task:<id>` (di-resolve gateway, di bawah).

**`internal/gateway/scope.go`**
- Perluas `finalizeTargets` agar memproses `ParamURL` (bukan hanya `ParamHostlist`):
  - `task:<id>` → ambil hasil live/open task, bentuk `scheme://host` untuk tiap host.
  - Ekstrak **host** dari URL → masukkan ke `checkScope` yang sama (`checkScope` sudah menangani IP + hostname-resolve + all-or-nothing).
  - Simpan hasil final (daftar URL) ke `clean[param]`.
- Hasil: URL di luar scope **ditolak di gateway**, bukan di tool — satu choke point, berlaku untuk tool apa pun.

**Test baru** `internal/gateway/scope_url_test.go`: URL di luar scope ditolak; `task:` + URL lolos bila host in-scope; scheme `file:`/`gopher:`/`ftp:` ditolak; URL tanpa host ditolak.

## 2. Tool `web_crawl`

**`internal/tools/web_crawl.go`** (baru)

Manifest:
| Param | Tipe | Wajib | Default | Batas |
|---|---|---|---|---|
| `targets` | url | ya | — | ≤ 16 URL (dukung `task:<id>`) |
| `max_depth` | int | tidak | 2 | 0–5 |
| `max_pages` | int | tidak | 25 | 1–200 |
| `same_host` | bool | tidak | true | — |
| `screenshot` | bool | tidak | **false** | — |
| `timeout_ms` | int | tidak | 10000 | 1000–30000 |
| `concurrency` | int | tidak | 4 | 1–8 |

Perilaku:
- **Deteksi browser berlapis** (fungsi `findChromium()`):
  1. env `AGENT1337_CHROMIUM`
  2. PATH: `google-chrome`, `chromium`, `chromium-browser`, `brave`, `microsoft-edge`, `msedge`
  3. cache Playwright `~/.cache/ms-playwright/*/chrome-linux64/chrome` dan `.../chrome-headless-shell-linux64/chrome-headless-shell` (mesin Anda punya ini)
  4. macOS: `/Applications/Google Chrome.app/...`; Windows: `%ProgramFiles%`/`LocalAppData` standar
  - Bila tidak ketemu → tool mengembalikan error jelas ("Chromium tidak ditemukan; set AGENT1337_CHROMIUM ke path binary") — **tidak** mengunduh otomatis.
- Buka satu browser untuk seluruh task (`rod.New().ControlURL(launcher.New().Bin(path)...)`), crawl BFS same-host dengan batas `max_depth`/`max_pages`, per halaman ambil: URL final, status, title, jumlah link, form (action+method), error console ringkas.
- Screenshot: bila `screenshot=true`, tulis `NNN-<slug>.png` ke workdir (`FullPage(false)`, viewport 1280×800).
- Menghormati `ctx` (cancel menutup browser).
- **Sanitasi** semua teks yang masuk `Row`/`Summary` (strip kontrol, clamp) — data jaringan tidak dipercaya (PLAN/02 §7).
- Artifact: `crawl-report.txt`, `crawl-report.jsonl`, `pages/…` (PNG bila ada). `ArtifactRef.Kind` untuk PNG = `"image"` (tambahan kecil; FilesTab frontend sudah menampilkan kind apa adanya + tombol "Show in folder").
- Counter: `pages`, `depth_max`, `errors`, `links_total`, `screenshots`.
- Resource hygiene: browser selalu `Close()` via `defer`; timeout per navigasi; hindari `--no-sandbox` kecuali env `AGENT1337_CHROMIUM_NO_SANDBOX=1` (didokumentasikan sebagai kurang aman).

**Test** `internal/tools/web_crawl_test.go`:
- `findChromium()` mengembalikan path valid atau error yang jelas di lingkungan ini.
- Crawl terhadap `httptest.Server` (2–3 halaman saling terhubung, satu sub-link keluar host): verifikasi `max_pages`/`same_host` dihormati, report tertulis, dan (bila Chromium ada) screenshot PNG dihasilkan. Bila Chromium tidak ada, test di-`t.Skip` dengan pesan jelas — bukan gagal.

## 3. Registrasi & wiring

- **`main.go`**: `registry.Register(tools.WebCrawl())`.
- **`e2e_test.go`** `registerAllToolsOnce()`: tambahkan tool yang sama (temuan: daftar ini terduplikasi manual — kalau lupa, test tak melihat tool baru). **Sekalian refactor** ke satu sumber: fungsi `tools.RegisterAll()` di `internal/tools`, dipakai `main.go` dan test, agar tidak ada dua daftar.

## 4. Frontend (kecil, opsional)

- `TaskCard.tsx`: tambah `depth`/`pages` ke `paramSummary` dan `pages`/`screenshots` ke `counterRow` agar ringkasannya muncul (kosmetik).
- Tidak ada perubahan lain — `toolDisplayName` generik → "Web Crawl" otomatis; daftar tool murni dari `ToolList()`.

## 5. Dokumentasi

- `PLAN/03-TOOLS.md`: spesifikasi `web_crawl` + catat deviasi non-goal §5 (engine render internal, bukan wrapper scanner eksternal) dan tipe `url`.
- `docs/BUILDING.md`: bagian "Browser untuk web_crawl" — var `AGENT1337_CHROMIUM`, cara memakai Chromium sistem/Playwright.
- `PLAN/07-SECURITY.md`: catat mitigasi SSRF/scope untuk param `url`.

## 6. Verifikasi

- `go test -race ./...` hijau (termasuk test scope-URL baru + crawl).
- `wails build` sukses; smoke start→shutdown bersih.
- Uji manual di browser: jalankan `web_crawl` ke `http://127.0.0.1:<port test>` (scope `127.0.0.0/8`), pastikan task card + artifact PNG muncul.

## Yang TIDAK dilakukan

- Tidak mengunduh Chromium otomatis (offline-first; user diarahkan memakai browser yang sudah ada).
- Tidak menyentuh profil/sesi browser pribadi user (profil sementara terisolasi) — sesuai pilihan Anda (headless sendiri, bukan attach CDP).
- Tidak crawl lintas host secara default (`same_host=true`).

## Perkiraan dampak file

| File | Aksi |
|---|---|
| `internal/registry/registry.go` | +`ParamURL` |
| `internal/gateway/schema.go` | validasi `url` |
| `internal/gateway/scope.go` | `finalizeTargets` tangani `url` |
| `internal/gateway/scope_url_test.go` | baru |
| `internal/tools/web_crawl.go` | baru |
| `internal/tools/web_crawl_test.go` | baru |
| `internal/tools/register.go` | baru (`RegisterAll`) |
| `main.go`, `e2e_test.go` | pakai `RegisterAll` |
| `frontend/src/components/TaskCard.tsx` | +2 baris kosmetik |
| `go.mod`/`go.sum` | +`go-rod/rod` (v0.113.0 ada di cache) |
| `PLAN/03`, `PLAN/07`, `docs/BUILDING.md` | dokumentasi |