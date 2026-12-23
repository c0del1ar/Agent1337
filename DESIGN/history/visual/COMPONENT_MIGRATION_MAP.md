# Component Migration Map — Phantom Purple Stage A/B

> **Historical record.** This document records a completed stage of the Phantom Purple visual migration. The exhaustive native capture sets it references were retired during F.5 documentation consolidation; only the curated synthetic showcase in `docs/screenshots/showcase/` is retained. Keep this for engineering context; it is not an active implementation instruction.

Scope: benchmark surfaces implemented in this stage + shell touch-ups needed
for visual coherence. Everything else stays on legacy styles until its phase
in `CSS_CONSOLIDATION.md`.

---

## 1. Files changed in this stage

| Layer | File | Change |
|---|---|---|
| Tokens | `frontend/src/design/tokens.css` | Phantom Void + Moonlit Lilac palettes, new semantic/atmosphere/display tokens, compatibility aliases, contrast-verified status/brand text tokens. |
| Base | `frontend/src/design/base.css` | Sentence-case `.section-label`, focus ring, scrollbar, subtle typography defaults. |
| New area sheet | `frontend/src/app/phantom.css` | Component/area-scoped Phantom layer: shell atmosphere, Home, Chat trace, Agent graph, Operations. Tokens only, no `!important` unless documented. |
| Entry | `frontend/src/main.tsx` | Import `phantom.css` after legacy layers; document layer order. |
| Tests | `frontend/src/test/StyleLayers.test.ts` | Enforce 6-layer order, include `phantom.css` in duplicate check, forbid raw colors in `phantom.css`. |
| Tests | `frontend/src/test/DesignTokens.test.ts` | Existing contrast/scale checks continue; extend to new display tokens/surfaces if needed. |

## 2. Benchmark component map

### A. Home / Command Center — `frontend/src/components/chat/EmptyState.tsx`

| Current element | Baseline problem | Phantom treatment |
|---|---|---|
| `.empty-state` root | Centered stack, tiny badge, card-like sections | `.pp-home` editorial flow (max 1040px, left-aligned), orbital arc hero backdrop (aria-hidden pseudo-elements via CSS). |
| `.empty-logo-box`, `.empty-badge`, `.empty-title` | Badge/box clutter | Brand mark + quiet wordmark; mono-free badge line; Space Grotesk display title `New Mission`; no logo box. |
| `.hero-status` | Boxed strip/pills | Inline posture row: dot + labels separated by hairline/dividers; status text readable at 12–13px. |
| `.home-setup` / `.home-setup-step` | 4 bordered cards + concept cards | Flat two-column editorial rows with status dot, title, description, action; hairline separators; concept terms as a definition row. |
| `.home-recent` / `.home-row-btn` / `.home-task-chip` | Boxed rows/chips | Two hairline lists (projects/chats) with hover tint; active/completed tasks inline rows; counts as mono metadata, not cards. |
| `.mission-target-bar` | Boxed toolbar | Large focused target field integrated into canvas flow; single primary `Use prompt`; focus shows filament under-edge. |
| `.quick-grid` / `.quick-tile` | 4 raised cards with nested variant box | 2×2 flat workflow rows separated by hairlines; icon + sentence-case tag + title + description; `Variants` disclosure inline; no card fill/border. |
| `.empty-hints`, `.empty-note` | Pill hints + text | Quiet keyboard hint row (kbd chips minimal) and muted note. |

Behavior preserved: setup/scope/provider status, target input and prompt
priming, workflow presets, recent project/chat/task navigation, scope
banner, all test-visible text/roles (`New Mission`, badge line, `Assessment
Target`, `Use prompt`, `Set up your workstation`, `Continue work`, etc.).

### B. Chat / Inline Execution Trace

