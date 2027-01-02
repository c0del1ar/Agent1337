# Agent1337 — UI/UX Behavior Map

This document maps the current application shells, destinations, panels, overlays, keyboard controls, and state behavior using the source in `frontend/src/` and native Wails builds exercised against isolated fixture workspaces.

On the Wails v3 integration branch, [desktop lifecycle checks](developer/WAILS_V3_M4_DESKTOP.md)
cover the shared Quit prompt, file picker cancellation and recovery after a crash.
Windows uses **No** as the default response. Other platforms label it **Cancel**.
The tray option requires a running Windows tray. On Linux the first v3 launch
can reopen a sidebar that was closed in v2 because the webview origin changed.

Curated screenshots live in [`docs/screenshots/showcase/`](./screenshots/showcase/), captured from the native app using the synthetic `fixture-lab.test` fixture workspace. Earlier exhaustive capture sets were retired during F.5 documentation consolidation; only the curated showcase is retained.

---

## 1. Application shell and layout

### Compositor root

- `#root` mounts the React compositor; `data-theme` is `dark` or `light`.
- The desktop window can resize to 520px wide. At 860px and below, the sidebar opens as a drawer and the split workspace stacks Chat above Tasks and Agents.
- Every screen sits inside the compositor chrome:
  - **Navigation rail** (`52px` wide, left edge) — persistent primary navigation.
  - **Sidebar drawer** — conversations and projects; expanded/collapsed, overlay or pinned.
  - **Compositor canvas** — current destination: chat/tiles, Project Workspace, Operations, Library, or Workbench overlay.
  - **Status bar** — workspace path/DB size, focused tile, workspace mode, provider status, approvals count, running count, autonomy mode, Bug Hunting posture.
  - **Overlays/modals** — command palette, settings, task drawer, approval inbox, shortcuts, attack matrix, scope panel, findings/playbook panels, context menus, toasts.
  - **Which-key bar** — appears while Ctrl/Meta is held outside inputs.

### Primary destinations

| Destination | Trigger | Main behavior | Screenshot |
|---|---|---|---|
| Home / Command Center | Rail Home button | Setup posture, assessment target, quick recon workflows, recent projects/chats, active/completed work, scope hint | `showcase/01-home-dark.png`, `showcase/02-home-light.png` |
| Chat workspace | Home/New chat/conversation | Empty-state mission screen or active conversation with composer, messages, task tile, queued turns, gate prompts | — |
| Project Workspace | Rail Projects or project row | Project overview, chats, runs, assets, findings, reports, scope, Workbench entry | `showcase/08-project-overview.png` |
| Operations | Rail Operations | Global Runs, Tasks, Agents, and Approvals inventory/detail | `showcase/06-operations-runs.png` |
| Library | Rail Library | Tools, Playbooks, Skills, Integrations catalogs and actions | `showcase/12-tools-inventory-detail.png`, `showcase/14-integrations-connected-error.png` |
| Contextual Workbench | Project header / Task drawer / Run detail | Project-contained Files, Output, Artifacts, Terminal disposition | — |
| Settings | Rail Settings / palette / header | Six categories in full-screen settings page | — |

### Workspace modes

- **Workspace 1 — Chat Solo** (`Ctrl+1`): chat tile only; task tile hidden.
- **Workspace 2 — Split View** (`Ctrl+2`): chat + Tasks & Agents tiles with resizable separator.
- **Workspace 3 — Tasks Solo** (`Ctrl+3`): task/agent tile focused alone.
- Double-clicking a tile header toggles solo/restore; `Ctrl+\` toggles solo for the focused tile.
- Focused tile gets accent border/glow; inactive tile dims. Tile click changes focus unless text selection is active.
- `Ctrl+;` / `Ctrl+'` moves focus between tiles; `Esc` unwinds overlays/workbench/input/solo states in order.

---

## 2. Navigation rail

Left-edge icon strip, top-to-bottom:

1. Agent1337 logo (brand only).
2. Home.
3. Toggle projects drawer (`Ctrl+B` / `Ctrl+Shift+S`).
4. New chat (`Ctrl+N`).
5. Projects workspace.
6. Operations.
7. Library.
8. Tasks & Agents toggle (`Ctrl+Shift+T`), with live running dot badge.
9. Pending approvals button only when approval count > 0; opens approval inbox (`Ctrl+G`).
10. Workspace buttons `1`, `2`, `3` (Chat Solo, Split, Tasks Solo).
11. Bottom group: light/dark theme toggle, keyboard shortcuts (`Ctrl+/`), Settings.
12. Scope status/badge conditions surface in rail/status/menus.

