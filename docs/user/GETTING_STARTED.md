# Getting started and first-run setup

## Installation and availability

Building from source is the verified installation path today. Follow
[../BUILDING.md](../BUILDING.md) for prerequisites and build commands, or
[../developer/DEVELOPMENT.md](../developer/DEVELOPMENT.md) for the development
loop.

GitHub Releases status (verified 2026-12-23):

- The latest release tag `v1.0.0` has **no attached assets**.
- `v0.1.0-beta` has unsigned build artifacts (Linux `.tar.gz`/`.deb`, Windows
  installer/exe/zip, macOS DMG) produced by the current scripts.
- Trusted signing, notarization, provenance, and production release readiness
  are deferred in GitHub Issue #102. Do not assume a fully signed public
  installer exists.

## Launch and workspace layout

On first launch, Agent1337 creates a local workspace:

- Default path: `~/Agent1337`.
- Override: set `AGENT1337_WORKSPACE=/path/to/workspace` before launching.
- The database is `<workspace>/app.db`.
- Standard directories are created automatically: `audit/`, `Attachments/`,
  `Results/`, `logs/`, and `Projects/`.
- Bundled bug-hunting skills are seeded copy-once into `<workspace>/.skills/`;
  edits you make to those files are preserved on later launches.

Changing `AGENT1337_WORKSPACE` starts the app against that data root. Back up
the workspace directory while the app is closed if you need a consistent
copy.

## First-run checklist

1. **Configure a model provider.**
   Open **Settings → API & Provider**. Enter your provider API key (or add a
   custom OpenAI-compatible provider), activate/test it, and pick a model. See
   [PROVIDERS.md](PROVIDERS.md) for details and storage behavior.
2. **Create or open a project (optional but recommended).**
   Use the project controls in the sidebar or command palette. A managed
   project is created under `<workspace>/Projects/`; you can also register an
   existing folder. See [PROJECTS_AND_SCOPE.md](PROJECTS_AND_SCOPE.md).
3. **Configure Authorized Scope if your work needs it.**
   For program-scoped and offensive-class workflows, open the project's
   **Authorized Scope** panel and add targets/exclusions. Remember: a project is
   not authorization, and scope checks do not grant authorization.
4. **Start a conversation.**
   From Home, type an assessment target or use a quick workflow prompt, or open
   a new chat and describe the task. The agent proposes tool calls; the Go
   gateway validates and enforces policy.
5. **Review approvals.**
   Ordinary high-risk/gated calls may park as pending confirmations depending
   on the selected autonomy mode (`standard`/`cautious` can require approval;
   Full Access can skip ordinary confirmation gates). Offensive-class tools
   always require loaded scope and explicit approval in every mode, and deny
   lists/path deny lists remain enforced. Pending calls appear in the
   sidebar/task panel and in the approval inbox (`Ctrl/Cmd+G`). Allow or deny
   explicitly.

## Where things are

- **Home** — setup posture, target prompt, quick recon workflows, recent work.
- **Sidebar** — projects and conversations, search, private sessions.
- **Tasks & Agents / Task drawer** — live task/agent status, results, logs,
  files, detection notes.
- **Operations** — global Runs, Tasks, Agents, Approvals.
- **Library** — Tools, Playbooks, Integrations (providers/MCP).
- **Project Workspace** — Overview, Chats, Runs, Assets, Findings, Reports,
  Authorized Scope, Workbench entry.
- **Settings** — Basic, Performance, API & Provider, Shell & Security, MCP
  Servers, Bug Hunting Platform, Playbooks, Skills, Privacy & Audit, Desktop.

For exact UI behavior and shortcuts, see
[../UI_UX_BEHAVIOR_MAP.md](../UI_UX_BEHAVIOR_MAP.md).

## Environment variables

| Variable | Meaning |
|---|---|
| `AGENT1337_WORKSPACE` | Workspace data root (default `~/Agent1337`) |
| `AGENT1337_DEBUG=1` | Verbose debug logging to stderr and `logs/app.log` |
| `AGENT1337_API_KEY` | Provider API key override for the built-in Developer API when no custom provider is active (never persisted) |
| `AGENT1337_API_BASE_URL` | Development/test endpoint override (verify against current provider behavior before use in production) |
| `AGENT1337_MCP_SMOKE=1` | Opt-in MCP smoke test against the real `@modelcontextprotocol/server-everything` (downloads an npm package) |
| `AGENT1337_CHROMIUM` | Explicit Chromium path for `web_crawl` (other headless-browser lookup paths exist; see [../BUILDING.md](../BUILDING.md) §6) |
| `AGENT1337_CHROMIUM_NO_SANDBOX=1` | Disable Chromium sandbox for `web_crawl` in environments that cannot run it; weakens isolation, trusted environments only |
