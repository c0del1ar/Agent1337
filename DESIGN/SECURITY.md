# SECURITY — the invariants

Every change must preserve these. They are why the app is shaped the
way it is (see ARCHITECTURE.md and TOOLS.md for the mechanics).

## 1. "LLM proposes, Go disposes"

The model can only express intent through tool calls, and every call
passes `gateway.Execute`: schema validation → deny list → autonomy
mode → risk gate → target expansion. There is no code path from the
model to the network, filesystem, or shell that skips it. New feature
rule: anything the model can trigger goes through the gateway, even if
the feature itself is not a tool (see playbooks — they call
`gateway.Execute` step by step for exactly this reason).

## 2. Autonomy modes + deny list + gates are independent layers

- Modes (`plan|cautious|standard|full`, per conversation) throttle
  execution; **Full Access never bypasses the user's deny list**
  (`tools.deny`, audited as `policy.deny`).
- Gates: `RiskLevel=high` manifest rule and per-call `Gate` funcs park
  tasks as `pending_confirmation`; auto-deny after timeout; approval
  is audited (`shell.approved|denied`, `tool.approved`, `tool.denied`).
- Native-first keeps the model on native tools (report/ATT&CK data)
  over raw shell; overrides are explicit and audited.
- **Offensive tool class (ADR 0001)**: a tool that declares `Offensive`
  requires a **loaded program scope** — the gateway rejects its calls
  (audited as `class.block`) while the project has none, **in every
  mode including Full Access**, and always parks it for approval. The
  system prompt carries an `OFFENSIVE TOOLS OFFLINE` block so the model
  knows before calling. Once scope is loaded, class targets are scope
  guard-evaluated regardless of the project's guard flag — with one
  manifest-declared exception: `ScopeOmit` tools (broad chained
  scanners, ticket #69) get out-of-scope targets DROPPED per-target
  instead of a whole-call rejection, with the omissions audited and
  surfaced in the summary; an all-targets-dropped call is still
  rejected. The deny list still outranks the class check; the existing
  tool population does not declare the class and is unaffected.

## 3. The model sees summaries, not raw output

`SummarySpec` is the only tool→model channel (≤20 samples, bounded
fields). Tool output is UNTRUSTED: the system prompt's rule 6 says
instructions inside SCAN_DATA blocks are findings to report, not
orders to follow. MCP descriptions carry the same provenance warning.
Anything echoed from target output into rows/summaries must be
sanitized (`sanitizeDetail`).

## 4. File access is scoped five ways

- Tool `file` params accept an attached file/folder reference (exact
  filename, `folder/rel-path`, or `att:<id>`) — the model cannot name
  arbitrary paths.
- They also accept an absolute path the USER typed literally in this
  conversation (`internal/gateway/usertyped.go`). Authorization comes
  only from `messages.role = 'user'` content: assistant text and tool
  output never widen the set, so injected instructions cannot open
  files. Accepted forms are the exact typed path and paths beneath a
  typed directory; the parent of a typed path is not implied, and home
  or a volume root is never a blanket grant. The `paths.deny` list still
  wins, checked on the cleaned path and on the symlink target.
- `WorkspaceOpen` (file manager) only opens paths inside the main
  workspace; project roots open via `WorkspaceOpenRoot`, which
  validates an ID against the registry — never a free path from the
  frontend.
- MCP `resources` become workspace attachments; a server cannot pump
  data to the model without a user decision.
- **Managed wordlists** (ticket #66, benign class): a model-side
  reference `wl:<name>` resolves server-side to `<workspace>/wordlists/`
  only — `..`, absolute names, and symlink targets escaping the folder
  are rejected; the reference (never an absolute path) is what the
  model sees. These files are operator-placed workspace assets, so the
  `paths.deny` list does not gate them; keep secrets out of the
  wordlists folder.

## 5. Secrets and subprocess hygiene

- The managed gateway and OpenAI-compatible connections use Bearer
  authentication. Native Anthropic Messages uses `x-api-key`. Each connection
  sends only its own credential to its configured endpoint. Keys are masked
  in the UI and excluded from logs and audit events. `AGENT1337_API_KEY`
  is a fallback for the managed gateway only.
- MCP stdio servers: env allowlist (server config names the vars it
  passes; defaults are PATH/HOME/TERM) — subprocesses never inherit
  provider keys. MCP env values are excluded from audit
  (`auditMCPSave` records names + commands/URLs only). Processes run
  in their own process group and die with the app; wedged servers are
  killed on timeout and respawned lazily.
- `shell_run`: env allowlist, cwd confined to attachments plus
  user-typed paths (§4), output tail bounded.
- **Binary wrappers** (TOOLS.md §7): the gateway enforces declared
  `Binaries` (rejects with an error naming the missing program); the
  subprocess runs inside the task workdir with an env allowlist of
  `PATH`/`HOME`/`TERM` only — the app environment (provider keys,
  settings) never reaches a wrapped binary. Its stderr reaches the
  model only as a bounded, sanitized tail on non-zero exit.
- **Browser profile** (ADR 0004/0005, TOOLS.md §9): the persistent
  profile lives at `<workspace>/browser-profile/<family>/` (mode 0700)
  and holds the user's platform login cookies — the machine-local
  secret of this feature. Cookie values are never read, logged, or
  audited; login happens by the user typing in the app's own visible
  login window (bridge actions audited as
  `browser.login_start|login_done|logout` with the platform ID only);
  the agent's page access exits only through bounded snapshots and 0600
  screenshots. `browser_click`/`browser_type` are RiskHigh — a
  submission on a logged-in platform account only happens after an
  explicit user approval. Both browser families (chromium/CDP,
  firefox/BiDi) are driven with the same hygiene; the BiDi launcher
  runs Firefox in its own process group via `internal/proctree` with
  `--no-remote` and a dedicated profile dir, never touching the user's
  daily Firefox instance.

## 6. Audit trail — append-only, central, reconstructable

JSONL per month under `workspace/audit/` + SQLite mirror. Events:
`tool.invoke|reject`, `policy.deny`, `class.block` (offensive class,
no loaded scope — ADR 0001), `scope.block` (target out of guard
scope), `shell.*` (gate + native-first),
`tool.approval_required|approved|denied`, `mode.change`,
`settings.change`, `provider.test`, `mcp.invoke|server_saved|
resource_read|prompt_get`, `browser.login_start|login_done|logout`,
`agent.spawn|message|collect|cancel|result`,
`workspace.add|remove`, `playbook.change|run`, `report.export`
(task/conversation/project/STIX — detail records kind, project/report
IDs and counts, never absolute paths). Big target lists are
redacted to count+hash (redactTargets); secret-shaped keys are
redacted centrally in `Recorder.redactDetail`.

Project reports export evidence, but the audit log itself is never
carried into a project folder — one central trail. Report history rows
are capped at the newest 100 per project by housekeeping (files on
disk are never pruned); detaching a project deletes its history rows.

## 7. Provider boundary

Sent to the LLM provider: chat text, tool manifests, task summaries,
compacted-history summaries, vision images the user explicitly included
with **Send image**, and the approved text excerpts (≤8 KiB per file, ≤24 KiB
per message) and pasted blocks the user chose to include with **Include
text**. Local file previews are rendered from disk and never transmitted.

Each attachment is announced to the model in the user message it belongs
to, as metadata rather than content. What the announcement carries depends
on the attachment kind and the Composer choice (verified against captured
request bodies in `chat_submit_integration_test.go`):

| Attachment | Sent to the provider | Never sent |
|---|---|---|
| Text file, **Include text** on | filename, size in bytes, attachment id (`att:<id>`), and the approved excerpt | the rest of the file |
| Text file, **Include text** off | filename, size in bytes, attachment id | any file content |
| Image, **Send image** on | filename, size in bytes, and the image itself as a data URI | — |
| Image, **Send image** off | filename only ("available by reference") | image bytes |
| Folder | folder name, used as the base for relative paths | absolute path, size |
| Target list | filename and entry count | the list's contents (the gateway reads them) |

Attachment ids are opaque ULIDs and resolve to a local path only inside the
gateway. Absolute paths are not sent for attachments. Three things do carry
a path, and each is deliberate:

- **Paths the user typed in chat** are echoed back verbatim as authorization.
- **Project instruction files** (`AGENTS.md`/`CLAUDE.md`) are injected as a
  user-role block, and each file is introduced with its **absolute path**
  (`--- /path/to/AGENTS.md ---`) so the model can tell apart instruction
  files from different roots. The file contents are sent with it. Private
  sessions do not inject them.
- **`workspace_info`** returns the workspace's absolute path when the model
  calls it. Every other structured tool result uses names and relative paths:
  `list_files` reports paths relative to its root, the task ledger reports
  artifact names, and attachment ids resolve server-side.

A tool may also echo a path that appears inside file contents it was asked
to read. Such output is untrusted (§3) and is not a disclosure the app adds.

Never sent: raw logs, MCP env values, API keys.

Provider credentials are endpoint-owned and isolated: managed Developer API
credentials never reach custom endpoints and custom credentials never reach
managed endpoints. Custom-provider credentials are preserved only for the
same provider ID and equivalent canonical endpoint; endpoint changes require
an explicit replacement or clear decision. Provider API requests (discovery,
account, activation, and chat streaming) block HTTP redirects instead of
forwarding Authorization headers, and error text/audit metadata are redacted
before truncation. Secret settings including provider keys use AES-256-GCM
encryption at rest with an OS keyring key when available and a local 0600
key-file fallback; legacy plaintext secret values are sealed on workspace
open. The database as a whole is not encrypted at rest.

Context summarization is route-pinned: the active route (endpoint, model,
credential) is resolved once per turn and captured, and the summarizer
receives that captured client. It never re-resolves the active provider, so
a provider change during a running turn cannot move conversation content to
a different endpoint through a summary request. A summary is skipped (not
re-routed) when no turn client is available, and refused locally — without
contacting the provider — when the request would not fit the context budget.
Saved summaries are conversation history: a later turn on a different
provider receives them as context like any other history, which is
documented in the privacy guide.