Behavior notes:

- Active destination uses accent background/icon state.
- Toast/notifications appear from app actions; task/agent activity can update badges without leaving the screen.
- Theme toggle updates `data-theme` immediately and persists in settings.

Captured rail states: Home, Project, Operations, Library, Chat with sidebar, light theme.

---

## 3. Home / Command Center

### Empty/new mission state

- Branded New Mission hero with logo, badge, subtitle, and status.
- **Getting started** panel only when setup is incomplete:
  - LLM provider status follows the shared session verification state.
  - Project setup status and quick project creation.
  - Scope status linked to recent/first project.
- **Assessment Target** input:
  - Accepts CIDR/IP/domain/host text.
  - `Use prompt` action primes the composer with a surface-discovery/port-scan request.
  - Scope evaluation/status remains backend-authoritative; Home does not grant target authorization.
- Quick recon workflow tiles fill the composer with canned prompts (`Discover Hosts`, `Port Scan`, `Workspace Scope`, `Subdomain Enum`, etc.).
- **Continue work / home activity** when existing data exists:
  - Recent projects (open Project Workspace).
  - Recent chats (open conversation), private badges shown.
  - Active task chips open Task drawer.
  - Recently completed task chips open Task drawer.
- Provider/scope posture banners such as Bug Hunting mode/scope hints appear conditionally.
- Sidebar shows projects/conversations concurrently when open.

### Showcase captures

- [`showcase/01-home-dark.png`](./screenshots/showcase/01-home-dark.png)
- [`showcase/02-home-light.png`](./screenshots/showcase/02-home-light.png)

---

## 4. Project drawer / sidebar

### Structure

- Header with project/workspace controls and new project/chat actions.
- Search input:
  - Filters chat titles client-side.
  - Runs delayed backend content search (`ConversationSearch`) and includes matching conversations.
  - Shows/hides projects based on matching chats/project names; expands matching projects.
  - `Esc` clears query; ArrowDown moves into conversation list; `Escape`/Home/End/Arrow keys navigate conversation rows.
- Projects:
  - Expand/collapse conversations per project.
  - Project quick actions: rename/remove registry (folders preserved), export project HTML report, export STIX, run Playbook in new conversation, open Scope/Findings panels.
  - Projects can be managed through Create Project modal (new managed project or existing folder).
- Conversations:
  - New chat, new private chat (ephemeral).
  - Active conversation highlighted.
  - Draft indicator dot for unsent composer text/attachments.
  - Private badge for ephemeral sessions.
  - Delete conversation action with confirmation; ephemeral close messaging explains full discard.
- Resizable drawer width (`220–560px`) with drag handle.
- Pin/unpin and overlay/close controls; sidebar animations respect reduced-motion rule.

### Project creation / private session

- Create Project modal: name field, not-an-authorization-boundary note, Create button, advanced “open existing folder” flow.
- Private session: private banner (“not saved; history, artifacts, traffic, and browser profile are discarded on close”), private pill in sidebar; deleting/closing/shutdown purges session state.

---

## 5. Chat workspace and composer

### Chat area

