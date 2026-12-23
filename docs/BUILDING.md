# Building & signing Agent1337

Ringkasan alur rilis (PLAN/07 §6, PLAN/08 Phase 4). Installer yang
ditandatangani memerlukan sertifikat milik Anda — langkah signing di
bawah adalah perintah yang perlu dijalankan, bukan yang sudah aktif.

## 1. Prasyarat

- Go 1.25+, Node 22+
- Wails CLI: `go install github.com/wailsapp/wails/v2/cmd/wails@latest`
- garble: `go install mvdan.cc/garble@latest`
- Linux: `libgtk-3-dev`, `libwebkit2gtk-4.1-dev` (tag `webkit2_41` sudah di `wails.json`)

## 2. Build development / release

```bash
wails build              # dev/normal, tanpa obfuscasi
bash build/release.sh    # release: garble -literals -tiny + seed tercatat
pwsh build/release.ps1   # Windows
```

Seed disimpan di `build/bin/agent1337.seed`; rebuild reproducible:
`GARBLE_SEED=<seed> bash build/release.sh`.

## 3. Installer per OS

| OS | Perintah | Hasil |
|---|---|---|
| Windows | `wails build -nsis` | `build/bin/agent1337-amd64-installer.exe` |
| macOS | `wails build -platform darwin/universal` lalu buat DMG (`hdiutil`) | `.app` + `.dmg` |
| Linux | `wails build` lalu bungkus AppImage | `.AppImage` |

## 4. Signing (butuh sertifikat Anda)

**Windows (EV/OV, hilangkan SmartScreen):**
```powershell
signtool sign /fd SHA256 /tr http://timestamp.digicert.com /td SHA256 /f cert.pfx /p $env:PASS build/bin/agent1337.exe
```

**macOS (Developer ID + notarisasi):**
```bash
codesign --deep --force --options runtime --sign "Developer ID Application: ..." \
  build/bin/agent1337.app
ditto -c -k --keepParent build/bin/agent1337.app app.zip
xcrun notarytool submit app.zip --apple-id ... --team-id ... --password ... --wait
xcrun stapler staple build/bin/agent1337.app
```

**Linux:** AppImage tidak ditandatangani; distribusikan checksum SHA-256
(`sha256sum agent1337-x86_64.AppImage`).

## 5. Verifikasi rilis

```bash
go run ./cmd/gooslint .        # kebijakan suffix filename GOOS + //go:build
GOOS=windows CGO_ENABLED=0 go build ./...
GOOS=darwin CGO_ENABLED=0 go build ./...
go test -race -tags webkit2_41 ./...
govulncheck ./...              # dependency scan (PLAN/07 §10)
cd frontend && npm audit
```

Gerbang lint nama file dan cross-compile full-module di atas wajib jalan
untuk perubahan yang menyentuh file platform-specific (`*_GOOS.go`,
`*_GOOS_test.go`, build tag).

Checklist keamanan penuh ada di PLAN/07 §10 dan dicakup test:
`internal/gateway/scope_bypass_test.go` (bypass + fuzz), `e2e_test.go`
(alur produksi), `internal/secrets` (keychain), CSP di `main.go`.

## 6. Browser untuk `web_crawl`

`web_crawl` menjalankan **Chromium headless milik aplikasi** (bukan browser
pribadi Anda) untuk merender halaman ber-JavaScript dan mengambil
screenshot. Aplikasi **tidak mengunduh browser otomatis** — ia memakai
yang sudah ada di sistem, berlapis:

1. Env `AGENT1337_CHROMIUM=/path/to/chrome`
2. `PATH`: google-chrome / chromium / brave / microsoft-edge
3. Cache Playwright (`~/.cache/ms-playwright/*/chrome-linux64/chrome`)
4. Lokasi umum macOS (`/Applications/…`) dan Windows (`%ProgramFiles%`).

Bila tidak ada yang ditemukan, tool mengembalikan pesan yang meminta Anda
mengatur `AGENT1337_CHROMIUM`. Contoh memakai Chromium dari cache Playwright:

```bash
export AGENT1337_CHROMIUM="$HOME/.cache/ms-playwright/chromium-1243/chrome-linux64/chrome"
```

Catatan sandbox: Chromium dijalankan **dengan sandbox** secara default.
Jika lingkungan Anda menolaknya (mis. container tanpa user namespace),
set `AGENT1337_CHROMIUM_NO_SANDBOX=1` — tapi ketahui konsekuensinya
(isolasi render melemah); hanya untuk lingkungan tepercaya.
