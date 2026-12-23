# Agent1337 — UI/UX Behavior Map

This document maps the current application shells, destinations, panels, overlays, keyboard controls, and state behavior using the source in `frontend/src/` and the native Linux Wails build exercised against the existing profile at `/home/aryakun/Agent1337`.

Screenshots live in [`docs/screenshots/`](./screenshots/). The primary numbered set (`01`–`63`) was captured from the native app with the existing workspace profile. Earlier screenshot sets are preserved under `docs/screenshots/archive/phase4/` and `docs/screenshots/archive/final/`.

---

## 1. Application shell and layout

### Compositor root

- `#root` mounts the React compositor; `data-theme` is `dark` or `light`.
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
| Home / Command Center | Rail Home button | Setup posture, assessment target, quick recon workflows, recent projects/chats, active/completed work, scope hint | `01-home-dark.png`, `02-home-light.png` |
| Chat workspace | Home/New chat/conversation | Empty-state mission screen or active conversation with composer, messages, task tile, queued turns, gate prompts | `28-chat-split-dark.png`, `29-chat-solo.png`, `30-tasks-solo.png`, `05-private-session.png` |
| Project Workspace | Rail Projects or project row | Project overview, chats, runs, assets, findings, reports, scope, Workbench entry | `06`–`13`, `59-project-aryakun-real-dark.png` |
| Operations | Rail Operations | Global Runs, Tasks, Agents, and Approvals inventory/detail | `14`–`19` |
| Library | Rail Library | Tools, Playbooks, Integrations catalogs and actions | `20`–`22` |
| Contextual Workbench | Project header / Task drawer / Run detail | Project-contained Files, Output, Artifacts, Terminal disposition | `23`–`27`, `60-workbench-aryakun-files.png` |
| Settings | Rail Settings / palette / header | Ten configuration categories in full-screen settings page | `42`–`51` |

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
  - LLM provider status: Configured / Needs setup / Not checked.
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

### Real-profile Home screenshots

- `01-home-dark.png`
- `02-home-light.png`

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

- `04-create-project-modal.png`: name field, not-an-authorization-boundary note, Create button, advanced “open existing folder” flow.
- `05-private-session.png`: private banner (“not saved; history, artifacts, traffic, and browser profile are discarded on close”), private pill in sidebar; deleting/closing/shutdown purges session state.

---

## 5. Chat workspace and composer

### Chat area

- Empty state: Home/New Mission surface when no active conversation.
- Active conversation:
  - Scrollable message list with markdown rendering, user/assistant/system_error/private states.
  - Live turn timeline: streaming assistant text, thinking/reasoning blocks, tool pipeline rail, active turn strip/animation, bounded live output/results.
  - Message navigation rail with anchors and scroll-synced active marker.
  - Gate/approval prompts inline on tool rows; approval inbox modal also available.
  - Capped-turn banner with **Continue** action; terminal error card with Retry/Continue where applicable.
  - `Ask User` and MCP elicitation cards appear inline when active.
  - Assessment summary card and task sidebar surface live progress.
- Streaming behavior:
  - Deltas coalesced (50ms / 4KB default, Smart Agent adjusts interval).
  - Retry emits reset/retry events so partial text does not duplicate.
  - Stop cancels active turn and worker cancel tree; queued input remains available.

### Composer

- Multiline textarea (`#chat-composer-input`), Enter sends, Shift+Enter inserts newline; Ctrl/Cmd+Enter also sends.
- Disabled while unavailable; streaming placeholder queues input instead of rejecting.
- Slash commands: `/` opens filtered command menu; Tab/Enter completes; Esc dismisses.
- Mentions: `@` opens attachments/file picker; lazy folder expansion; exact filename/path resolution matches gateway closed set.
- Attach button opens OS picker; auto-detects folder/image/text target/sample; attachment errors surface.
- Controls:
  - Autonomy mode selector (plan / cautious / standard / full) with mode-specific styling.
  - Model flyout lets user pick/switch active model.
  - Send/Stop button; Stop cancels active work.
  - Queue UI shows pending turns, allows remove/requeue.
- Chat/private banner and shortcut hints reflect current context.

Screenshots: `28-chat-split-dark.png`, `29-chat-solo.png`, `30-tasks-solo.png`, `05-private-session.png`, `53`–`58` real streaming/final states.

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

Screenshots: `28-chat-split-dark.png`, `31-task-sidebar-surface.png`, `32-task-sidebar-findings.png`, `33-task-sidebar-tasks.png`, `17-operations-agents.png` (global Agents view), `57-real-assessment-with-tree.png`.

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