- Empty state: Home/New Mission surface when no active conversation.
- Active conversation:
  - Scrollable message list with markdown rendering, user/assistant/system_error/private states.
  - **Work** groups progress, tool calls and thinking output. **Copy work log** copies progress narration and the same status shown for each step. A background task acknowledgement alone shows **No confirmed result** until a status arrives. **Canceled** and **Denied by user** are distinct. The **Response** has its own timestamp and copy action. Copy individual logs from their tool rows. If a clipboard write fails, the action shows an error and remains available for retry.
  - Tool rows use a short status and a separate failure summary. Expanded live output shows plain text by default with optional log details.
  - Local file links open a read-only preview for conversation attachments and artifacts. A wide chat tile docks the preview beside the thread. A compact tile opens a dialog. Resizing keeps the current file open, and closing it returns focus to its link. Registered PDFs can be opened explicitly in the system viewer. For an unregistered link, **Choose file** opens the OS picker. Selecting a file moves keyboard focus to its preview. Cancel leaves focus on **Choose file**.
  - Attachment receipts appear above the user’s message with the filename and a preview action for files. Older messages show the saved filename when available. A missing file shows an unavailable state, and the message still retains any excerpt saved with it.
  - A failed history read has a dedicated retry. A response remains visible during history refresh, and a failed save can be retried while its buffer is available.
  - Saved context summaries have a format version. When Agent1337 can’t read a saved summary, it keeps the original summary and transcript and uses the recent history that fits the request. If a provider reports that a summary ended early, Agent1337 keeps the last usable summary and shows the refresh failure. When space is tight, the current prompt and latest message take priority over the summary. The context notice reports when the summary is omitted for space. After a failed summary request, whether for saved history or for in-turn compaction, further summary requests for that conversation pause for one minute and the notice reports the pause. Stopping a turn during a summary does not start a pause.
  - Message navigation rail with anchors and a scroll-synced active marker. Reading earlier messages pauses automatic following. The transcript keeps its following state when the Composer changes height. Nested output panes scroll independently. **Jump to latest** resumes following, and switching conversations restores the previous reading position.
  - Gate/approval prompts inline on tool rows; approval inbox modal also available.
  - Saved partial responses show why the turn ended and the recorded tool outcomes. The active partial response offers **Continue**. Earlier turns retain their outcome when you reopen the conversation. Provider failures, output limits, and failed saves have distinct feedback. Automatic draft recovery is narrow and runs at most once, only for an output limit or an empty answer: a text-only `/reply` whose context is just the system message and the submission (no history, tools or images), or a Plan-mode turn whose conversation and turn contain no tool calls, tool results or images. Bug Hunting mode disables the Plan-mode recovery. **Response ended early** and **Context budget reached** are never auto-recovered; any turn that used tools relies on **Retry** or **Continue**. The `/reply` recovery uses its original prompt, approved text inputs, and a bounded draft excerpt, and keeps the first draft visible until a complete replacement arrives. **Context adjusted for this turn** is one disclosure that shows the full-text history boundary, the saved summary boundary, and included input receipts. When the turn itself shortens its earlier tool exchanges to stay within the model's context window, the same disclosure reports what actually fit in the next request: a summary the model wrote, a local condensed outline, or omission without a digest. The estimate is labeled as an estimate. A brief announcement is made only when the visible outcome changes, and expansion and scroll position stay stable. Queuing a message leaves the notice visible until the next turn starts. Use the links to inspect the original messages in the transcript.
  - **Context budget reached** means the next request would have exceeded the model’s input budget. The turn retains its recorded work. **Continue** stays on the active response when you reopen a chat with a queued message. **No answer received** identifies an empty provider reply when the turn has no recorded tool work.
  - `Ask User` and MCP elicitation cards appear inline when active.
  - Assessment summary card and task sidebar surface live progress.
- Streaming behavior:
  - Deltas coalesced (50ms / 4KB default, Smart Agent adjusts interval).
  - Expanded tool output follows new lines until you scroll back. It holds the displayed lines while you read and reports when new output is available. **Jump to latest** resumes following, and **Copy output** copies the displayed plain text. **Log details** reveals timestamps and levels. If saved output cannot be read, **Retry loading output** reads the log again without rerunning the task. New live lines take precedence over delayed history.
  - Before any text or reasoning streams, a `/reply` request can retry transient provider failures up to ten times. The first two waits are 10 and 30 seconds, followed by 10-second increases through 110 seconds. Provider retry guidance and the turn deadline still apply. The live status shows the attempt and the scheduled retry.
  - Chat distinguishes provider timeouts, connection loss, context limits, and output limits. If `/reply` stops after streaming text, the partial reply stays in the conversation. In short tiles, the error dock can scroll for long messages and leaves room for the transcript when space allows.
  - Stop cancels active turn and worker cancel tree; queued input remains available.

### Composer