| Component / element | Baseline problem | Phantom treatment |
|---|---|---|
| `ChatArea` wrapper | No area marker | Add `pp-chat` class to `.chat-area-wrapper` (and empty wrapper) for scoped styling. |
| `MessageView` messages | Bubbles/boxed rows, loud headers | Scoped CSS in `.pp-chat`: assistant flat flow with subtle author line; user message marked by slim lavender rail + soft tint (no bubble), copy hidden until hover/focus. |
| `LiveTurn` `.zcode-turn-strip` | Mono pill | Inline hairline activity line: live dot, sentence-case status, tool count, mono timer. |
| `ZCodeToolRow` root `.zcode-tool` | Card-like row with nested badges | Add `pp-trace` marker; remove background/border; shared vertical trace thread via CSS; state node; flat row: tool name (sans 600), invocation preview (mono muted), state text, ElapsedTimer, task link, chevron. Keep pipeline step marker, gate classes. |
| Gate state `.zcode-tool--gate` | Multiple nested boxes | Single warning-tinted band with 2px amber left rail; reason/subject/consequence + Allow/Deny inline. Strongest visual weight. |
| Progress `.zcode-tool-progress` | Boxed bar | 2px inline progress filament under row. |
| Expanded `.zcode-tool-foldout` | Nested window/cards | One level-3 inset well (`--bg-inset`), hairline edge, radius 8px; sections separated by hairlines, not boxes. |
| `.zcode-foldout-metrics` | Grid of metric cards | Inline `label value` pairs in a flex-wrap hairline row; counters as inline mono text; no chips/boxes. |
| `.zcode-foldout-terminal` | Boxed terminal with chrome | Single bounded log area inside the well (no second border), internal scroll, mono 12.5px, levels semantic colors. |
| `.zcode-foldout-section-title` | Mono uppercase | Sans label, sentence case, quiet meta count. |
| `ToolInvocation` blocks | Nested card | Invocation block header/actions + single command/JSON line(s) inside the well; JSON toggle/copy preserved. |
| `ChatErrorCard` inside foldout | Double card | Integrated error band at top of well (coral rail/tint), retry action preserved. |
| `Composer` | Heavy console chrome | Scoped refinement: single elevated surface, filament top edge on focus-within, uniform 32px controls, quiet hint row. Behavior untouched. |

Behavior preserved: expand/collapse, approval/deny, retry, copy invocation /
copy info, task details link, live progress, bounded logs (live tail fetch),
error handling, keyboard/focus, test hooks (`.zcode-tool`, `--gate`,
`--pipeline`, `.zcode-tool-toggle`, `.zcode-tool-foldout`,
`.zcode-terminal-line`, `.zcode-term-msg`).

### C. Multi-agent visualization — `frontend/src/components/AgentTree.tsx`

| Element | Baseline problem | Phantom treatment |
|---|---|---|
| `.agent-tree` root | Card stack | Add `pp-agent-graph`; header flat with title (existing text "Multi-Agent DAG"), active count dot, caret. |
| `.agent-card` | Bordered/backgrounded repeated cards | Node row on surface: state dot, role label (retaining orchestrator/worker text), short ID (mono), objective summary, elapsed, status, cancel, caret. No card border/background; hover tint. |
| `.agent-children-list` | Indented cards | Connected graph: thin vertical/horizontal hairline connectors, indentation per real `parentId` depth only; retained existing connector markup styling. |
| `.agent-card-detail` | Nested drawer box | Flat detail under node, hairline top; result in single inset well (`pre`); footer metadata inline; copy/cancel/run actions preserved. |

Behavior preserved: expand/collapse, cancel subtree, copy objective, result
and failure display, parent/run links, elapsed ticker, persisted data only.

### D. Operations / Runs — `OperationsWorkspace.tsx`, `RunsPanel.tsx`