Screenshots: `36-task-drawer-overview.png`, `37-task-drawer-results.png`, `38-task-drawer-logs.png`, `39-task-drawer-files.png`, `40-task-drawer-detection.png`, `41-task-drawer-agents.png`, `61`–`63` real task drawer.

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

| Tab | Behavior | Screenshot |
|---|---|---|
| Overview | Authorized Scope status/definition/enforcement, scope configuration modal, assessment target evaluation through backend `ScopeEvaluate`, project facts (chats/reports/active/completed tasks), project activity, recent chats/tasks, reports/storability states | `06`, `07`, `59` |
| Chats | Project-scoped conversations with open action and New chat | `08` |
| Runs | Shared `RunsPanel` scoped to registered project; Run detail, timeline, tasks, agents, gates, parent/children, Workbench open | `09` |
| Assets | Project-scoped asset inventory/detail, observations, edges, coverage, related findings/evidence | `10` |
| Findings | Project-scoped findings CRUD, lifecycle state transitions, evidence list, affected assets, export markdown, retest/history | `11` |
| Reports | Report history for project, open report, export HTML, export STIX, compare two snapshots | `12` |

### Loading/error/empty invariants

- Project-scoped async requests have sequence/project-ID guards so late responses never populate a newly selected project.
- Loading, empty, and actionable error states include Retry where recoverable.
- Scope/status UI uses backend status values; project/chat/asset membership is explicitly not authorization.

Screenshots: `06`–`13`, `59-project-aryakun-real-dark.png`.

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

Screenshots: `23`–`27`, `60-workbench-aryakun-files.png`.

---

## 10. Operations workspace

Global runtime observability, independent of Project Workspace.

### Tabs

| Tab | Behavior | Screenshot |
|---|---|---|
| Runs | Global Runs inventory with search/status/trigger/project filters, refresh; selecting a Run loads detail: status/trigger/pending gates/error, timestamps/duration, outcome JSON, context links (open project/workbench/assets/findings/reports/conversation), counts, task list, agent list, gate list, timeline of `run:event` events, parent/children | `14`, `15` |
| Tasks | Recent tasks (bounded task list), search across tool/ID/run/chat/project, status/project filters, refresh; rows show Run/gate/status/params count and open Task/Run | `16` |
| Agents | Persisted agents inventory, role/status/objective/conversation/run links, open chat/run | `17` |
| Approvals | Independent gate queue; per-task approve/deny; no batch-all controls in Operations approvals; pending count in tab badge | `18` |

### Approval Inbox modal

- `Ctrl+G` or rail pending badge opens modal listing all pending confirmation gates regardless of active conversation.
- Per-gate details and Allow/Deny controls; no implicit approval; queue state refreshes via task events.

Screenshots: `14`–`19`.

---

## 11. Library workspace

One catalog over backend contracts.

### Tabs

- **Tools** (`20-library-tools.png`):
  - Catalog/search/category filters; tool detail with risk, binaries/availability requirements, params manifest, tactic/MITRE metadata.
  - Availability derives from external binary checks only; Copy/use in conversation action; Add to workflow seeds Playbook editor.
- **Playbooks** (`21-library-playbooks.png`):
  - Saved playbooks list/search; create/edit/delete; per-step tool and param editor with required/missing badges, enum/bool/json inputs, chained slot display.
  - Validation/inspection via backend (`PlaybookInspect`/`PlaybookValidate`), project/conversation selection, explicit Run in new conversation/Runs, linked Run navigation.
  - Empty/loading/error/dirty states; stale request guards.
- **Integrations** (`22-library-integrations.png`):
  - Provider summary and Custom providers list (masked credentials) plus MCP server status/tool counts.
  - Links into Settings API/MCP tabs; copy/reference actions; no secret values exposed.

---

## 12. Settings page

Full-screen overlay with header (Back to Workspace, title, theme switcher), left category nav, right scrollable content.

### Tabs