- Multiline textarea (`#chat-composer-input`), Enter sends, Shift+Enter inserts newline; Ctrl/Cmd+Enter also sends.
- Disabled while unavailable; streaming placeholder queues input instead of rejecting.
- `/` opens filtered commands. Tab or Enter completes a command, and Escape dismisses the menu while keeping the draft. `/reply <message>` sends an explicit text-only request with the draft and its approved text excerpts or pasted blocks.
- `$` opens enabled skills for the current conversation. Selecting a skill adds a reference to the draft. **Manage skills** opens Library Skills from the picker and from Settings → General.
- Mentions: `@` opens attachments/file picker; lazy folder expansion; exact filename/path resolution matches gateway closed set.
- The OS picker stages files. Attaching a file or working folder returns focus to the current draft and preserves its text selection. Cancel leaves focus on the button that opened the picker. Supported text attachments include a reviewable excerpt by default, up to 8 KiB per file and 24 KiB total. Turn off **Include text** to leave a reference. Choose **Send image** to submit image bytes. The Composer blocks image inclusion when the selected model reports that it cannot accept images, and identifies unknown capability when the provider does not supply it. If the image changes after attachment, attach it again in a new message. Retrying an existing message checks the original image fingerprint. Large pastes appear as removable blocks. Sent input blocks appear above the user’s message.
- Common project files such as `README`, `LICENSE`, `Makefile`, and `Dockerfile` support plain-text previews and excerpts when they contain valid UTF-8 text. Attachments with unsupported names or unreadable text remain available by reference.
- Attachment rows show **Full text included**, **Excerpt included**, or **Reference only** before Send. The text labels show the UTF-8 byte count, and expanding the label reveals the exact text selected for the message. The disclosure announces whether it is expanded. Tab moves into the text so it can be scrolled with the keyboard. Reference-only attachments explain why text is excluded. After Send, the transcript keeps the inclusion label and the saved text for review.
- Select a staged file’s name to open the read-only file preview. The inspector shows the local file and checks its availability again. Expand the inclusion label to review the saved text selected for Send. Closing the preview returns focus to the file name.
- **Attach file as reference** stages the selected file without preparing a text excerpt or image for the message. Use it when you want the file attached by reference from the start, including images above the image sharing limit. The file name still opens the local preview where supported.
- The Composer shows how many bytes the selected file excerpts use out of the 24 KiB file-excerpt limit. If the total is over the limit, turn off **Include text** on one or more files to send them by reference. Pasted text uses the model’s context budget separately.
- Controls:
  - Autonomy mode selector (plan / cautious / standard / full) with mode-specific styling.
  - The searchable model picker shows full model IDs, wrapping long names to fit the chat tile. Changing the model saves it on the active connection for future turns across conversations. Manage providers opens AI Runtime. Thinking effort offers Auto and the active model’s advertised levels. Use **Refresh model capabilities** if the route hasn’t reported levels in this session.
  - While an input method is composing text, the Composer and model search leave composition keys to it. The Composer resumes Send and suggestion shortcuts when composition ends. In model search, the arrow keys move to models and Escape restores focus to the picker button after composition ends.
  - Send/Stop button; Stop cancels active work.
  - Send clears the accepted draft after the runtime confirms it was saved. The collapsible queue supports canceling a pending message without disturbing the active response.
- The private session banner reflects the current conversation. Keyboard shortcuts are available through the workspace shortcut dialog.

See the curated showcase for the narrow compositor and pending-approval states: [`showcase/20-narrow-compositor.png`](./screenshots/showcase/20-narrow-compositor.png), [`showcase/19-pending-approval.png`](./screenshots/showcase/19-pending-approval.png).

---

## 6. Tasks & Agents tile

### Tile chrome

- Header: status dot, title `Tasks & Agents`, running count badge if active/running; close/solo controls.
- Embedded task sidebar (`TaskSidebar`) with:
  - Engagement tile summary for active conversation.
  - **Agent tree** (`AgentTree`) when agents exist:
    - Orchestrator + delegated worker hierarchy with branch connectors.
    - Status dot/role badge/short ID/objective/elapsed runtime/status pill.
    - Active agents show cancel `✕` for subtree cancellation.
    - Click card to expand full objective, execution result, failure reason, parent/run links, sub-worker count; copy objective; open Run.
    - 1Hz elapsed ticker only while document visible.
  - Tabs when conversation has tasks: **Tasks** (count), **Surface**, **Findings**.
  - Tasks list cards: tool display name, status pill, traffic lights, progress/counter text, short ID, Cancel button for running/queued, keyboard list navigation (`↑/↓/Home/End`, Enter/Space open, `c` cancel).
  - Empty task state: Workspace Context card (Scope Policy Enforced/Needs scope/Neutral, Gateway posture, SQLite ledger) and Quick Scans buttons that fill composer.
  - Surface tab: EngagementTile + SurfaceAssetsList + link to Project Assets.
  - Findings tab: scoped findings preview (up to 4) + link to Project Findings.
  - Keys hint strip.

