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
  sent only to the configured provider endpoint, in the header that
  endpoint's protocol expects: `Authorization: Bearer` for the managed
  Developer API and OpenAI-compatible Chat Completions, and `x-api-key` for
  native Anthropic Messages. Provider HTTP requests reject redirects so
  credentials are not forwarded to another location. The active key is not
  part of the model prompt or JSON message body, is never logged, and is
  never written to the audit trail or error text.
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
  original file breaks later references and previews. What reaches the
  provider depends on the attachment kind and your choices in the Composer:
  - **Text files with Include text on** (the default for supported text
    files): an excerpt of up to 8 KiB per file, 24 KiB total per message, is
    saved with the message and sent to the provider as part of your message,
    along with the filename, size, and attachment id. The Composer shows the
    exact text that will be sent before you send it.
  - **Text files with Include text off (Reference only)**: the filename,
    size, and an opaque attachment id are sent so the model can name the file
    for file tools. The file's contents stay local unless a tool reads it and
    returns a bounded result to the model. The attachment id (`att:<id>`) is
    a random identifier; it resolves to a path only inside the app, and the
    path is never sent for an attachment.
  - **Target lists**: the filename and the number of entries are sent. The
    list's contents are read by the gateway when a tool runs, not sent as
    text.
  - **Folders**: the folder name is sent, as the base for relative paths;
    the folder's absolute path is not. Files inside are read only by tools
    you or the model invoke.
  - **Images with Send image on**: the image bytes are read from disk and
    sent as vision content. The Composer blocks this when the selected model
    reports it cannot accept images. Images over the sharing limit can only
    be attached by reference.
  - **Images with Send image off (Reference only)**: only the filename is
    sent. An image attached to an earlier message is available to later
    messages by reference only; its bytes are not re-sent.
  - **Large pastes** become removable blocks saved with the message and sent
    as text.
  Tools may read attachments and their bounded summaries/samples/results
  can enter model context.
- **Attachment receipts.** What a sent message stores is the input kind
  (**excerpt**, **reference**, **image**, **skill**, or **paste**), the
  filename, the approved excerpt text (for **excerpt** and **paste**), the
  **truncated** flag, and an attachment receipt with the file's name, size
  and (for folders) a folder flag. What the draft Composer showed before sending is richer than what is
  stored; reopening renders from the stored receipt, so the wording differs:
  - **Excerpt included** — the same as in the draft: **Full text included ·
    N bytes**, or **Excerpt included · X of Y bytes** when the file was
    longer than the excerpt, with **View included text** / **View included
    excerpt** opening the exact stored text.
  - **Image** — **Image requested · N bytes**. The draft's **Image selected
    for this message.** (and its image-support caveat) is not stored.
  - **Reference only** — a bare **Reference only · N bytes**. The draft's
    reason (**Text inclusion is off**, **Image sharing is off**) is not
    stored, so reopening does not repeat it.
  - **Folder** — the receipt keeps its folder flag, so reopening shows
    **· Folder** after **Reference only** with no byte count. The draft
    said **Reference only · Folder**.
  - A file whose attachment receipt is no longer available shows **File
    unavailable**.
  The draft labels, the stored receipt reopening shows, and the provider
  request are checked against the real Composer component and captured
  requests, so they cannot drift apart silently. An image attached to an
  earlier message is not re-sent as bytes in later turns; it stays available
  by reference.
- **Local previews are local.** Opening a file preview reads it from disk and
  renders it inside the app. A preview never contacts the provider, loads
  remote content, or runs scripts. It is not a transmission.
- **Changed or missing originals.** Attachments reference the original file.
  If it moves or is deleted, previews and tool reads break, but the excerpt
  already saved with a sent message remains. For images, the fingerprint
  taken when the image was included is checked again when a message is
  retried; a changed image must be re-attached in a new message.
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
  ledger entries, todo items, skills index, attachment filenames/sizes/entry
  counts, and compacted summaries are generated from your local state. The
  context builder does not unconditionally inject the full local workspace path
  into every request, and attachments never carry their path. Paths reach the
  provider in exactly three deliberate ways: project instruction file headers
  (the absolute path of each `AGENTS.md`/`CLAUDE.md` that is injected), the
  `workspace_info` tool (which returns the workspace path when the model calls
  it), and paths you type in chat. Other structured tool results use names and
  relative paths. A tool that reads a file may of course return a path that
  appears inside that file's own contents; that is the file's content, not
  something the app adds.
- **Tool definitions and results:** tool manifests (names, descriptions,
  parameter schemas) accompany the request. Tool results are bounded
  `SummarySpec` payloads; tool-specific fields/notes/samples can include
  output such as bounded shell `stdout`/`stderr` tails, scan samples, or
  finding details derived from targets and attachments. Full raw task log
  tables and full raw log files are not attached automatically by the context
  builder.
- **Vision images:** image bytes are sent only for attachments with **Send
  image** on, in whatever form the active provider's protocol expects
  (for example base64 `image_url` content on Chat Completions). Reference-
  only images are not transmitted.