| Tab | Primary behaviors | Screenshot |
|---|---|---|
| Basic | Workspace info/path/DB size, theme/appearance, general preferences | `42-settings-basic.png` |
| Performance | Smart Agent/performance controls and explanatory copy | `44-settings-performance.png` |
| API & Provider | Built-in provider and custom provider master-detail; provider activation/test/balance/models; custom provider add/edit (stored key never prefilled); preset quick-add | `43-settings-api-provider.png` |
| Shell & Security | Deny list tools, path deny list, shell/native bypass, computer-control opt-in/confirmation, dangerous-action posture | `45-settings-shell-security.png` |
| MCP Servers | Server config editor, env/headers masked, add/remove, presets, import parser, test connection, restart, diagnostics, OAuth connect/disconnect/status, enable/risk/allowlist | `46-settings-mcp.png` |
| Bug Hunting Platform | Global/project mode controls, HackerOne token (never pre-filled/displayed), platform login/status | `47-settings-platforms.png` |
| Playbooks | Playbook management shortcut/embedded panel | `48-settings-playbooks.png` |
| Skills | Discovered skills, enable/disable toggles, usage counts, open folder | `49-settings-skills.png` |
| Privacy & Audit | Audit export, workspace/private-session data posture, local-only messaging | `50-settings-privacy.png` |
| Desktop | Notifications, close-to-tray, start-at-login, platform availability status | `51-settings-desktop.png` |

Interactions:

- Esc closes settings; focus trapped inside; category switch resets content scroll.
- Secret fields are never pre-filled; masked/empty saves preserve stored credentials; new values explicitly replace.
- Nav supports wheel forwarding to content pane when nav cannot scroll.

---

## 13. Global overlays and dialogs

### Command palette (`Ctrl/Cmd+P` or `Ctrl/Cmd+K`)

- Focus-trapped search modal.
- Categories: All, Actions, Chats, Projects, Tasks.
- Fuzzy scoring: exact > prefix > word-boundary/substring > subsequence.
- Actions include Home, Operations, Create project, New chat, New private session, focus composer, workspace modes, tile focus/solo, approval inbox, task toggle, sidebar toggle, Settings, shortcuts, attack matrix, export report, cancel active task.
- Keyboard: type to filter, arrows navigate, Enter runs, Esc closes; background dims.

`03-command-palette.png`.

### Create Project modal

- Project name input (max 80 chars), validation/disabled state, explanatory note “project is storage/organization, not an authorization boundary”.
- Advanced disclosure allows opening an existing folder via OS directory dialog.
- Submit creates managed project and opens Project Workspace; errors stay inline.
- `04-create-project-modal.png`.

### Shortcuts modal (`Ctrl+/` or `?` outside inputs)

- Grouped shortcut cheatsheet; Escape closes; focus trap.
- `34-shortcuts-modal.png`.

### ATT&CK coverage matrix (`Ctrl+Shift+A`)

- Matrix overlay summarizing observed techniques/tasks from backend/report data; Esc closes.
- `35-attack-matrix.png`.

### Approval inbox modal (`Ctrl+G`)

- Global pending gate queue with per-task Allow/Deny and details navigation.
- `19-approval-inbox-empty.png` + `18-operations-approvals.png`.

### Authorized Scope panel

- Project-scoped modal opened from Project Workspace header/overview.
- Shows Bug Hunting override, program metadata, manual/synced scope entries, exclusions, scope sync, HackerOne token handling, Auth Profiles (masked credential values, add/remove, verify URL), Save confirmation/dirty guard.
- `13-project-authorized-scope.png`.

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
| Settings | per-tab async data | empty provider/MCP/skills states | inline saved/test/error feedback | dirty/saving/busy states | status messages/current values |

---

## 16. Real LLM test exercised from the native UI

### Test setup

- Opened native Wails build with existing workspace `AGENT1337_WORKSPACE=/home/aryakun/Agent1337` and existing profile/database.
- Provider used existing active custom provider configuration; stored API key was never displayed or copied into screenshots.
- First prompt targeted `https://aryakun.site` in existing **Labs** project, whose loaded Authorized Scope covers only `www.vinted.com`, `www.vinted.net`, `www.vintedgo.com`.
- Observed correct scope behavior: agent loaded `scope-discipline`/recon skills, refused active reconnaissance, asked a scope question, and did not spawn workers or execute tasks. The ask-user timeout produced a safe refusal summary. Screenshot: `52-real-task-scope-blocked.png`.

### Authorized assessment run

- Created a new project **aryakun.site Review** in the existing workspace (`/home/aryakun/Agent1337/Projects/aryakun-site-review`).
- Added explicit Authorized Scope entries for `aryakun.site` and `*.aryakun.site` with Bug Hunting mode enabled for that project only.
- Sent a non-destructive assessment prompt requesting HTTP, DNS, TLS, and web-hardening checks, explicit worker delegation, and no brute force/destructive actions.
- Real run data recorded:
  - Conversation: `c_01MAF3N4YSP119SM5K6R087CHS`
  - Run: `run_01MAF3N50PAP2BR7SVP1XVZ3CB` (capped at iteration cap; Continue/Agent results retained)
  - Orchestrator: `ag_01MAF3N50TKW2MX8DKRKJ6E3KT`
  - Worker 1 (DNS/TLS): `ag_01MAF3NT8RS9HCP3W1MVQH2Q90`
  - Worker 2 (HTTP/hardening): `ag_01MAF3NYBEAK9KDYK2HJ636827`
  - Tasks: `http_probe`, `dns_enum`, `hardening_web`, `tls_inspect` — all completed.