Screenshots: see the curated showcase for Operations and the narrow compositor; the retired real-profile capture set is not retained.

---

## 7. Task Detail Drawer

Right-side overlay drawer opened by clicking task cards, palette task results, or links from evidence/run/dependency views.

### Header and actions

- Emblem, task tool/title, status, task ID, close button, collapse/close animation.
- Run badge/link when task has Run; **Workbench** button when task can be tied to a project; create finding/promote draft action availability depends on backend/project.
- Esc closes drawer; overlay click closes; focus trapped while open.

### Tabs

| Tab | Behavior |
|---|---|
| Overview | Status, timings, tool/version, failure reason, gate details, params/arguments, counters, detection summary |
| Results | Server-paginated/filterable result table; live stream while active; state/search/sort; extra fields; map link when relevant |
| Map | Conditional only for `ip_geo`; plots coordinates from results with fallback guidance |
| Logs | Bounded high-volume virtualized log view; live tail; search/filter; copy/download where available |
| Files | Artifact list, bounded preview/hex/PNG path, Open in Workbench action, missing/unavailable states |
| Detection | Purple-team detection rating (detected/not_detected/unknown), note, rule ID; persists with audit event |
| Agents (N) | Appears only when current conversation has persisted agents; shows worker activity/results |
| Run links | Overview/task meta can open Run in Operations |

Screenshots: see the curated showcase for the pending approval and operations states; exhaustive task-drawer captures were retired during F.5.

---

## 8. Project Workspace

