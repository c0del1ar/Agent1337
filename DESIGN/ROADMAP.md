# ROADMAP — milestone status and verified backlog

This document replaces the previous `NEXT-MILESTONE` roadmap, which is retained only in Git history. Status labels
distinguish **Completed**, **In progress**, **Planned**, **Deferred**, and
**Unverified**. Only items marked Completed have been verified against the
repository and issue tracker for this documentation pass.

## Milestone status

| Milestone | Status | Evidence / notes |
|---|---|---|
| F.1 | Completed | Accepted complete. |
| F.2 — Cross-platform integrity & Go contract hardening | Completed | GitHub issues #85 and #86 are closed; PR #101 is merged. Repository contains `cmd/gooslint`, full-module Windows/Darwin cross-compile steps in `.github/workflows/ci.yml`, shared `internal/testutil` helpers, and shared `internal/tools/urls.go` param readers. |
| F.3 — Trusted release signing & distribution readiness | Deferred | Tracked in GitHub Issue #102 (open). Windows Authenticode hardening, macOS Developer ID/notarization, Linux checksums/provenance, fail-closed release preflight, and asset allowlisting are **not** implemented as a production capability. Live signed release validation remains unperformed. |
| F.4 — Installation, upgrade, backup/restore, recovery reliability | Planned | Not implemented by F.5. No installer upgrade system, automatic backup/restore flow, or recovery automation is claimed. |
| F.5 — Documentation consolidation | Current | This documentation restructuring milestone: information architecture, corrections, screenshot curation, ADR renumbering, link checker. |

## Release distribution status (verified 2026-12-23)

- The latest GitHub Release tag `v1.0.0` has **no attached assets**.
- The earlier `v0.1.0-beta` release includes unsigned build artifacts
  (Linux tar.gz/.deb, Windows installer/exe/zip, macOS DMG) plus seed files
  produced by the current release scripts.
- The current release workflow (`.github/workflows/release.yml`) installs
  Garble but the release scripts do not invoke it; the scripts run
  `wails build -ldflags "-s -w" -trimpath` and write the literal seed marker
  `standard-release`. Do not represent Garble obfuscation, reproducible
  builds, AppImage output, or trusted signing as current capabilities.
- Production signing, notarization, provenance, fail-closed release behavior,
  and final distribution verification remain deferred in Issue #102.

## Completed engineering tranches (historical record)

The original feature waves are implemented and shipped on `main`. Individual
tool metadata is sourced from the registry manifests and the in-app Tools
catalog rather than this document. Completed areas include:

- **Core runtime** — Wails desktop shell, chat streaming, parallel tool calls,
  task chaining (`task:<id>`), Continue from partial responses, message queueing,
  multi-agent workers with per-agent cancel, context compaction, persistent
  per-conversation todo list (`todo_read`/`todo_write`), and `ask_user`.
- **Safety and policy** — autonomy modes (`plan`/`cautious`/`standard`/`full`),
  global per-tool and path deny lists, approval gates, native-first redirects,
  offense-class scope gating, scope guard, append-only central audit trail,
  and private/ephemeral sessions.
- **Tool breadth** — discovery, OSINT, service, web, shell, binary/RE,
  hardening, threat-analysis, offensive-depth, and defensive-depth families,
  including fixed-corpus verification tools, binary wrappers, and IPv6 support.
- **Context** — `AGENTS.md`/`CLAUDE.md` injection, `.skills/` progressive
  disclosure, bundled bug-hunting skills, and attachment/mention handling.
- **Integrations** — MCP stdio/streamable-HTTP/legacy SSE with bearer and
  OAuth flows, provider presets and custom OpenAI-compatible providers.
- **Workflows** — saved Playbooks, project Workspaces, project context,
  Authorized Scope and Bug Hunting Platform mode, HackerOne scope sync,
  report history and comparison, task/conversation/project HTML reports,
  findings/evidence/assets, Workbench, and STIX 2.1 export.
- **Platform depth** — browser session automation (Chromium/CDP and
  Firefox/WebDriver BiDi), platform login windows, credential-exposure
  detection, TLS/PE/SMB/pcap analysis depth, ARM64 disassembly, and STIX.
- **Design system** — Phantom Purple visual system completed through Stage E
  (see [PHANTOM_PURPLE_V2.md](PHANTOM_PURPLE_V2.md)).

## Verified backlog and candidate work

These are **not** committed deliveries. Prioritize them before starting new
work; re-open or create a GitHub issue before implementation.

### 1. F.3 distribution hardening (deferred, Issue #102)

Requirements tracked in Issue #102: Authenticode validation/signing/verifying,
macOS inside-out signing and final-DMG notarization/stapling, Linux SHA-256
manifests/provenance, fail-closed production releases, secret hygiene, and
explicit distributable-asset allowlisting. Certificate acquisition and GitHub
Secrets configuration are separate operator tasks.

### 2. Updater (deferred, needs distribution infrastructure)

Only meaningful once signed release artifacts and a trusted version manifest
exist. Sketch: GitHub Releases + version manifest + signed checksums, an
in-app “check for updates” binding, and diff or full-binary replacement with
rollback. Deferred until the app is actually distributed; do not introduce an
updater as part of F.3 or F.4 without a separate decision.

### 3. F.4 installation/recovery reliability (planned)

Planned scope: installation, upgrade, backup/restore, and recovery
reliability. Not implemented in the current tree; any design work should
preserve the local-first workspace layout and existing recovery behavior.

### 4. Tool breadth candidates (uncommitted)

New tools are manifest work — see [TOOLS.md](TOOLS.md) §6 for the checklist.
One concrete candidate from the prior backlog:

- **SMB session/user enumeration** — `NetrSessionEnum` (opnum 12) and
  `NetrConnectionEnum` (opnum 9) over the existing srvsvc transport to name
  connected users and sources.

### 5. Documentation follow-ups (known, not silently resolved)

- `EULA-NOTICE.md` states the software can scan any target “without technical
  restrictions”; this conflicts with the implemented gateway, authorization,
  scope, and approval controls. Flagged for maintainer/legal review. No
  substantive legal wording was changed during F.5.
- The release workflow step named “Obfuscated release build + packaging
  (garble + seed)” does not actually invoke Garble, and the release scripts
  write a literal seed marker. This release-engineering discrepancy is
  flagged for separate follow-up; F.5 is documentation-only and does not
  modify release scripts or workflow behavior.

## Explicitly rejected / out of scope

- Per-project audit trails (audit stays central and append-only — see
  [SECURITY.md](SECURITY.md) §6).
- Model-facing MCP resources auto-injection (resources enter the context only
  through explicit user attachment — see [SECURITY.md](SECURITY.md) §4).
- Multi-DB workspaces (one app, one DB; projects are data roots).
- C2 infrastructure, real malware authoring, phishing kits, and targeting
  outside user-designated scope — see [SECURITY.md](SECURITY.md) §8.
- Agent execution of generated delivery payloads — see ADR 0002.
- Agent-chosen arbitrary remote command execution — see ADR 0006.
