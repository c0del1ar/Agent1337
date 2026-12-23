# Local data, privacy expectations, and troubleshooting

## Where local data lives

Default workspace: `~/Agent1337` (override with `AGENT1337_WORKSPACE`).

| Path | Contents |
|---|---|
| `<workspace>/app.db` | SQLite database: conversations, messages, tasks/results/logs, artifacts metadata, agents, runs, assets, findings, evidence links, report history, audit mirror, and **settings** |
| `<workspace>/audit/` | Append-only monthly JSONL audit files (central; plus DB mirror) |
| `<workspace>/Results/` | Task workdirs and generated artifacts |
| `<workspace>/Attachments/` | App-managed attachment/MCP spill/captured screenshot storage where applicable |
| `<workspace>/logs/` | Application logs (`app.log`) |
| `<workspace>/Projects/` | Managed project folders (each project has its own data/report layout) |
| `<workspace>/browser-profile/<family>/` | Persistent browser profiles containing platform login cookies (mode `0700`) |
| `<workspace>/.skills/` | Seeded/custom skills |
| `<workspace>/wordlists/` | Operator-placed managed wordlists (`wl:<name>`) |
| `<workspace>/proxy-ca/` | Per-project local proxy CA material where used |

Project-scoped results, reports, and attachment references can live in a
ported/registered project folder. The database and audit remain central in
the main workspace; projects are data roots, not separate databases.

## Storage and privacy expectations

- **No global encryption-at-rest claim.** The SQLite database and settings are
  stored locally in plaintext form. Sensitive values stored there include the
  provider API key, custom-provider keys, HackerOne token, and MCP server
  env/header values. Protect the workspace directory with OS file permissions
  and backups.
- **Provider API keys** are masked in the UI, sent as Bearer tokens to the
  configured provider endpoint, never logged, and never written to the audit
  trail.
- **HackerOne token / MCP env/headers** are stored in local settings, masked
  in UI, and excluded from audit. MCP subprocesses receive only an env
  allowlist named in their config; provider keys do not leak to MCP servers.
- **Browser login cookies** persist on disk in the browser profile directory;
  the app never reads, logs, or audits cookie values, and credentials are
  typed by you in a visible login window. Treat the profile as sensitive.
- **Attachments** reference the selected file on disk (not a full copy); the
  workspace database records its path/hash/metadata. Moving or deleting the
  original file breaks later references. Attachment content is not sent to
  the model, except explicitly attached images (vision).
- **What is sent to the LLM provider:** chat text, tool manifests, task
  summaries, compacted-history summaries, and vision images you explicitly
  attach. Never sent: attachment file contents (other than attached images),
  raw logs, absolute paths, MCP env values, and API keys.
- **Audit trail:** append-only and central; records tool calls/rejections,
  policy/scope blocks, approvals, mode changes, settings changes, provider
  tests, MCP calls, browser login actions, agent events, workspace/playbook
  changes, and report exports. Secret-shaped keys are redacted centrally.
- **Audit export** (Settings → Privacy & Audit) writes a copy to a path you
  choose; audit is never uploaded by the app.
- **Network activity** only happens through tools/browser/provider/MCP you
  configure or invoke; Agent1337 is local-first, not a hosted service.

## Private / ephemeral sessions

- Private sessions run normally while active but are not saved. Closing the
  session, or the next startup/shutdown, purges conversation messages, tasks
  and results/logs/artifacts, traffic/compaction/exploration state, temporary
  browser profile/screenshots, and task workdirs.
- Approvals, gateway policy, and audit still apply. Original files you
  attached are not deleted (they are user-owned disk files).
- Private sessions do not inject project instructions (`AGENTS.md`/
  `CLAUDE.md`) or the skills index.

## Troubleshooting

- **Verbose logs:** launch with `AGENT1337_DEBUG=1`; logs go to stderr and
  `<workspace>/logs/app.log`.
- **Go build/test fails on Linux:** install `pkg-config`, `libgtk-3-dev`, and
  `libwebkit2gtk-4.1-dev`, use the `webkit2_41` build tag, and ensure
  `frontend/dist/index.html` exists (placeholder is enough for Go static
  checks).
- **Provider activation / connection test fails:** verify the key, endpoint
  reachability, and model name. Custom providers may need an explicit model
  when `/models` is unavailable. Errors are shown with secrets redacted.
- **No supported browser found:** install a supported Chromium-family or
  Firefox-family browser. The app never downloads one. For `web_crawl`, set
  `AGENT1337_CHROMIUM` (see [../BUILDING.md](../BUILDING.md) §6) and remember
  it is CDP-only.
- **Browser session expired / “call browser_open first”:** sessions are
  memory-only with an idle TTL; reopen the browser session. A browser or
  headless-mode change also closes sessions.
- **Stuck task waiting for approval:** check the Approval Inbox (`Ctrl/Cmd+G`)
  or **Operations → Approvals**. Timeouts auto-deny; you can deny and re-plan.
- **Tool reports missing binary:** Library → Tools shows binary availability;
  install the required program or choose an available alternative tool.
- **MCP server fails to connect:** use Settings → MCP Servers diagnostics/test/
  restart; verify transport command/URL and env/headers. Wedged servers are
  killed on timeout and respawned lazily.
- **Scope-blocked output:** confirm the project's Authorized Scope entries,
  exclusions, and effective Bug Hunting mode. Observed assets are not
  automatically authorized; add targets explicitly only when you are
  authorized to test them.
- **Reset/replace data:** stop the app and move/rename the workspace (or back
  up `app.db` plus `audit/` and project folders) before changing anything.
  Removing a project from the registry preserves its folder.

For reporting issues, see [../../CONTRIBUTING.md](../../CONTRIBUTING.md) and
[../../docs/agents/issue-tracker.md](../agents/issue-tracker.md).
