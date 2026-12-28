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

- **No global encryption-at-rest claim.** The SQLite database is not encrypted
  as a whole: conversations, tasks, artifacts metadata, and non-secret
  settings remain normal local data. Secret settings (`provider.api_key`,
  `provider.custom` including custom-provider keys, `mcp.servers`,
  `programs.hackerone.token`, `mcp.oauth.*`, `programs.auth.*`) use
  AES-256-GCM encryption at rest. The encryption key is stored in the
  operating system's keyring when available, with a local key-file fallback
  (`<workspace>/.agent1337.key`, mode `0600`); legacy plaintext secret values
  are sealed when the workspace opens. Protect the workspace directory, key
  file, and backups with OS file permissions.
- **Provider API keys** are masked in the UI, encrypted in local settings, and
  sent to the configured provider endpoint as an HTTP `Authorization: Bearer`
  header. Provider HTTP requests reject redirects so credentials are not
  forwarded to another location. The active key is not part of the model
  prompt or JSON message body, is never logged, and is never written to the
  audit trail or error text.
- **HackerOne token / MCP env/headers** are encrypted in local settings,
  masked in UI, and excluded from audit. MCP server env/header values are
  configuration, not model context: they are not included in model prompts or
  tool manifests, and MCP subprocesses receive only the env allowlist named in
  their config; provider keys do not leak to MCP servers. MCP tool output can
  still reach model context as normal bounded tool results.
- **Browser login cookies** persist on disk in the browser profile directory;
  the app never reads, logs, or audits cookie values, and credentials are
  typed by you in a visible login window. Treat the profile as sensitive.
- **Attachments** reference the selected file on disk (not a full copy); the
  workspace database records its path/hash/metadata. Moving or deleting the
  original file breaks later references. The context builder introduces
  attachments to the model by filename and metadata rather than embedding full
  file contents as message text, but tools may read attachments and their
  bounded summaries/samples/results can enter model context. Explicitly
  attached images are sent to the configured model provider as vision content.
- **Audit trail:** append-only and central; records tool calls/rejections,
  policy/scope blocks, approvals, mode changes, settings changes, provider
  tests, MCP calls, browser login actions, agent events, workspace/playbook
  changes, and report exports. Secret-shaped keys are redacted centrally.
- **Audit export** (Settings → Security & Privacy) writes a copy to a path you
  choose; audit is never uploaded by the app.
- **Network activity** only happens through tools/browser/provider/MCP you
  configure or invoke; Agent1337 is local-first, not a hosted service.

## What is sent to the LLM provider

The HTTP request body to the configured provider is a chat-completion request
containing the assembled conversation context and tool definitions:

- **Conversation context / request body:** system prompt and mode/scope
  instructions, skills index (names/descriptions), `AGENTS.md`/`CLAUDE.md`
  project instruction content and their path headers when present,
  per-conversation todo list, task ledger (task IDs, tool names, statuses,
  counters, artifact names), conversation history, compacted-history
  summaries, the current user message, attachment metadata, and bounded tool
  results (`SummarySpec` fields, samples, notes, artifact metadata, and
  errors).
- **User-provided chat content:** messages you type or paste are sent to the
  provider, including any absolute filesystem paths you type. Paths typed by
  the user in chat are also explicitly echoed in the current user message as
  authorized paths for the model.
- **Application-generated context and metadata:** mode/scope blocks, task
  ledger entries, todo items, skills index, attachment filenames/sizes/line
  counts, and compacted summaries are generated from your local state. The
  context builder does not unconditionally inject the full local workspace path
  into every request; paths can still reach the provider when part of user
  text, project instruction file headers, tool results (for example
  `workspace_info` returns the workspace path when the model calls it), or
  tool output.
- **Tool definitions and results:** tool manifests (names, descriptions,
  parameter schemas) accompany the request. Tool results are bounded
  `SummarySpec` payloads; tool-specific fields/notes/samples can include
  output such as bounded shell `stdout`/`stderr` tails, scan samples, or
  finding details derived from targets and attachments. Full raw task log
  tables and full raw log files are not attached automatically by the context
  builder.
- **Vision images:** images you explicitly attach are read from disk and sent
  to the configured provider as base64 `image_url` content for vision
  analysis.
- **Compaction:** when older history is compacted, a transcript of the dropped
  messages (and the previous summary) is sent to the same provider to produce
  the summary that later enters model context.

Not sent in the model prompt or JSON message body: the active provider API key
(sent only in the HTTP `Authorization` header to the configured endpoint), MCP
server env/header secret values, HackerOne token values, and browser cookie
values. Secret settings remain encrypted in SQLite as described above; the
database as a whole still lacks a global encryption-at-rest guarantee.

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
- **Provider activation / Test endpoint fails:** verify the key, endpoint
  reachability, and model name. `401`/`403`, HTTP redirects, timeouts, server
  errors, and malformed responses block activation. Only an endpoint that
  genuinely does not implement `/models` (`404`/`405`/`501`) offers manual
  model confirmation; the resulting route is marked **Active · not verified**.
  Errors are shown with secrets redacted and classified recovery guidance.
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
- **MCP server fails to connect:** use Settings → Connections diagnostics/test/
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
