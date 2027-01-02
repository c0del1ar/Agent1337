# Agent1337

**A local-first desktop security investigation workstation.** Agent1337 pairs
an LLM co-pilot with deterministic Go execution tools: the model proposes
work, while tool execution, scope enforcement, approval gates, and auditing
remain under Go control.

> **LLM proposes, Go disposes.**

Every model tool call passes a single Go gateway that validates parameters,
enforces autonomy modes, per-tool and path deny lists, risk gates, and loaded
program scope, and writes security-relevant acts to an append-only audit
trail. Raw tool output does not reach the model; the model sees bounded
summaries and the task ledger.

## Core operating philosophy

- **Deterministic execution in Go.** The model cannot reach the network,
  filesystem, or shell except through `gateway.Execute`.
- **Scope and authorization stay explicit.** A project is storage and
  organization, not authorization. Authorized Scope is loaded per project;
  observed assets do not automatically become authorized targets.
- **Approvals are visible and mode-dependent.** Ordinary high-risk/gated calls
  may park as pending approvals depending on the selected autonomy mode
  (`standard`/`cautious` can require approval; Full Access can skip ordinary
  confirmation gates). Full Access never bypasses deny lists, path deny lists,
  the scope guard, or offensive-class gates: offensive-class tools still
  require loaded scope and explicit approval in every mode.
- **Local-first evidence.** Workspaces, SQLite state, artifacts, logs, and the
  central audit trail live on your machine.

## Capabilities

- **Agent workflows** — streaming chat, parallel tool calls, task chaining,
  multi-agent workers, persistent per-conversation todos, structured
  clarification (`ask_user`), message queueing, and context compaction.
- **Autonomy and approvals** — `plan`, `cautious`, `standard`, and `full`
  modes per conversation, plus an approval inbox and per-task task drawer.
- **Security toolkit** — a built-in tool registry spanning discovery, OSINT,
  service, web, binary/RE, hardening, threat analysis, and bounded
  proof-of-crossing verification tools. Tool metadata and availability are
  sourced from the in-app Library catalog and registry manifests rather than a
  hand-maintained count.
- **Projects, context, and scope** — isolated project workspaces, project
  context (`AGENTS.md`/`CLAUDE.md`, `.skills/`), Authorized Scope with
  exclusions, HackerOne scope sync, and opt-in Bug Hunting Platform mode.
- **Browser sessions and platform interaction** — app-managed Chromium-family
  (CDP) and Firefox-family (WebDriver BiDi) sessions with persistent
  per-family profiles, visible platform login windows, and gated browser
  actions.
- **Library and integrations** — tools, saved Playbooks, MCP servers (stdio,
  streamable-HTTP, legacy SSE), provider presets, and custom OpenAI-compatible
  providers.
- **Findings and reporting** — assets, findings with evidence and retest
  history, contextual read-only Workbench, task/chat/project HTML reports,
  report history and comparison, and STIX 2.1 export.
- **Desktop shell** — tray/notifications/start-at-login support where the
  platform provides it, plus a keyboard-first compositor UI.

## Screenshots

Curated **synthetic** showcase captures (`fixture-lab.test` data, no real
targets or profile data). See the full gallery in
[docs/screenshots/README.md](docs/screenshots/README.md).

![Agent1337 Home in dark Phantom Void theme](docs/screenshots/showcase/01-home-dark.png)

*Home dark (Phantom Void).*

![Agent1337 Home in light Moonlit Lilac theme](docs/screenshots/showcase/02-home-light.png)

*Home light (Moonlit Lilac).*

## Installation and availability

**Build from source** is the verified installation path today — see
[docs/BUILDING.md](docs/BUILDING.md) and
[docs/developer/DEVELOPMENT.md](docs/developer/DEVELOPMENT.md).

This integration branch uses **Wails v3.2.0**. Run `wails3 build` after
[installing the build dependencies](docs/BUILDING.md). The migration remains
under [native platform review](docs/developer/WAILS_V3_IMPLEMENTATION_PLAN.md).

GitHub Releases status (verified 2026-12-23):

- `v1.0.0` (latest tag) has **no attached release assets**.
- `v0.1.0-beta` includes unsigned build artifacts (Linux tar.gz/.deb, Windows
  installer/exe/zip, macOS DMG) produced by earlier release scripts.
- Trusted Windows signing, macOS notarization, Linux provenance, and
  fail-closed production release behavior are **deferred** in GitHub Issue
  #102. Current release scripts do not invoke Garble and do not produce
  AppImage output; reproducible builds and signed production distribution are
  not claimed.

## Documentation

- **User documentation** — [docs/user/README.md](docs/user/README.md)
- **Developer documentation** — [docs/developer/DEVELOPMENT.md](docs/developer/DEVELOPMENT.md)
- **Building, signing, and release behavior** — [docs/BUILDING.md](docs/BUILDING.md)
- **Contributing** — [CONTRIBUTING.md](CONTRIBUTING.md)
- **Documentation index** — [docs/README.md](docs/README.md)
- **Architecture, security, tools, and design** — [DESIGN/README.md](DESIGN/README.md)
  - [Architecture](DESIGN/ARCHITECTURE.md)
  - [Security invariants](DESIGN/SECURITY.md)
  - [Tool authoring](DESIGN/TOOLS.md)
  - [Current UI entry point](DESIGN/UI.md)
  - [Roadmap and verified backlog](DESIGN/ROADMAP.md)
- **Architecture decision records** — [docs/adr/](docs/adr/)
- **Glossary** — [GLOSSARY.md](GLOSSARY.md)
- **Legal notice** — [EULA-NOTICE.md](EULA-NOTICE.md)
- **Engineering-agent instructions** — [AGENTS.md](AGENTS.md)

## Repository layout

```
app.go                  App/Deps/NewApp core for the Wails bridge
app_lifecycle.go        Wails lifecycle (startup, beforeClose, shutdown, event sink)
*_binding.go            Wails bridge per domain (settings, provider, tasks, agents,
                        conversations, chat, attachments, tools, reports, artifacts,
                        workspaces, findings, mcp, playbooks, ...)
main.go                 Startup: workspace layout, DB, logging, wiring
internal/agent          Turn loop, context assembly, compaction, multi-agent
internal/gateway        The choke point: validation, modes, deny list, gates, audit
internal/taskmgr        Task lifecycle, workers, gate decisions, runs
internal/registry       Tool manifests + execution contracts
internal/tools          Compiled-in tools
internal/llm            OpenAI-compatible streaming client
internal/mcp            MCP client: stdio + streamable-HTTP + legacy SSE
internal/browser        Browser session manager (CDP + WebDriver BiDi)
internal/programs       Per-project authorized scope and Bug Hunting mode
internal/store          SQLite (modernc.org/sqlite) + migrations
internal/audit          Append-only audit trail (monthly JSONL + DB mirror)
internal/report         HTML report renderers
frontend/               React + TypeScript compositor UI
cmd/                    Repository maintenance commands (gooslint, doccheck)
docs/                   User, developer, ADR, agent, and showcase docs
DESIGN/                 Active engineering references and historical records
```