| Element | Baseline problem | Phantom treatment |
|---|---|---|
| `.operations-workspace` | Header + boxed tabs | Add `pp-ops`; compact editorial header; underline tabs with filament active marker. |
| `.runs-workspace` | Two panels with nested cards | Add `pp-runs`; split layout as flow: list column + detail, hairline divider rather than card boundaries. |
| `.runs-toolbar` | Heavy filter boxes | Unified control row: recessed search + compact selects + refresh ghost icon; no card wrapper. |
| `.runs-list` / `.runs-row` | Bordered card rows with multiple pills | Flat editorial rows with hairline dividers; selected row gets 2px filament rail + raised tint; status dot+label; trigger/context/meta inline; no per-row background/border. |
| `.runs-detail` / `.run-detail-head` | Boxed header + metadata grid cards | Flat header: status line, run ID display/mono, context, action links; metadata as inline definition row separated by hairlines; no boxes. |
| `.run-section` / `.run-entity-list` | Card sections + rows | Sections separated by hairline + heading; tasks/agents as flat rows with hover; agents show parent/role relation if present in data (existing fields only). |
| `.run-gate-list` / `.run-gate-row` | Nested gate cards | One warning band per gate (amber rail/tint) only while gate is relevant; actions inline. |
| `.run-timeline` | Boxed event list | Vertical trace thread with state dots, mono timestamps, labels, kind meta inline. |
| `.run-chip-row` | Boxed chips | Text-link rows with hairline separation for continuations. |

Behavior preserved: search debounce, filters, refresh, selection sync,
live run updates (`run:update`/`run:event`), loading/empty/error states,
all detail links (project, workbench, assets, findings, reports,
conversation, parent/child, task, agent/time-line links), all buttons/roles
used by tests.

### E. Shell / compositor touch-ups (visual only)

| Selector | Phantom treatment |
|---|---|
| `.compositor-root` / `.compositor-canvas` | Phantom Void canvas + static ambient spectral wash + faint measurement grid; compositor identity unchanged. |
| `.compositor-tile` | Hairline edge, solid Obscura surface, no drop shadow; focused tile uses filament edge/ring, subtle; header flat with sentence-case title (no uppercase mono). |
| `.compositor-rail` | Deep sidebar surface, hairline right edge; active destination marker = 2px filament rail; hover tint; logo mark subtle ambient ring. |
| `.sidebar` | Obscura surface, hairline edge; rows flat with hover tint; search recessed; New Chat primary style aligned. |
| `.compositor-statusbar` | Slim flat bar, hairline top, sentence-case metadata; semantic chips only for approvals/running/guard state. |
| `.composer` (scoped) | Elevated surface with focus filament; send primary accent; consistent controls. |
| Overlays (drawer/palette/modal) | Single elevated surface, solid, float shadow; restrained scrim (no blanket glass). |
| `.section-label` (base utility) | Inter sentence-case 12px/600, no uppercase mono look. |

## 3. Explicitly untouched in this stage

Project Workspace tabs, Library, Workbench, Settings, Task Detail Drawer
internals, Scope/Findings panels, Reports, Attack Matrix, Shortcuts modal,
Playbook editor/stepper, Find Engine/Approval Inbox internals. They inherit
only the global token palette/typography (so colors stay coherent) and keep
their existing structure pending later phases.

## 4. Behavior regression checklist

- [ ] Gate approve/deny (inline + inbox) works; optimistic rollback intact.
- [ ] Tool row expand/collapse, log tail fetch, copy info/invocation.
- [ ] Task details link opens drawer; run links navigate Operations.
- [ ] Agent tree expand/cancel/copy/open run.
- [ ] Runs search/filter/selection/live updates/parent-child navigation.
- [ ] Home setup, target prompt, workflow presets, recent navigation.
- [ ] Compositor shortcuts, workspace modes, sidebar resize/pin, theme toggle.
- [ ] Reduced motion honored; no console errors.

---

## Stage B.1 — Right Panel, Task Inventory & Home Refinement

Applied on top of Stage A/B without adding stylesheets or backend changes.

