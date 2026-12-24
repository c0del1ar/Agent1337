# Building, packaging, and signing Agent1337

This document describes the **current** build and release behavior verified
against `go.mod`, `wails.json`, `frontend/package.json`, `build/release.sh`,
`build/release.ps1`, `.github/workflows/ci.yml`, and
`.github/workflows/release.yml`.

It distinguishes four things that are easy to conflate:

1. **Development build** — local `wails dev` / `wails build`.
2. **Current release build** — what `build/release.sh` and
   `build/release.ps1` actually do today.
3. **Optional signing support** — partial, optional signing paths wired into
   the scripts; not production-ready.
4. **Production distribution readiness** — **not complete**. Trusted signing,
   notarization, provenance, fail-closed releases, and asset allowlisting are
   deferred in GitHub Issue #102.

## 1. Prerequisites (verified)

| Tool | Requirement / source |
|---|---|
| Go | **1.27.0** (`go.mod` declares `go 1.27.0`; CI and release workflows use `go-version: "1.27"`) |
| Node.js | **22** in CI (`node-version: "22"`); frontend uses npm and `package-lock.json` |
| Wails CLI | v2 **v2.16.0** is the module/CLI version used by the release workflow (`go install github.com/wailsapp/wails/v2/cmd/wails@v2.16.0`) |
| Linux build packages | `pkg-config`, `libgtk-3-dev`, `libwebkit2gtk-4.1-dev` (installed in CI); the `webkit2_41` build tag is set in `wails.json` |
| Git | For cloning/checking out the repository |

Optional tools depending on the packaging path:

- `dpkg-deb` — Linux `.deb` packaging (skipped with a warning if absent).
- `makensis` (NSIS) — Windows installer, only when `RELEASE_NSIS=1`.
- `signtool.exe` — Windows Authenticode signing, only when PFX env vars are
  supplied.
- `hdiutil`, `codesign`, `xcrun notarytool`, `stapler` — macOS packaging and
  optional signing/notarization.

The release workflow installs Garble, but **the current release scripts do
not invoke Garble**. Installing Garble is not required for current script
behavior.

## 2. Development build

From the repository root:

```bash
wails dev     # Wails dev loop (Go backend + frontend dev server)
wails build   # production desktop build via wails.json
```

For direct Go/frontend development without the Wails CLI wrapper:

```bash
cd frontend
npm ci
npm run build       # tsc && vite build -> frontend/dist
cd ..
go build -tags webkit2_41 ./...
```

`main.go` embeds `all:frontend/dist`. If `frontend/dist/index.html` is absent,
create a placeholder before running `go vet`, `staticcheck`, `govulncheck`, or
the Go test suite:

```bash
mkdir -p frontend/dist
printf '<!doctype html><title>placeholder</title>' > frontend/dist/index.html
```

See [developer/DEVELOPMENT.md](developer/DEVELOPMENT.md) for the full test and
CI-parity workflow. On Linux, Go builds/tests that include the Wails main
package need the GTK/WebKit development packages listed above (CI uses the
`webkit2_41` build tag).

## 3. Current release build behavior

Entry points:

```bash
# Linux / macOS
bash build/release.sh

# Windows
pwsh build/release.ps1
```

Both scripts:

- Read `RELEASE_VERSION` (default `0.0.0-dev`) for versioned artifact names.
- Run `wails build -ldflags "-s -w" -trimpath` (with `-s` passed by the
  release workflow to skip rebuilding the already-built frontend dist).
- Write the literal seed marker `standard-release` into
  `build/bin/agent1337.seed` (later copied to a per-OS `.seed` filename).

**Important accuracy notes:**

- The scripts do **not** call Garble and do **not** implement
  `GARBLE_SEED` or reproducible builds. The `standard-release` marker is a
  literal string, not a per-build random seed. Do not describe current release
  binaries as Garble-obfuscated or byte-reproducible.
- `GARBLE_SEED` has no effect on the inspected scripts.
- Release binaries are built with symbol stripping (`-ldflags "-s -w"`), not
  Garble obfuscation.

### Platform outputs (current scripts)

