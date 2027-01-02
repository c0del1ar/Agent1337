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

- Go **1.27.5** or newer. CI reads the patch version from [go.mod](../../go.mod).
- Node.js **22** with npm (CI).
- Wails CLI v3.2.0 and GTK4 with WebKitGTK 6.0 on Ubuntu 24.04.
- Install the pinned CLI with `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0`.
- Use `bash build/check-bindings.sh gtk3` and `-tags gtk3` on Ubuntu 22.04.

## 2. Repository setup

```bash
git clone git@github.com:c0del1ar/Agent1337.git
cd Agent1337
cd frontend && npm ci && cd ..
```

`main.go` embeds `all:frontend/dist`. Run `bash build/check-bindings.sh` to
compare clean generator output against the committed TypeScript files. This
also prepares a placeholder for static checks on a fresh checkout.

## 3. Wails, Go, and frontend workflow

- `wails3 dev` starts the backend and the loopback Vite dev server.
- `wails3 build` generates interfaces, runs TypeScript and Vite, then embeds the
  production frontend. Review generated changes before committing them.
- Backend Wails bindings live in `app.go` (App/Deps/NewApp),
  `app_lifecycle.go` (startup/shutdown/event sink), and the per-domain
  `*_binding.go` files. The frontend talks only through
  `frontend/src/lib/wails.ts`; events are consumed with `onEvent` there. Do
  not import generated services directly from components.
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

GTK4 is the default Linux build. For GTK3 add `-tags gtk3` to tests.

```bash
go test -race ./...
```

Useful targeted forms:

```bash
go test -race ./internal/gateway/...
go test -race -run TestName ./...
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

[CI](../../.github/workflows/ci.yml) covers main and the integration branch.
The lint job checks filenames, links, formatting, cross-builds, vet,
staticcheck and govulncheck. The frontend job checks generated contracts,
runs npm tests and audit, then uploads a build keyed by commit and run.
The cache fallback uses the same key. Each backend checks the commit
marker before embedding assets. The matrix runs race tests, a production
build and the embedded HTML test on Ubuntu 24.04, Ubuntu 22.04, Windows
and macOS. Ubuntu 22.04 also checks the GTK3 generator output. macOS
starts the native executable in a temporary workspace.

See [BUILDING.md](../BUILDING.md) for commands and packaging requirements.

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