| Area | Files | Change |
|---|---|---|
| Session summary | `EngagementTile.tsx`, `phantom.css` | Removed card border/background; metrics are an inline group (`24 hosts · 0 open ports · 5 findings · 4 runs`) separated visually by a middle dot; flat severity bar/legend/targets; no metric boxes. |
| Execution task inventory | `TaskSidebar.tsx`, `phantom.css` | Each task is one flat editorial row: status node, tool name, concise target/input summary, status, progress/duration, ID, `Details ↗`, cancel when running. Selected row gets a subtle surface tint + single 2px Phantom filament; no per-task border/background/radius/shadow; legacy selected-row `!important` rules overridden with documented `legacy:` comments. |
| Pending approval | `TaskSidebar.tsx`, `phantom.css` | A pending_confirmation task renders as one warning band (warning rail, action description, reason, subject mono, consequence copy, Allow/Deny, Details). Uses existing `taskApprove`/`taskDeny` with optimistic decision + rollback/retry; no semantic change to gateway gates. |
| Workspace Context + Quick Scans | `TaskSidebar.tsx`, `phantom.css` | Context is a flat definition list (hairline rows, status dot + label for Scope Policy); Quick Scans are compact hairline launch rows with icon and chevron, not a 2×2 card grid. |
| Surface/Findings tabs | `phantom.css` | Flat sections/rows; only technical previews keep an inset well. |
| Agent graph integration | `AgentTree` + `OperationsAgents.tsx` + `phantom.css` | Right-panel graph tightened (hidden short ID in compact row, deeper connector indentation, flat detail with hairline left connector, single inset result); Operations Agents rows use the same flat rows/status nodes/no pill boxes. |
| Home signature | `EmptyState.tsx`, `phantom.css` | Hero copy capped beside a three-ring orbital/measurement reticle with crosshair lines and bottom filament; Assessment Target promoted to 54px target console with accent marker; workflow launch section has a header/hint and clearer title hierarchy; setup/recent stay flat. Active-work strip sits before launch. |
| Verification | `RightPanelInspector.test.tsx` | Tests right-panel status node/summary/progress/details, pending gate warning band + Allow API call, and Deny rollback/retry. |
| Captures | `the retired Stage B.1 capture set ` | Seven native captures covering Home dark/light with right panel, split task rows, Tasks Solo graph + list, pending approval, expanded task detail, and narrow compositor. |

---

## Stage B.1.1 — Semantic accuracy, narrow composer & task detail

| Area | Files | Change |
|---|---|---|
| Session metrics | `EngagementTile.tsx`, `EngagementTile.test.tsx`, `RightPanelInspector.test.tsx` | `summary.tasks` labeled `tasks` (not `runs`); regression test asserts terminology; provider row labeled `Model provider`. |
| Narrow composer / header | `Composer.tsx`, `Tile.tsx`, `phantom.css` | Left/right control groups wrap at narrow container widths; all controls stay reachable; model/effort triggers shrink and menus right-anchor; tile title ellipsizes with `title` tooltip and action buttons keep space. |
| Task Detail Drawer | `TaskDetailDrawer.tsx`, `task-detail/WorkersTab.tsx`, `phantom.css` | `.pp-drawer` scope: one elevated surface, editorial header, underline tabs, compact run summary with inline metrics, flat hairline sections and flat rows, one technical inset per tab; preserved all actions/data and added light-theme corrections. |
| Captures | `the retired Stage B.1.1 capture set ` | Nine native captures: Home dark/light, right-panel metrics, 900px and 760px narrow, drawer overview/results/logs, approval state. |

---

## Stage B.1.2 — Results readability & summary terminology

