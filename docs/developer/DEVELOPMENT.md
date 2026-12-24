# Developer guide

This guide covers the development environment, Wails/Go/frontend workflow,
tests, and the actual CI checks. For architecture, security invariants, and
tool authoring, follow the links instead of duplicating them:

- [DESIGN/ARCHITECTURE.md](../../DESIGN/ARCHITECTURE.md) — module map,
  dependency rules, run loop, events, data model.
- [DESIGN/SECURITY.md](../../DESIGN/SECURITY.md) — invariants every change
  must preserve.
- [DESIGN/TOOLS.md](../../DESIGN/TOOLS.md) — manifest anatomy, chaining,
  output design, binary wrappers, and tool checklist.
- [docs/adr/](../adr/) — architecture decision records.
- [AGENTS.md](../../AGENTS.md) — engineering-agent instructions and
  cross-worker parity rules.

## 1. Prerequisites

Verified versions and platform packages are documented in
[BUILDING.md](../BUILDING.md) §1. In short:

- Go **1.27.0** (`go.mod`; CI uses Go 1.27).
- Node.js **22** with npm (CI).
- Wails CLI v2 **v2.16.0** (`github.com/wailsapp/wails/v2/cmd/wails@v2.16.0`).
- Linux desktop build/test packages: `pkg-config`, `libgtk-3-dev`,
  `libwebkit2gtk-4.1-dev`. The `webkit2_41` build tag is set in `wails.json`.
- Optional QA tools: `staticcheck`, `govulncheck`, `gofmt` (from Go).

Install the Wails CLI:

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.16.0
```

## 2. Repository setup

```bash
git clone git@github.com:c0del1ar/Agent1337.git
cd Agent1337
cd frontend && npm ci && cd ..
```

`main.go` embeds `all:frontend/dist`. Wails builds the frontend
(`npm run build` in `wails.json`), but `go vet`, `staticcheck`,
`govulncheck`, and the Go test suite still need the embed directory to exist.
Create a placeholder when you only run Go checks:

```bash
mkdir -p frontend/dist
printf '<!doctype html><title>placeholder</title>' > frontend/dist/index.html
```

## 3. Wails, Go, and frontend workflow

- `wails dev` — runs the Wails development loop: Go backend plus the frontend
  dev server with hot reload.
- `wails build` — builds the desktop binary using `wails.json`
  (`frontend:build` runs `npm run build`; `build:tags` is `webkit2_41`).
- Backend Wails bindings live in `app.go` (App/Deps/NewApp),
  `app_lifecycle.go` (startup/shutdown/event sink), and the per-domain
  `*_binding.go` files. The frontend talks only through
  `frontend/src/lib/wails.ts`; events are consumed with `onEvent` there. Do
  not call `window.go` directly from components.
- Backend packages follow the dependency rules in
  [DESIGN/ARCHITECTURE.md](../../DESIGN/ARCHITECTURE.md). In particular:
  `agent → gateway → taskmgr/registry/tools`; tools never import
  `store`/`taskmgr`/`gateway`; gateway never imports `agent` or `mcp`.
- Tool definitions belong in `internal/tools` and must be registered; follow
  the checklist in [DESIGN/TOOLS.md](../../DESIGN/TOOLS.md) §6.
- Platform-specific implementation files use `_GOOS.go` / `_GOOS_GOARCH.go`
  names; tests must not carry implicit GOOS suffixes. Use a neutral test
  filename plus an explicit `//go:build` constraint. Run
  `go run ./cmd/gooslint .` and both full-module cross-compiles for any
  platform-sensitive change.

## 4. Tests

### Go backend

On Linux, include the WebKitGTK tag:

```bash
go test -race -tags webkit2_41 ./...
```

Useful targeted forms:

```bash
go test -race -tags webkit2_41 ./internal/gateway/...
go test -race -tags webkit2_41 -run TestName ./...
```

