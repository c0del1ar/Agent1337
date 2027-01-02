# Building, packaging, and signing Agent1337

This guide applies to the Wails v3 integration branch. The v2 baseline remains
the rollback target until [native acceptance](developer/WAILS_V3_IMPLEMENTATION_PLAN.md).
The desktop build is separate from trusted public distribution tracked in issue #102.

## 1. Prerequisites

Use Go 1.27.5 or newer, Node.js 22 with npm, Git, and the exact CLI version used in
[CI](../.github/actions/setup-desktop/action.yml). Put the Go bin directory on PATH.

```sh
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
wails3 version
```

| Target | Build prerequisites |
|---|---|
| Ubuntu 24.04 | `pkg-config libx11-dev libgtk-4-dev libwebkitgtk-6.0-dev`. See [WebKitGTK 6.0](https://packages.ubuntu.com/noble-updates/libwebkitgtk-6.0-dev). |
| Ubuntu 22.04 | `pkg-config libx11-dev libgtk-3-dev libwebkit2gtk-4.1-dev`. See [WebKitGTK 4.1](https://packages.ubuntu.com/jammy/libwebkit2gtk-4.1-dev). Use the GTK3 commands below. |
| Windows x64 | PowerShell 7, WebView2, and a race-compatible C compiler for tests. NSIS is required for installers. |
| macOS 13+ | Xcode command line tools, CGO, and an SDK supporting arm64 and x86_64. |

## 2. Development build

Run from the repository root. The production task generates TypeScript
interfaces before running the frontend build, then embeds the Vite output.
The dev server binds to loopback. Review and commit any intentional binding changes.

```sh
(cd frontend && npm ci)
bash build/check-bindings.sh
wails3 build
wails3 dev
```

The GTK3 compatibility path uses the same frontend. Set the tag for generation,
compilation and tests. The release workflow ships the GTK4 package only.

```sh
bash build/check-bindings.sh gtk3
wails3 build -tags gtk3
go test -race -tags gtk3 ./...
go build -tags production,gtk3 ./...
```

The contract check creates a minimal embed placeholder only when needed.
Run a real frontend build before testing embedded assets. See the
[developer guide](developer/DEVELOPMENT.md) for targeted tests.

## 3. Packaging

Use the native platform for each package. `RELEASE_VERSION` accepts a
three-part version with an optional leading v and optional prerelease suffix.
It defaults to `0.0.0-dev`. Output goes to `build/bin` or `WAILS_BIN_DIR`.
Use a fresh output directory to keep old local builds separate.

```sh
RELEASE_VERSION=v1.2.3-beta bash build/release.sh
```

```powershell
$env:RELEASE_NSIS = "1"
$env:RELEASE_VERSION = "v1.2.3-beta"
./build/release.ps1
```

| Platform | Outputs and checks |
|---|---|
| Linux amd64 | `agent1337`, versioned tarball and Debian package, plus `agent1337-linux-x86_64.tar.gz` and `agent1337-linux-amd64.deb`. Requires `ldd` and `dpkg-deb`. The script checks dynamic libraries and compares the unpacked binaries. The archive includes a user-local installer. GTK4 and WebKitGTK 6.0 remain runtime dependencies. |
| Windows x64 | `agent1337.exe` and a verified `agent1337-windows-x86_64.zip`. Setting `RELEASE_NSIS=1` requires a successful NSIS build and produces `agent1337-amd64-installer.exe` plus `agent1337-windows-x64.exe`. WebView2 bootstrap is included and may require a network connection at install time. |
| macOS 13+ | `agent1337.app`, a versioned DMG and `agent1337-darwin-universal.dmg`. The script builds both architectures, checks the plist, verifies the signature and compares the mounted DMG executable with the bundle. |

The [release workflow](../.github/workflows/release.yml) stages only the expected
files. A manual run uploads temporary artifacts and never publishes. Signing
is opt-in on manual runs. A push of a v-prefixed tag publishes after all three
package jobs pass. Do not create release tags while testing the migration.
Each platform retains a local `standard-release` marker in its .seed file.
The marker is excluded from uploads. Builds use symbol stripping and
`-trimpath`. There is no obfuscation or reproducibility guarantee.

## 4. Signing status

- Windows uses `WINDOWS_PFX_FILE` and `WINDOWS_PFX_PASSWORD`. The workflow
  decodes `WINDOWS_PFX_BASE64` to a temporary file. When configured, the
  signing tool must sign and verify the executable before packaging, then
  sign and verify the installer. Without a certificate the build is unsigned.
- macOS uses `MACOS_CODESIGN_IDENT` with the imported `MACOS_P12_BASE64`
  and `MACOS_P12_PASSWORD` identity. Without it, local testing uses an ad hoc
  signature. `APPLE_ID`, `APPLE_APP_SPECIFIC_PASSWORD` and `APPLE_TEAM_ID`
  enable app notarization and stapling before DMG creation.
- Trusted distribution still needs independent signing and notarization checks,
  final DMG validation with Gatekeeper, Linux provenance, and a policy that
  prevents publishing unsigned builds. Missing credentials currently permit
  test builds and can also permit unsigned tag releases.

## 5. Verification commands

Run the same gates as CI before contributing (see
[AGENTS.md](../AGENTS.md) and [developer/DEVELOPMENT.md](developer/DEVELOPMENT.md)):

```bash
bash build/check-bindings.sh
(cd frontend && npm ci && npm test && npm audit --audit-level=high && npm run build)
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
```

`go run ./cmd/doccheck .` verifies local Markdown and image references without
network access.

## 6. Browser for `web_crawl`

`web_crawl` runs the app's own headless Chromium (not your personal browser)
to render JavaScript pages and take screenshots. The app does not download a
browser automatically; it looks in this order:

1. `AGENT1337_CHROMIUM=/path/to/chrome`
2. `PATH`: google-chrome / chromium / brave / microsoft-edge
3. Playwright cache (`~/.cache/ms-playwright/*/chrome-linux64/chrome`)
4. Common macOS (`/Applications/…`) and Windows (`%ProgramFiles%`) locations

If none is found, the tool returns an error asking you to set
`AGENT1337_CHROMIUM`. Chromium runs with its sandbox enabled by default; if
your environment rejects it (for example a container without user
namespaces), `AGENT1337_CHROMIUM_NO_SANDBOX=1` disables the sandbox and
weakens render isolation — use only in a trusted environment.