| Area | Files | Change |
|---|---|---|
| Results table (normal width) | `phantom.css`, `ResultsTab.tsx` | Fixed table layout stabilized; column widths rebalanced; action column never breaks words; `Finding` button stays inline; horizontal scroll retained inside wrapper when needed. |
| Results (narrow drawer) | `ResultsTab.tsx`, `phantom.css` | `data-label` on all result cells + container-query compact stacked rows with clear field labels at drawer width ≤ 540px; expanded detail remains one inset surface. |
| Summary terminology | `OverviewTab.tsx`, `TaskSummaryTerminology.test.tsx` | `Run summary` renamed to `Task summary` (single-task data); regression test enforces terminology. |
| Captures | `the retired Stage B.1.2 capture set ` | Results normal/narrow/expanded + Overview in dark and light. |


---

## Stage C — Global Compositor & Contextual Surfaces

Pre-edit audit and selector inventory: `DESIGN/history/visual/STAGE_C_SHELL_AUDIT.md`.

| Area | Files | Change |
|---|---|---|
| Navigation rail | `NavigationRail.tsx`, `phantom.css` | Destinations grouped as Home / Projects / Operations / Library; utility tools and workspaces 1–3 separated with instrument captions. Active destinations expose `aria-current="page"`, 2px filament + right diamond + heavier icon stroke; open toggles get an end dot; running count and approval count are numeric badges; workspace buttons carry `aria-pressed` and use the 12px mono token (inline 11px removed). No rounded-square active chip. |
| Sidebar | `Sidebar.tsx`, `phantom.css` | Calm editorial header and flat tonal New chat row, quiet Private session row, recessed search, tree connectors + indentation for project chats, current project and conversation marked by filament rail + weight, hover/focus-revealed delete, explicit `More` project action label (not an unexplained icon), plain mono counts, flat approvals inbox, wider hit-area resize handle. All callbacks/state/search/keyboard traversal preserved. |
| Compositor frame | `phantom.css` (§1 + §9 consolidation) | Split group is one framed surface; inner tiles are borderless regions separated by a hairline gutter with a visible drag handle; right panel uses the contextual surface token. Solo tile stays one framed surface. Focused split region uses an inset filament ring; inactive dot is hollow; header 40px with sentence-case 13.5px title. |
| Right panel | `phantom.css` (§1/§8) | Frame/header relationship via `data-tile-id="tasks"` contextual surface; flat inspector (§8) unchanged: inline metrics, task rows, gate warning band, context, quick scans, graph, tabs. Close/reopen retains selected rows. |
| StatusBar | `StatusBar.tsx`, `phantom.css` (§1 + §12) | Critical group always inline: workspace mode, full access, guard/scope, pending approvals, running count. Secondary group (tile/solo, project context/size, provider, palette) flows inline wide and becomes an accessible `Details` disclosure popover ≤1120px (`aria-expanded`, `aria-controls`, Escape/outside click/action close). Flat typography with hairline separators; only the approval band keeps an alert treatment. ≤640px wraps instead of clipping. |
| Shared overlays | `phantom.css` (§12), no new stylesheet | One `--scrim`, solid `--surface-elevated` modal surface, 10px radius, overlay shadow, no glass blur, consistent header rhythm/close buttons, edge drawer slide vs centered fade+scale, `overscroll-behavior: contain`, scoped reduced-motion coverage. Task Detail Drawer remains the reference and loses legacy backdrop blur. |
| Tests | `StageCShell.test.tsx` | Rail grouping/aria/counts; StatusBar disclosure/Escape/action close; Sidebar current project/conversation/tree semantics. |
| Captures | `the retired Stage C capture set ` | Native Wails 14 required views + 520px floating compositor evidence. |


---

## Stage D.1 — Project & Investigation Workspace

Pre-edit audit and selector inventory: `DESIGN/history/visual/STAGE_D1_PROJECT_AUDIT.md`.