Use `-count=1` to bypass test caching when needed. The suite includes unit
tests, E2E/gateway tests, scope-bypass tests, and fuzz regression seeds from
`testdata/fuzz`. Some browser E2E tests skip when a local browser binary is
absent; see `AGENTS.md` for runner-parity rules and shared test helpers in
`internal/testutil` (`WaitTerminal`, `WaitTerminalAny`, `AuditHasEvent`,
`AuditHasEventForTool`).

### Frontend

```bash
cd frontend
npm test        # vitest run
npm run build   # tsc && vite build
npm audit --audit-level=high
```

Component tests live under `frontend/src/test/` and use Vitest with jsdom and
Testing Library.

### Fuzzing

Weekly scheduled and manual fuzz runs live in
`.github/workflows/fuzz.yml`. Fuzz regression seeds in `testdata/fuzz` are
replayed automatically by the normal Go test suite in CI.

## 5. CI checks

`ci.yml` runs on pushes to `main` and on pull requests targeting `main`.
`v*` tags trigger `release.yml` instead (see [BUILDING.md](../BUILDING.md)).

### `lint` job (`ubuntu-22.04`)

1. `go run ./cmd/doccheck .` — verifies local relative Markdown and image
   references (external URLs are ignored; no network access).
2. Creates a placeholder `frontend/dist/index.html` for the Go embed target.
3. `go run ./cmd/gooslint .`
4. `GOOS=windows CGO_ENABLED=0 go build ./...`
5. `GOOS=darwin CGO_ENABLED=0 go build ./...`
6. Linux WebView dependencies installed:
   `pkg-config`, `libgtk-3-dev`, `libwebkit2gtk-4.1-dev`
7. `test -z "$(gofmt -l .)"`
8. `go vet -tags webkit2_41 ./...`
9. `staticcheck ./...` (installed via `go install ...@latest`)
10. `govulncheck ./...` (installed via `go install ...@latest`)

### `frontend` job (`ubuntu-latest`)

1. `npm ci`
2. `npm test` (Vitest)
3. `npm audit --audit-level=high`
4. `npm run build` (TypeScript check + Vite build)
5. Upload `frontend/dist/` as the `frontend-dist` artifact (1-day retention).
   If artifact storage quota is unavailable, `frontend/dist/` is saved to
   Actions cache as a fallback for the backend jobs.

### `backend` job (`ubuntu-22.04`, `windows-latest`)

Depends on both `lint` and `frontend` (`needs: [lint, frontend]`), with
`fail-fast: true` so one platform failure cancels the sibling runner.

1. Download the `frontend-dist` artifact into `frontend/dist/` (or restore the
   cache fallback if artifact download fails) and verify
   `frontend/dist/index.html` exists; Linux installs WebView dependencies.
2. `go test -race -tags webkit2_41 ./...`
3. `go build -tags webkit2_41 ./...`

### Other workflows

- `.github/workflows/fuzz.yml` — scheduled/manual fuzz smoke.
- `.github/workflows/release.yml` — tag/manual release build; current release
  and signing limitations are documented in [BUILDING.md](../BUILDING.md).
- `.github/workflows/cleanup-artifacts.yml` — manual GitHub Actions artifact
  cleanup (dry-run by default; never touches Releases).

## 6. Contribution workflow

See [CONTRIBUTING.md](../../CONTRIBUTING.md) for the full checklist. In brief:

1. Pick or create a GitHub issue (use `gh`; see
   [docs/agents/issue-tracker.md](../agents/issue-tracker.md)).
2. Branch from latest `main`.
3. Implement the change with tests and docs.
4. Run the CI-parity checks locally, including `go run ./cmd/doccheck .`.
5. Open a pull request with problem, approach, user-visible behavior, tests,
   and documentation/security-contract impact.
6. Address review feedback; CI must pass before merge.

Do not commit secrets, certificates, personal workspace data, or generated
binaries.