- A follow-up prompt asked the orchestrator to collect worker results and summarize them (`run_01MAF4YATJ9B5RV5EVPZWX81T9`, completed).
- A further follow-up produced a concise client-ready summary while live streaming (`run_01MAF55CZD87SFPR2D347V4KE3`, completed).
- Observed non-destructive results as reported by the agent/tools:
  - DNS enumeration: no subdomains found; 10 queried names had no DNS record.
  - TLS: certificate CN `aryakun.site`, ~32 days remaining at inspection time.
  - HTTP probe: HTTP and HTTPS returned 200; Laravel detected.
  - Web hardening: one missing security header reported; summary did not identify the exact header.
  - No tool errors reported.
- Captured progress screenshots during live streaming (`53`–`56`), final conversation with agent/tasks tree (`57`), client-ready summary (`58`), Operations Runs/Agents/Tasks/Run detail (`14`–`17`), Workbench (`60`), and real task drawer (`61`–`63`).
- Test data written to existing workspace includes the new project and its conversation/workers/tasks/Runs, plus follow-up messages in the existing Labs conversation; a pre-test SQLite backup was saved outside Git at `/tmp/agent1337-user-db-backup-before-ui-audit.db`. The temporary private session created for screenshot `05` was purged on shutdown.

---

## 17. Screenshot index

Primary files in `docs/screenshots/`:

- `01-home-dark.png`, `02-home-light.png` — Home command center, dark/light.
- `03-command-palette.png` — Command palette categories/filter.
- `04-create-project-modal.png` — Create project dialog.
- `05-private-session.png` — Private/ephemeral session state.
- `06-project-overview-dark.png`, `07-project-overview-light.png` — Project Workspace overview.
- `08-project-chats.png`, `09-project-runs.png`, `10-project-assets.png`, `11-project-findings.png`, `12-project-reports.png` — Project tabs.
- `13-project-authorized-scope.png` — Authorized Scope panel.
- `14-operations-runs.png`, `15-operations-run-detail.png`, `16-operations-tasks.png`, `17-operations-agents.png`, `18-operations-approvals.png`, `19-approval-inbox-empty.png` — Operations surfaces.
- `20-library-tools.png`, `21-library-playbooks.png`, `22-library-integrations.png` — Library tabs.
- `23-workbench-files-dark.png`, `24-workbench-output-real.png`, `25-workbench-artifacts-real.png`, `26-workbench-terminal.png`, `27-workbench-light.png` — Workbench sections/themes.
- `28-chat-split-dark.png`, `29-chat-solo.png`, `30-tasks-solo.png` — Workspace/tile modes.
- `31-task-sidebar-surface.png`, `32-task-sidebar-findings.png`, `33-task-sidebar-tasks.png` — Task sidebar tabs.
- `34-shortcuts-modal.png`, `35-attack-matrix.png` — Global overlays.
- `36`–`41` — Task detail drawer tabs: overview, results, logs, files, detection, agents.
- `42`–`51` — Settings tabs (basic, API/provider, performance, shell/security, MCP, platforms, playbooks, skills, privacy, desktop).
- `52-real-task-scope-blocked.png` — Real scope-guard refusal state.
- `53`–`56` — Live streaming progress frames from the real authorized assessment.
- `57-real-assessment-with-tree.png`, `58-real-assessment-summary-final.png` — Real assessment task/agent tree and final summary.
- `59-project-aryakun-real-dark.png`, `60-workbench-aryakun-files.png` — New project and its Workbench.
- `61`–`63` — Real task drawer states.

Archived earlier sets remain under `docs/screenshots/archive/phase4/` and `docs/screenshots/archive/final/`.

---

## Stage E final verification

Final consolidated implementation and acceptance evidence are documented in
`DESIGN/STAGE_E_FINAL_ACCEPTANCE.md`; final native captures are indexed in
`docs/screenshots/phantom-purple-final/README.md`. Phantom CSS is organized as
ordered component modules under `frontend/src/app/phantom/` loaded through
`frontend/src/app/phantom.css`. Behavior contracts in this map are unchanged:
no backend, scope, gateway, approval, Run/Task lifecycle, filesystem security,
or terminal semantics were modified in Stage E.