| Area | Files | Change |
|---|---|---|
| Project shell | `ProjectWorkspace.tsx`, `phantom.css` | Root `.pp-project` + `data-project-tab`; compact 62px editorial header with plain folder mark; floating Project Details disclosure; flat underline tabs (shared selector group with Operations tab rules); max-width 1280px flow on the workspace surface. |
| Overview | `phantom.css` | `.project-panel` no longer a bordered card; hairline-separated sections; scope status is dot + label without pill box; target-check results are left-rail rows; facts are a hairline inline strip; recent activity is flat editorial rows. |
| Assets | `ProjectAssetsPanel.tsx`, `phantom.css` | Scope marker `.pp-project-assets`; editorial inventory table header + rows with Type, Asset (+ context), Last seen; shared split surface with hairline divider and flat detail column. Detail hierarchy: identity → observation context → related findings → related assets → coverage and provenance; one inset only in metadata/technical pre. Explicit observed-asset ≠ Authorized Scope note retained. |
| Findings | `ProjectFindingsPanel.tsx`, `phantom.css` | Scope marker `.pp-project-findings`; flat list rows with selected filament; severity (`pp-severity`, filled semantic dot + status color) distinct from confidence (`pp-confidence`, hollow marker + muted label); flat detail column with description → affected assets → supporting evidence → remediation → lifecycle → technical details → history/retests; flat prose container styled directly (MarkdownBody renders fragments, no `.md` wrapper). |
| Evidence | `EvidenceList.tsx`, `phantom.css` | Scope `.pp-evidence-list`; evidence item kind modifier + data attribute; metadata-first rows separated by hairlines; availability dot + label; one inset well for revealed traffic/attachment detail, with borderless `pre` sections inside; redaction and explicit-reveal logic untouched. |
| Reports | `ProjectWorkspace.tsx`, `ReportCompareModal.tsx`, `phantom.css` | Reports history is a flat row list with explicit header row, comparison checkbox, date/file/tasks/path, secondary Open/Workbench actions; export actions remain in panel header. Comparison modal internals flattened: inline coverage summary, hairline technique/table rows, plain semantic deltas; fixed inline 11px footer button to token size. |
| Tests | `ProjectWorkspace.test.tsx`, `ProjectAssetsPanel.test.tsx`, `ProjectFindingsPanel.test.tsx`, `EvidenceList.test.tsx` | Added structural regression assertions for project root/tab attribute, report rows, asset detail section order/seen markers, findings severity/confidence markers + detail order, and evidence scope/kind markers. |
| Captures | `the retired Stage D.1 capture set ` | 17 native captures covering Overview dark/light + details, Assets dark/light + provenance, Findings + evidence reveal, Reports history, narrow 760/520, tab navigation, empty assets/reports, and error reports/findings. |

---

## Stage D.2 — Library Workspace

Pre-edit audit and selector inventory: `DESIGN/history/visual/STAGE_D2_LIBRARY_AUDIT.md`.

| Area | Files | Change |
|---|---|---|
| Library shell | `LibraryWorkspace.tsx`, `phantom.css` | Root `.pp-library` + `data-library-tab`; compact editorial header and shared underline tabs extended from the `.pp-ops` tab rule group. One permanent rail destination with Tools / Playbooks / Integrations; no Workbench rail item. |
| Tools | `ToolsLibrary.tsx`, `phantom.css` | Root `.library-split.pp-library-tools`; flat editorial inventory with dynamic count, richer capability/binaries search, and category/availability/privilege filters; selected filament; contextual detail identity → Availability & requirements → parameters → restrictions; optional parameter schema collapsed behind progressive disclosure; one technical JSON inset. Availability remains binary readiness only; actions seed conversation/workflow text and never execute tools directly. |
| Playbooks | `PlaybookLibrary.tsx`, `phantom.css` | Root `.library-split.pp-library-playbooks`; per-playbook backend `playbookInspect` row state (`Valid` / `Dependency unavailable` / `Needs attention` / `Unavailable`), `Project required` metadata, connected vertical workflow sequence with numbered nodes and hairline field rows, required/optional inputs/dependencies/constraints preserved, and inline pre-execution summary (project, conversation, steps, validation). Existing `PlaybookRun → Run → Tasks → Operations`, validation/revalidation, save/delete, and config semantics unchanged. |
| Integrations | `IntegrationsLibrary.tsx`, `phantom.css` | Root `.integrations-library.pp-library-integrations`; provider/custom provider/MCP sections as flat flow with hairline-separated rows, inline facts, real status dot+label, compact actions; MCP tools/diagnostics are one inset technical well. Masked credentials, omission/replacement, provider activation/test, MCP enable/disable/restart/test/diagnostics behavior untouched. |
| Tests | `Phase4LibraryWorkbench.test.tsx` | Added scope/root markers, dynamic count, optional-parameter disclosure, privilege filter, binary/capability search, Playbook row requirement/state, pre-execution summary, and connected workflow structural assertions. |
| Captures | `the retired Stage D.2 capture set ` | 24 native captures: Tools 01–07, Playbooks 08–13, Integrations 14–19, responsive 20–24, plus dark/light representatives. |