- **Compaction and provider routing:** a summary request is sent only on the
  route the turn itself is using. The route (endpoint, model and credential)
  is resolved once when a turn starts and captured for that turn; the
  summarizer reuses that captured route and never resolves the active
  provider again. If you change the active provider while a turn is running,
  the running turn, including any summary it produces, stays on the provider
  it started on, and the new provider applies from the next turn.
  **Remaining exposure you should know about:** a saved summary that was
  produced while Provider A was active is part of the conversation's history.
  When you later send a new turn on Provider B, that saved summary (like the
  rest of the conversation history) is sent to B as context. Changing the
  provider does not rewrite or re-summarize existing history; if that
  matters to you, start a new conversation on the new provider.
- **Summary outcomes.** Two different things can be summarized, and they
  fail differently:
  - **Saved history** (older messages, summarized once and kept with the
    conversation). Only a **failed provider request** reports **failed** and
    pauses further summary requests for that conversation for one minute.
    The pause is conversation-level and time-based: it can expire mid-turn
    and can still be active on the next turn, which then asks the provider
    for no summary until it expires. A
    new refresh refused locally because it would not fit the context budget
    is reported as skipped and does not pause; the earlier saved summary
    stays included if it fit, and skipping a saved summary for space is
    reported separately. If the provider wrote a summary that could not be
    saved on this device (Stop, disk full, or the turn ran out of time), the
    notice says so; a previous saved summary is still used if it was
    included, and a first save that fails leaves no saved summary in that
    turn. Nothing is paused in either case. If reading the saved summary
    from this device fails, the notice reports the device read failure and
    nothing is paused; a read error does not prove that a saved summary
    exists, and the notice does not claim whether the provider was
    contacted. Whether a saved summary was included in this turn is
    reported separately. Depending on when the read failed, a previously
    included saved summary may still be in the request, and a summary
    refresh may already have been attempted. When reading succeeds again,
    the saved summary is considered again only if its format is compatible
    and the context budget allows it. Pressing Stop during a summary is not
    a failure and does not pause later requests. Storage notices such as
    **Not saved** are shown only when the turn reaches the context-notice
    step; if Stop or a turn deadline ends the turn before that notice is
    emitted, no such notice appears, and no further request is sent for
    that stopped turn.
  - **In-turn tool exchanges** (earlier exchanges from the current turn,
    shortened so the turn keeps going). These are **temporary**: nothing is
    saved, and the next turn starts from the full transcript again. When the
    provider's summary is not available for any reason — not asked, refused
    for budget, failed, or stopped — the request carries either a **local
    condensed outline** generated on this device, or **no digest at all**
    when even the outline would not fit. The notice says which, and reports
    what happened at the provider for that adjustment: not asked, refused
    locally for budget, succeeded, an attempt that failed, or stopped. A
    failed or stopped attempt means an attempt was **made**; it does not prove
    the exchanges reached the provider. A failed provider request starts a
    one-minute pause on further summary requests for that **conversation**
    (the same pause as for saved history). It is time-based, not tied to the
    turn: it can expire mid-turn so later adjustments ask again, and it can
    still be active when the next turn starts. The pause shows on the failing
    adjustment itself and on adjustments made while it is active.
- **Context notices** shown in the chat (**Context adjusted for this turn**)
  contain only counts, boundaries, input receipts and estimates. They never
  include message bodies, summary text, tool arguments, outputs or file
  paths.

Not sent in the model prompt or JSON message body: the active provider API key
(sent only in an HTTP header to the configured endpoint — `Authorization:
Bearer` for the managed Developer API and OpenAI-compatible Chat Completions,
`x-api-key` for native Anthropic Messages, never both), MCP server env/header
secret values, HackerOne token values, and browser cookie values. Secret settings remain encrypted in SQLite as described above; the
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
- Closing a private session also clears its in-memory summary cooldown and
  any unsaved responses for that conversation. Other conversations are
  unaffected.

## Troubleshooting

- **Attached file shows as unavailable or changed:** the app references the
  original file on disk. Restore it to the same path, or attach it again
  from its current location. For images, the saved fingerprint is checked
  again when a message is retried; a changed image must be re-attached in a
  new message. A missing original does not remove the excerpt that was
  already saved with a sent message.
- **Excerpt is shorter than the file:** text attachments include up to 8 KiB
  per file and 24 KiB total. Expand the inclusion label in the Composer to
  see the exact text that will be sent. Choose **Attach file as reference**,
  or turn off **Include text**, when you do not want any of its text sent.
- **Send is blocked with an image attached:** the selected model reports that
  it cannot accept images. Turn off **Send image** on the attachment or
  choose an image-capable model. When the provider does not report image
  capability, the Composer identifies the state as unknown rather than
  blocking.
- **Context adjusted for this turn:** the request left out older history or
  shortened earlier tool exchanges from this turn to fit the model's input
  budget. Expand the notice for the boundaries and an estimate, and use its
  links to read the original messages. Everything stays in the transcript.
- **Summary refresh is paused briefly:** a summary request failed. The last
  usable saved summary is kept and the app waits one minute before asking
  the provider again. This never delays a normal message.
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