| Platform | Current outputs |
|---|---|
| Linux | `build/bin/agent1337-linux-portable/` (binary, `.desktop`, `install.sh`, optional icon), versioned and canonical `.tar.gz` bundles, and — when `dpkg-deb` exists — versioned and canonical `.deb` packages. **No AppImage is created.** |
| Windows | `wails build` output; NSIS installer only when `RELEASE_NSIS=1` and `makensis` is in `PATH`; standardized `agent1337-windows-x64.exe` (installer if present, otherwise the plain exe); `agent1337-windows-x86_64.zip`; optional signing via `signtool`. |
| macOS | If `build/bin/agent1337.app` exists: optional codesign/notarization steps, then `agent1337-<version>.dmg` and a copy named `agent1337-darwin-universal.dmg`. Unsigned builds print a warning. |

### Release workflow (`.github/workflows/release.yml`)

- Triggers on `v*` tags and manual `workflow_dispatch` with an optional
  version override.
- Runs on `ubuntu-22.04`, `windows-latest`, and `macos-latest`.
- Builds the frontend, installs Wails CLI v2.16.0 and Garble (Garble is not
  invoked by the scripts), decodes optional signing secrets when present, runs
  the platform release script, uploads `build/bin/agent1337*`, and publishes
  those files to a GitHub Release on `v*` tags.
- Because paths are `build/bin/agent1337*`, the current workflow publishes
  matching artifacts including the `.seed` marker files. Explicit asset
  allowlisting is deferred in Issue #102.
- **Current release behavior is not fail-closed**: missing signing
  credentials produce unsigned builds with warnings rather than failing a
  production release.

### Current release status (verified 2026-12-23)

- `v1.0.0` has no attached assets.
- `v0.1.0-beta` contains unsigned build artifacts and `.seed` files produced
  by the current scripts.
- Do not represent any currently published artifact as a fully signed,
  notarized, or production-verified distribution.

## 4. Optional signing support (not production-ready)

These paths exist in the current scripts/workflow but are optional and are not
guaranteed production-ready. Issue #102 tracks the required hardening.

### Windows (Authenticode, optional)

Environment variables:

- `WINDOWS_PFX_FILE` — path to a `.pfx` certificate file.
- `WINDOWS_PFX_PASSWORD` — certificate password.

In CI they come from `WINDOWS_PFX_BASE64` / `WINDOWS_PFX_PASSWORD`, decoded on
the Windows runner when the secret is configured. The script locates
`signtool.exe` under Windows Kits, signs matching `agent1337*.exe` and
`*installer*.exe` files with SHA-256 and a DigiCert timestamp, and warns (does
not fail the release) if credentials or `signtool` are missing. SmartScreen
reputation is not guaranteed by a signature alone.

### macOS (codesign / notarization, optional)

Environment variables:

- `MACOS_CODESIGN_IDENT` — signing identity in the runner keychain.
- `APPLE_ID`, `APPLE_APP_SPECIFIC_PASSWORD`, `APPLE_TEAM_ID` — notarization
  credentials.

The current script runs `codesign --force --deep --options runtime
--timestamp` when an identity is set; if all notarization variables are set it
stores a temporary `notarytool` keychain profile, zips the `.app`, submits it
with `--wait`, and staples the `.app` before creating the DMG. Missing values
produce unsigned/not-notarized warnings. This is **not** the hardened
inside-out signing, final-DMG notarization/stapling, verification, cleanup, or
fail-closed flow required for production distribution in Issue #102.

### Linux (integrity, optional/future)

The current scripts create no checksum manifest, signature, or provenance
attestation. Release scripts do not create AppImage output. Verifiable
checksums/provenance are deferred in Issue #102.

## 5. Verification commands

Run the same gates as CI before contributing (see
[AGENTS.md](../AGENTS.md) and [developer/DEVELOPMENT.md](developer/DEVELOPMENT.md)):

```bash
go run ./cmd/gooslint .
GOOS=windows CGO_ENABLED=0 go build ./...
GOOS=darwin CGO_ENABLED=0 go build ./...
test -z "$(gofmt -l .)"
go vet -tags webkit2_41 ./...
staticcheck ./...
govulncheck ./...
go test -race -tags webkit2_41 ./...
go run ./cmd/doccheck .

cd frontend
npm ci
npm test
npm audit --audit-level=high
npm run build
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