---

## Stage D.2.1 — MCP Startup Recovery, Integration Presentation & Playbook Run Verification

| Area | Files | Change |
|---|---|---|
| MCP startup lifecycle | `main.go`, `internal/mcp/startup_test.go`, `integrations_binding_test.go` | Startup now calls `mcpMgr.Reload(context.Background())` after spill/emitter/gateway/agent wiring, loading persisted `mcp.servers` before the initial probe. Regression tests cover fresh-Manager cold start, enabled probing, disabled non-launch, isolated failures, status accuracy, repeated reload/session reaping, and masked bindings. |
| Integrations rows/diagnostics | `IntegrationsLibrary.tsx`, `phantom.css` | Row actions wrap within rows at all audited widths; default error state shows semantic Error + short human summary + recovery hint; full sanitized error, transport/target, counts, and stderr stay in a flat Diagnostics disclosure landmark. |
| Tools filters | `ToolsLibrary.tsx`, `phantom.css` | Four filters are grouped under a labeled filter group with custom chevrons and token-based transparent controls instead of gray native-looking selects; behavior and responsive layout preserved. |
| Playbook verification | fixture only | `Surface Recon` run generated two persisted scanner Tasks with matching `run_id` and project scoping; no runtime semantics changed. |
| Captures | `the retired Stage D.2.1 capture set ` | 12 native captures: Integrations dark/light, connected/disabled/error/expanded diagnostics, credential replacement, Tools filters dark/light, narrow 760/520 actions, and Operations Run with Tasks. |

---

## Stage D.3 — Contextual Workbench

Pre-edit audit and contract inventory: `DESIGN/history/visual/STAGE_D3_WORKBENCH_AUDIT.md`.

| Area | Files | Change |
|---|---|---|
| Workbench shell | `WorkbenchPanel.tsx`, `phantom.css` | Root `.pp-workbench`; sentence-case project context, flat origin kind + label, contextual Return label, shared underline tabs extended from the `.pp-ops` group. Visited panes remain mounted hidden behind `.wb-panel` wrappers so Files/Output/Artifacts state survives tab switches; request/project changes reset panes. |
| Files | `WorkbenchPanel.tsx`, `phantom.css` | Lazy expandable project tree using the existing `workbenchFiles(projectId, relPath)` contract; nested indentation/tree connectors, folder chevrons, inline type/size, selected filament, loading/error/empty folder states, breadcrumb root reset, bounded listing note. Preview is one header + one technical well for text/image/hex with backend truncation notices. |
| Output | `WorkbenchPanel.tsx`, `phantom.css` | Flat task identity/facts/provenance, sentence-case facts, counters as inline semantic labels, shared Phantom logs/results tabs, tokenized filters, one bounded log well and one results table well; contracts, filters, paging, run/task links unchanged. |
| Artifacts | `WorkbenchPanel.tsx`, `phantom.css` | Flat artifact inventory rows with inline kind/size/tool/date/path and selected filament; provenance facts include Project; flat related reports/findings rail with hairline rows; bounded artifact preview unchanged. |
| Terminal | `WorkbenchPanel.tsx`, `phantom.css` | Intentional deferred state with boundary list and gateway `shell_run`/Playbook guidance; no inputs, PTY, or execution path added. |
| Context | `App.tsx` | Task-origin Workbench now remembers the originating Task id and restores the Task drawer on Return/close; explicit Run/Finding/Project navigation clears restore state; Escape uses the same close path. |
| Tests | `WorkbenchD3.test.tsx` | Added tree expansion/preview/empty/error/loading tests, pane-state retention across tabs, project-switch reset, Task drawer restore, Run return context, bounded preview, and Phantom narrow CSS ownership assertions. |
| Captures | `the retired Stage D.3 capture set ` | 17 native captures covering Files dark/light, selected tree, text/image/binary/bounded previews, Output, Artifacts inventory/preview, Task/Run entry, Return restoration, deferred Terminal, and 900/760/520 narrow layouts. |

