# Agent guide

Repo conventions consumed by the engineering skills (triage, to-tickets, to-spec, wayfinder, domain-modeling).

## Agent skills

### Issue tracker

Issues and specs live as GitHub issues on `c0del1ar/Agent1337`, driven by the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels

The five canonical triage roles use their default label strings (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`). See `docs/agents/triage-labels.md`.

### Domain docs

Single-context layout — one `GLOSSARY.md` plus `docs/adr/` at the repo root. See `docs/agents/domain.md`.

## Testing & CI parity

Every change must match the checks in `.github/workflows/ci.yml` so tests that pass locally never fail on GitHub Actions (Ubuntu 24.04 GTK4, Ubuntu 22.04 GTK3, Windows and macOS).

### Pre-push checks

Run the full CI gate before pushing (create a placeholder `frontend/dist/index.html` if `frontend/dist` is absent so `go:embed` compiles):

- Cross-platform gates (full module): `go run ./cmd/gooslint .`, `GOOS=windows CGO_ENABLED=0 go build ./...`, and `GOOS=darwin CGO_ENABLED=0 go build -tags purego ./...`.
- Formatting & static analysis: `test -z "$(gofmt -l .)"`, `go vet ./...`, `staticcheck ./...`, and `govulncheck ./...`.
- Run `go test -race ./...` and `go build -tags production ./...` with the real frontend bundle. On GTK3 use `-tags gtk3` for tests and `-tags production,gtk3` for the build.
- Use Wails CLI v3.2.0 and run `bash build/check-bindings.sh` before the frontend checks. Pass `gtk3` on Ubuntu 22.04. Regenerate intentional changes with `wails3 build` and commit the corresponding `frontend/bindings` diff.
- Frontend (`frontend/`): `npm ci`, `npm test`, `npm audit --audit-level=high`, and `npm run build`.
- Documentation links: `go run ./cmd/doccheck .`.

### Cross-OS & runner parity rules

- **Isolate host state**: Clear `PATH`, `HOME`, `USERPROFILE`, `ProgramFiles`, `ProgramFiles(x86)`, `LocalAppData`, and stub OS-specific candidate hooks in unit tests so GitHub runners with preinstalled Chrome/Edge/Firefox never leak into detection tests.
- **Normalize Windows paths & binaries**: Use OS-specific executable names (`*.exe` on Windows), resolve paths with `filepath.EvalSymlinks` before equality checks (Windows 8.3 short paths like `RUNNER~1`), and encode file paths into JSON strings with `fmt.Sprintf("%q", p)` or `json.Marshal` so backslashes stay valid JSON.
- **Give browser tests Windows headroom & clean teardown**: Set `timeout_ms` to at least `15000`–`20000` for headless browser tests under `-race`, and clean temporary browser profile dirs with a brief `os.RemoveAll` retry after `Shutdown()` so exiting helper processes never fail `t.TempDir()` cleanup.
- **Sync error assertions**: When changing user-facing or tool error strings, search and update every matching test assertion in the same change — including E2E tests that skip when a browser binary is absent locally.
- **Eliminate async races**: Await background workers/goroutines (`waitAgentTerminal` or explicit completion signals) and guard shared mock/script state with mutexes before reading test assertions.
- **Go filename constraints**: `*_GOOS.go` / `*_GOOS_GOARCH.go` is for genuine platform-specific implementations; `*_GOOS_test.go` without an explicit matching `//go:build` is banned because Go silently skips it on other OSes. Platform-specific tests use a neutral filename + explicit `//go:build`; an explicit build tag does not cancel an implicit filename suffix. Run `go run ./cmd/gooslint .` plus both full-module `GOOS` builds above.
- **Shared test helpers**: E2E/gateway/taskmgr tests use `internal/testutil.WaitTerminal`, `WaitTerminalAny` (failure-asserting tests only), and `AuditHasEvent`/`AuditHasEventForTool` instead of local polling loops or substring audit checks.