Opened from rail Projects (prefers active conversation's project, else first project) or project rows/palette.

### Header

- Back/Home link.
- Project icon/name; collapsed **Project details** disclosure reveals storage path.
- Header actions:
  - **Authorized Scope** opens scope modal.
  - **Workbench** opens Contextual Workbench in Files mode with project origin.
  - **New chat** starts a project-linked conversation.

### Tabs

| Tab | Behavior | Showcase |
|---|---|---|
| Overview | Authorized Scope status/definition/enforcement, scope configuration modal, assessment target evaluation through backend `ScopeEvaluate`, project facts (chats/reports/active/completed tasks), project activity, recent chats/tasks, reports/storability states | [`showcase/08-project-overview.png`](./screenshots/showcase/08-project-overview.png) |
| Chats | Project-scoped conversations with open action and New chat | — |
| Runs | Shared `RunsPanel` scoped to registered project; Run detail, timeline, tasks, agents, gates, parent/children, Workbench open | — |
| Assets | Project-scoped asset inventory/detail, observations, edges, coverage, related findings/evidence | — |
| Findings | Project-scoped findings CRUD, lifecycle state transitions, evidence list, affected assets, export markdown, retest/history | [`showcase/10-findings-detail-evidence.png`](./screenshots/showcase/10-findings-detail-evidence.png) |
| Reports | Report history for project, open report, export HTML, export STIX, compare two snapshots | — |

### Loading/error/empty invariants

- Project-scoped async requests have sequence/project-ID guards so late responses never populate a newly selected project.
- Loading, empty, and actionable error states include Retry where recoverable.
- Scope/status UI uses backend status values; project/chat/asset membership is explicitly not authorization.

Screenshots: [`showcase/08-project-overview.png`](./screenshots/showcase/08-project-overview.png), [`showcase/10-findings-detail-evidence.png`](./screenshots/showcase/10-findings-detail-evidence.png).

---

## 9. Contextual Workbench

Full-canvas overlay launched from project header or Task/Run links; returns to preserved underlying surface, restoring the originating Task drawer when opened from Task/FilesTab. Visited panes remain mounted across tab switches.

### Chrome

- **Return** / close `X` / Esc; origin label showing project and task/run/artifact/evidence context.
- Tabs: **Files**, **Output**, **Artifacts**, **Terminal**.
- All content is project-root-contained, read-only, bounded; internal metadata `.agent1337-project.json` and `.agent1337/` hidden; symlinks/reparse points rejected; PNG previews validate signature+dimensions+pixel caps; HTML/SVG/Markdown shown inert.

### Sections

- **Files**: bounded lazy project tree (expand/collapse folders via existing `WorkbenchFiles` contract), breadcrumb path reset, inline type/size, text/binary/image preview, truncation messages, unreadable/symlink warnings.
- **Output**: project tasks, filter by Run or all project tasks, selected task metadata, logs/results tabs with filters/search/paging, files/artifacts links, open task/run.
- **Artifacts**: generated artifacts with provenance (Task/Run/conversation/tool/status), bounded preview, unavailable/safety messages, related project reports and findings/evidence links.
- **Terminal**: explicitly deferred/contained message; no unrestricted OS shell or interactive PTY is exposed.

Screenshots: exhaustive Workbench captures were retired during F.5; behavior contracts remain those above.

---

## 10. Operations workspace

Global runtime observability, independent of Project Workspace.

### Tabs

| Tab | Behavior | Showcase |
|---|---|---|
| Runs | Global Runs inventory with search/status/trigger/project filters, refresh; selecting a Run loads detail: status/trigger/pending gates/error, timestamps/duration, outcome JSON, context links (open project/workbench/assets/findings/reports/conversation), counts, task list, agent list, gate list, timeline of `run:event` events, parent/children | [`showcase/06-operations-runs.png`](./screenshots/showcase/06-operations-runs.png) |
| Tasks | Recent tasks (bounded task list), search across tool/ID/run/chat/project, status/project filters, refresh; rows show Run/gate/status/params count and open Task/Run | — |
| Agents | Persisted agents inventory, role/status/objective/conversation/run links, open chat/run | — |
| Approvals | Independent gate queue; per-task approve/deny; no batch-all controls in Operations approvals; pending count in tab badge | — |

### Approval Inbox modal

- `Ctrl+G` or rail pending badge opens modal listing all pending confirmation gates regardless of active conversation.
- Per-gate details and Allow/Deny controls; no implicit approval; queue state refreshes via task events.

Screenshots: [`showcase/06-operations-runs.png`](./screenshots/showcase/06-operations-runs.png), [`showcase/19-pending-approval.png`](./screenshots/showcase/19-pending-approval.png).

---

## 11. Library workspace

One catalog over backend contracts.

### Tabs

- **Tools**:
  - Catalog/search/category filters; tool detail with risk, binaries/availability requirements, params manifest, tactic/MITRE metadata.
  - Availability derives from external binary checks only; Copy/use in conversation action; Add to workflow seeds Playbook editor.
- **Playbooks** (canonical editor; legacy Settings → Playbooks redirects here):
  - Saved playbooks list/search; create/edit/delete; shared `PlaybookGraph` and Fields editors for new and saved playbooks; structural add/remove/reorder tool steps and raw JSON parameter editing alongside required/missing badges, enum/bool/json inputs, and chained slot display.
  - Validation/inspection via backend (`PlaybookInspect`/`PlaybookValidate`), project/conversation selection, explicit Run in new conversation/Runs, linked Run navigation.
  - Empty/loading/error/dirty states; stale request guards; no competing Settings editor and no circular Library ↔ Settings navigation.
- **Skills** lists usage, enablement, Reveal and Open skills folder. Legacy Settings → Skills opens this tab.
- **Integrations** is read-only for provider and MCP configuration.
  - Provider summary and Custom providers list (masked credentials) plus MCP server status/tool counts.
  - Open AI Runtime and Open Connections lead to Settings. Inspect diagnostics or reference allowed tools in chat.

---

## 12. Settings page

Full-screen overlay with a workspace header and a scrollable content pane. The category sidebar narrows at 1100px. At 900px and below, categories form a keyboard-reachable horizontal strip, and AI Runtime stacks connection details below the list. Settings styles live in `frontend/src/app/settings.css`.

### Tabs

| Tab | Primary behaviors |
|---|---|
| General | Appearance, zoom, thinking output, storage and desktop notifications, tray and startup |
| AI Runtime | Current route, credentials, models, endpoint discovery and managed credits |
| Connections | MCP servers, presets, import, OAuth, tools, diagnostics and configuration |
| Execution | Smart Agent budget, native-first guard and computer control |
| Security & Privacy | Tool deny list, protected paths, audit export and privacy |
| Platforms | Bug Hunting mode, platform sessions and login |

Legacy basic and desktop links open General (desktop reveals its section). API and MCP open AI Runtime and Connections. Performance and shell open Execution. Privacy opens Security & Privacy. Unknown destinations open General.

Interactions:

- Esc closes settings; focus trapped inside; unsaved provider, security list and MCP drafts prompt for discard confirmation on close. A category switch resets content scroll while preserving provider drafts intentionally.
- Secret fields are never pre-filled; masked/empty saves preserve stored credentials only for the same equivalent endpoint; endpoint changes require a replacement key or explicit clear; new values explicitly replace.
- Playbooks are no longer in Settings; old Settings → Playbooks deep links open Library → Playbooks.
- Vertical wheel input over navigation forwards to the content pane when the navigation cannot scroll vertically. Horizontal input can scroll the compact strip.
- Provider confirmations announce their consequences, wrap Tab within the dialog and restore focus on cancel. Escape dismisses the confirmation first.

---

## 13. Global overlays and dialogs

### Command palette (`Ctrl/Cmd+P` or `Ctrl/Cmd+K`)

- Focus-trapped search modal.
- Categories: All, Actions, Chats, Projects, Tasks.
- Fuzzy scoring: exact > prefix > word-boundary/substring > subsequence.
- Actions include Home, Operations, Create project, New chat, New private session, focus composer, workspace modes, tile focus/solo, approval inbox, task toggle, sidebar toggle, Settings, AI Runtime, Connections, Skills, Playbooks, shortcuts, attack matrix, export report, cancel active task.
- Keyboard: type to filter, arrows navigate, Enter runs, Esc closes; background dims.

### Create Project modal

- Project name input (max 80 chars), validation/disabled state, explanatory note “project is storage/organization, not an authorization boundary”.
- Advanced disclosure allows opening an existing folder via OS directory dialog.
- Submit creates managed project and opens Project Workspace; errors stay inline.

### Shortcuts modal (`Ctrl+/` or `?` outside inputs)

- Grouped shortcut cheatsheet; Escape closes; focus trap.

### ATT&CK coverage matrix (`Ctrl+Shift+A`)

- Matrix overlay summarizing observed techniques/tasks from backend/report data; Esc closes.

### Approval inbox modal (`Ctrl+G`)

- Global pending gate queue with per-task Allow/Deny and details navigation.

### Authorized Scope panel

- Project-scoped modal opened from Project Workspace header/overview.
- Shows Bug Hunting override, program metadata, manual/synced scope entries, exclusions, scope sync, HackerOne token handling, Auth Profiles (masked credential values, add/remove, verify URL), Save confirmation/dirty guard.

### Other overlays/panels

- Findings panel (`FindingsPanel`): project findings create/edit/delete/state/export/copy with Markdown body preview.
- Report compare modal: select two reports, compare coverage/techniques/state/counter deltas.
- Context menu: right-click task/project/conversation actions; closes on click-away/scroll/Esc.
- Toast host: success/error/info notifications.
- Mode confirmation modal: autonomy changes that need explicit confirmation.
- Which-key hints bar: Ctrl/Meta hold display.

---

## 14. Keyboard shortcuts and interaction rules

| Shortcut | Action |
|---|---|
| `Ctrl/Cmd+P` / `Ctrl/Cmd+K` | Open/close command palette |
| `Ctrl/Cmd+N` | New chat |
| `Ctrl/Cmd+Shift+N` | New private session |
| `Ctrl/Cmd+1/2/3` | Chat Solo / Split / Tasks Solo |
| `Ctrl/Cmd+;` or `'` | Cycle tile focus |
| `Ctrl/Cmd+\` | Solo/restore focused tile |
| `Ctrl/Cmd+G` | Approval inbox |
| `Ctrl/Cmd+I` | Focus composer |
| `Ctrl/Cmd+Shift+T` | Toggle Tasks & Agents tile |
| `Ctrl/Cmd+B` / `Ctrl/Cmd+Shift+S` | Toggle sidebar drawer |
| `Ctrl/Cmd+/` or `?` | Shortcuts cheatsheet |
| `Ctrl/Cmd+Shift+A` | ATT&CK coverage matrix |
| `Ctrl/Cmd+Shift+C` | Cancel focused/active task |
| `Ctrl/Cmd++ / - / 0` | UI font scale zoom/in/out/reset |
| `Esc` | Dismiss top overlay → workbench → unpinned sidebar → blur input → unwind solo/workspace |
| Enter (composer) | Send message (Shift+Enter newline) |
| Enter (drawer/list/palette) | Activate focused item / submit slash/mention |

Accessibility/focus conventions:

- Modals/drawers/settings/palette trap Tab focus; Esc restores/returns.
- Results/logs are virtualized/bounded for high-volume output.
- Reduced-motion media query disables tile/modal/sidebar transitions.
- Status changes are not conveyed by color alone where labels exist (`Running`, `Done`, `Available`, etc.).

---

## 15. State matrix

| Surface | Loading | Empty | Error | Live/async | Success |
|---|---|---|---|---|---|
| Home | setup pending state | New Mission / no projects/chats | inline status/error + retry | active task chips, scope delta events, streaming indicator | recent activity lists |
| Sidebar | silent list load | empty projects/chats | toast on action failure | search debounce/content matches, draft dots, running state | expanded projects/conversations |
| Project Workspace | scope/reports loading texts | project-specific empty cards | inline error with Retry | request-sequence guards; live report event refresh | status/facts/report cards |
| Operations | loading runs/muted text | `No runs recorded yet`, no matching filters | inline alert + Retry | live `run:update`/`run:event` timeline, active task counts | detail metadata/tasks/agents/gates/timeline |
| Library | loading text/panel states | catalog-specific empty copy | inline error/alert | per-tool availability fallback, inspection request guards, dirty/unvalidated badges | catalog/detail/inspection/run result |
| Workbench | pane loading states | empty directory/task/artifact copy | unavailable/safety notices | origin context, bounded preview, task/result filter requests | preview/provenance/related links |
| Chat | turn start/streaming/retrying | EmptyState | ChatErrorCard with Retry/Continue | coalesced deltas/thoughts, tool rail, queue, gate/elicitation cards, capped banner, Continue | final message, task/agent summaries |
| Task drawer | loading skeleton | tab empty states | inline failure + Retry where applicable | live logs/results, gate status, Workbench/Run links | complete metadata/artifacts/detection |
| Settings | per-tab async data | empty provider/MCP states | inline saved/test/error feedback | dirty/saving/busy states | status messages/current values |

---

## 16. Behavioral verification notes

The behavior map was cross-checked against `frontend/src/` and exercised on
native Wails builds in isolated synthetic fixture workspaces. Verification
covered:

- An out-of-scope target prompt was refused before execution; the scope guard
  remained backend-authoritative and no tasks were spawned.
- An authorized assessment with explicit scope entries produced live
  streaming updates, a multi-agent task tree, and completed task summaries.
- Private-session state was purged on close/shutdown as described above.
- Personal workspace paths, target names, provider endpoints, run/conversation
  identifiers, and profile details from earlier audits are intentionally
  omitted from documentation.

---

## 17. Screenshot index

Curated showcase screenshots live in
[`docs/screenshots/showcase/`](./screenshots/showcase/) and are described in
[`docs/screenshots/README.md`](./screenshots/README.md). Showcase data is
synthetic (`fixture-lab.test`). The earlier numbered, stage, archive, and
real-profile capture sets were retired during F.5 documentation
consolidation; only the nine curated showcase images remain in the current
repository tree.

---

## Stage E final verification

Final consolidated implementation and acceptance evidence are recorded in the
historical records at
[`DESIGN/history/visual/STAGE_E_FINAL_ACCEPTANCE.md`](../DESIGN/history/visual/STAGE_E_FINAL_ACCEPTANCE.md)
and [`DESIGN/history/visual/README.md`](../DESIGN/history/visual/README.md).
Phantom CSS is organized as ordered component modules under
`frontend/src/app/phantom/` loaded through `frontend/src/app/phantom.css`.
Behavior contracts in this map are unchanged: no backend, scope, gateway,
approval, Run/Task lifecycle, filesystem security, or terminal semantics were
modified in Stage E.