---

## Stage D.3.1 — Workbench selection visibility & filter consistency

- `WorkbenchPanel.tsx`: `FilesPane` tracks selected rows by `data-file-path`
  and minimally adjusts the internal `.wb-tree` `scrollTop` when a file is
  selected or restored via `initialPath`; pending scroll clears after the row
  is found, so unrelated folder expansion and user scrolling are not
  interrupted. Output status, Run scope, and log-level selects now use the
  shared token-based select wrapper + chevron.
- `phantom/01-shell.css` + `phantom/11-workbench.css`: shared
  `.pp-select-control` filter select primitive (formerly scoped
  `.library-select-wrap`) and Workbench layout-only flex select sizing, intentional
  narrow wrapping, and corrected stacked filter-row flex behavior.
- Tests: `WorkbenchD3.test.tsx` adds deeply nested initial path scroll,
  final-file selection scroll, unrelated expansion non-jump, and Output filter
  wrapper/label coverage.
- Captures: `the retired Stage D.3.1 capture set ` (6 native captures).

---

## Stage D.3.1.1 — Final Workbench selection visibility & Output filter fix

- `WorkbenchPanel.tsx`: effective tree viewport is the intersection of the
  `.wb-tree` scroll container and every clipping ancestor rect (excluding
  border widths); selection scroll is minimal, scheduled post-commit, and only
  runs for a new selection or initial-path restoration. Clipping ancestors and
  last-row bottom cushion are covered by regression tests at simulated
  900/760/520 tree heights.
- `phantom.css`: fixed stacked filter search flex cascade ordering and added
  tree bottom scroll cushion; all Workbench filter CSS remains owned by §15.
- Captures: `the retired Stage D.3.1.1 capture set ` (9 native captures,
  including dark/light representatives).

---

## Stage E — Final design-system consolidation

- Phantom layer is now 11 ordered modules under `frontend/src/app/phantom/`
  behind the `app/phantom.css` entry point, preserving exact cascade order:
  shell → home → chat/agents → operations/guards → light corrections →
  right panel/composer → task drawer/results → overlays → project → library →
  workbench.
- Ownership map: shell/compositor/Home/Chat/Operations/Right Panel/Task Drawer/
  overlays/Project/Library/Workbench ownership is documented in
  `STAGE_E_CSS_AUDIT.md` §B and `STAGE_E_FINAL_ACCEPTANCE.md`.
- Legacy cleanup: dead `.agent-row*`, `.msg-*`, `.tool-chip*`, `.onboard-list`
  rules removed from `shell.css`; selection rules deduplicated; visible small
  legacy labels tokenized; `!important` reduced and budget-guarded.
- Verification: 20 final native captures in
  `the retired Stage E final capture set `; `STAGE_E_FINAL_ACCEPTANCE.md`
  records accessibility/responsive/verification outcomes.
