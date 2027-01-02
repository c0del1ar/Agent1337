# Contributing to Agent1337

Thanks for helping improve Agent1337. This repository is a local-first desktop
security workstation: changes must preserve its security and architecture
contracts, especially the gateway choke point described in
[DESIGN/SECURITY.md](DESIGN/SECURITY.md) and the dependency rules in
[DESIGN/ARCHITECTURE.md](DESIGN/ARCHITECTURE.md).

## Before you start

- Read [AGENTS.md](AGENTS.md), [GLOSSARY.md](GLOSSARY.md), and the relevant
  files under [DESIGN/](DESIGN/README.md).
- Check architecture decisions in [docs/adr/](docs/adr/). If a change conflicts
  with an ADR, surface it explicitly rather than silently overriding it.
- Issues and specs are tracked as GitHub issues on `c0del1ar/Agent1337`; see
  [docs/agents/issue-tracker.md](docs/agents/issue-tracker.md) for the `gh`
  conventions and [docs/agents/triage-labels.md](docs/agents/triage-labels.md)
  for triage labels.
- Use the shared vocabulary from [GLOSSARY.md](GLOSSARY.md) in issue titles,
  proposals, tests, and documentation.

## Development workflow

1. Start from the latest `main`.
2. Create a focused branch for your change.
3. Make the change with tests and documentation updates in the same branch.
4. Run the local checks matching CI (see below).
5. Open a pull request describing the problem, the approach, user-visible
   behavior, test evidence, and any documentation or security-contract impact.

See [docs/developer/DEVELOPMENT.md](docs/developer/DEVELOPMENT.md) for
prerequisites, Wails/Go/frontend commands, test commands, and the exact CI
gate.

## Change expectations

- **Do not bypass the gateway.** Anything the model can trigger goes through
  `gateway.Execute`; playbooks are no exception. Preserve validation, deny
  lists, autonomy modes, gates, scope enforcement, and audit.
- **Do not leak raw tool output to the model.** Use `SummarySpec` and bounded
  summaries as documented in [DESIGN/TOOLS.md](DESIGN/TOOLS.md).
- **Keep the frontend behind `frontend/src/lib/wails.ts`.** Components must not
  import generated Wails services or the runtime directly. Use Wails CLI v3.2.0. Run
  `wails3 build` after changing an exported service and commit the generated
  bindings with their callers. See [the build guide](docs/BUILDING.md) for GTK3.
- **Respect platform constraints.** Use `go run ./cmd/gooslint .` and
  full-module Windows/Darwin cross-compiles for platform-sensitive changes.
  Remember that a `_GOOS` filename suffix is an implicit build constraint.
- **Sync user-facing error strings and tests** in the same change, including
  E2E tests that skip when a local browser binary is absent.
- **Isolate host state in tests.** Follow the cross-OS/runner parity rules in
  `AGENTS.md` (clear `PATH`/`HOME`/Windows vars, stub OS-specific hooks,
  normalize paths, and clean up temporary browser profiles).
- **Never commit secrets**, certificates, `.pfx`/`.p12` files, API keys,
  tokens, or generated signing material. Also do not commit capture sets or
  profile data that contain personal targets or workspace details.
- **Documentation is part of the change.** Update user/developer docs and
  local links when behavior, configuration, or build/release steps change.
  Run `go run ./cmd/doccheck .`.
- **Legal wording is not changed casually.** `EULA-NOTICE.md` is intentionally
  Indonesian; substantive legal changes require explicit maintainer approval.

## Local checks (CI parity)

Run the checks from the project root after installing the
[platform dependencies](docs/BUILDING.md). The generator check prepares
the embed placeholder. Build the real assets before running the Go suite.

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

`staticcheck` and `govulncheck` are installed by CI with
`go install ...@latest`; install them locally or use equivalent versions.
Scheduled/manual fuzzing lives in `.github/workflows/fuzz.yml`; regression
seeds under `testdata/fuzz` are replayed by the normal `go test` suite.

## Pull request hygiene

- Keep pull requests focused; split unrelated refactors.
- Describe verification commands and actual results; do not claim a check
  passed unless it was run.
- Do not modify release scripts, gateway policy, provider behavior, MCP
  behavior, or database behavior as part of a documentation-only change.
- Do not commit or push generated binaries, build outputs, or personal
  workspace data.
