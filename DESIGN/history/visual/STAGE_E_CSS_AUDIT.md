# Stage E — Final CSS Architecture Audit

> **Historical record.** This document records a completed stage of the Phantom Purple visual migration. The exhaustive native capture sets it references were retired during F.5 documentation consolidation; only the curated synthetic showcase in `docs/screenshots/showcase/` is retained. Keep this for engineering context; it is not an active implementation instruction.

Audited at `feat/design/phantom-purple-foundation` / `8f24c68` before Stage E
consolidation edits. Branch matches `origin/feat/design/phantom-purple-foundation`;
the only untracked files are the pre-existing `.codebase-memory/` and
`.github/hooks/`.

## A. Stylesheet inventory

Load order (enforced by `test/StyleLayers.test.ts`, imported in
`frontend/src/main.tsx`):

`design/tokens.css → design/base.css → app/shell.css → app/compositor.css → app/premium.css → app/phantom.css`

| Sheet | Lines | Rule blocks* | `!important`** | Raw colors*** | Media / container | Role |
|---|---:|---:|---:|---:|---|---|
| `design/tokens.css` | 318 | 5 | 0 | 90 (authoritative palette primitives) | 1 / 0 | Authoritative token layer: color, typography, spacing, radius, elevation, motion, focus, status, geo map; dark Phantom Void + light Moonlit Lilac + compatibility aliases. |
| `design/base.css` | 194 | 29 | 10 | 0 | 1 / 0 | Reset, base element/typography rules, focus-visible ceiling, reduced-motion catch-all, scrollbar, selection, shared `.mono`/`.pill`/`.section-label` utilities. |
| `app/shell.css` | 9,719 | 1,336 | 46 | 112 | 3 / 4 | Legacy gen-1 structural and visual base: shell/sidebar/chat/composer, agent tree, task cards/drawer, chat tools, project workspace structure, Phase 4 Library + Workbench structure. Compatibility layer; frozen except evidence-backed cleanup. |
| `app/compositor.css` | 4,059 | 558 | 117 | 113 | 4 / 1 | Legacy gen-2 compositor frame, split gutters, rail, status bar, overlays, settings, scope/findings/report history, playbook graph, surface graph. Compatibility layer. |
| `app/premium.css` | 9,672 | 1,399 | 77 | 387 | 3 / 3 | Legacy gen-3 skin/override passes, drawer instrumentation, light-theme corrections, toasts, attack matrix, settings inputs. Compatibility layer with high raw-color/override density. |
| `app/phantom.css` | 13,307 | 1,843 | 59 | 0 | 11 / 9 | Active Phantom Purple area-scoped layer. 15 sections spanning shell, Home, chat, agent graph, Operations, responsive/accessibility guards, light corrections, right panel, composer, Task Drawer, results, overlays, Project, Library, Workbench. |

\* Top-level rule blocks counted by the guard parser; `{` totals including
media/nested blocks: shell 1,357, compositor 579, premium 1,416, phantom 1,863.
\** Actual declaration occurrences outside comments. `grep` line counts are
higher for `phantom.css` (78 lines) because comment lines mention `!important`.
\*** Tokens in `tokens.css` are legitimate palette primitives (`#hex`,
`rgba()`, gradients); `phantom.css` and `base.css` contain zero raw color
literals. Legacy raw literals remain compatibility debt on the burn-down list.

No additional stylesheet exists. CSS is imported only through `main.tsx`
(plus `?raw` imports in style guard tests/Workbench guard test).

## B. Component ownership map

| Area | Active Phantom owner | Legacy structural/style dependencies still present |
|---|---|---|
| Navigation Rail | `phantom.css` §1 (`.compositor-rail`, `.rail-*`) | `compositor.css` rail base dimensions; `premium.css` legacy overrides guarded in phantom |
| Sidebar | `phantom.css` §1 (`.sidebar`, `.conv-*`, project tree rows) | `shell.css` sidebar base layout; `compositor.css` drawer overlay/pinned geometry |
| Compositor frame | `phantom.css` §1 (`.compositor-root/canvas/tile/split/gutter`) + §12 shell guards | `compositor.css` react-resizable-panels geometry; `premium.css` legacy glass overrides |
| StatusBar | `phantom.css` §1 + §12 (critical group, secondary `Details` popover) | `compositor.css` shell bar layout; `premium.css` legacy status skins |
| Home / Command Center | `phantom.css` §2 | `shell.css` home command-center base; `premium.css` old hero overrides guarded in scope |
| Chat + composer | `phantom.css` §3 + §9 (narrow composer) | `shell.css` chat layout/composer base; `premium.css` legacy composer/chat skins |
| Tool Execution Trace | `phantom.css` §3 (`.pp-chat .pp-trace`, tool rows/foldouts) | `shell.css` invocation/terminal structure; `premium.css` old foldout rules |
| Agent Tree | `phantom.css` §4 (`.pp-agent-graph`) | `shell.css` agent tree base; legacy `.agent-row`/old list styles are dead (see D) |
| Operations / Runs | `phantom.css` §5 (`.pp-ops`, `.pp-runs`) | `shell.css` operations list/timeline structure; `compositor.css` run detail/seed tables |
| Tasks + Right Panel | `phantom.css` §8 (`.pp-task-panel`) | `shell.css`/`compositor.css` legacy task card/sidebar base |
| Task Detail Drawer | `phantom.css` §10-11 (`.pp-drawer`, results table) | `shell.css` drawer structure; `premium.css` glass/override blocks explicitly cut in §10 via documented `!important` |
| Project Workspace | `phantom.css` §13 (`.pp-project`) | `shell.css` project workspace layout/form/search base |
| Assets | `phantom.css` §13 (`.pp-project-assets`) | `shell.css` asset inventory/detail structure |
| Findings | `phantom.css` §13 (`.pp-project-findings`) | `shell.css` findings list/editor/lifecycle structural base |
| Evidence | `phantom.css` §13 (`.pp-evidence-list`) | `shell.css` evidence metadata/disclosure layout |
| Reports | `phantom.css` §13 (`report-compare-modal` internals) + §12 overlay shell | `shell.css` report history layout; `compositor.css` compare modal base |
| Library | `phantom.css` §14 (`.pp-library`, Tools/Playbooks/Integrations) | `shell.css` library split/catalog/detail/toolbar/integration base layout |
| Workbench | `phantom.css` §15 (`.pp-workbench`) | `shell.css` Workbench structural split/scroll/layout base; `phantom.css` §12 overlay shell |
| Settings / scope/findings panels | **Legacy-only** (not part of approved migrated areas yet) | `compositor.css` settings/scope/findings/playbook graph; `premium.css` settings provider/form/drawer rules |
| Shared overlays/menus | `phantom.css` §12 (shared scrim/elevated/modal header/focus/motion) + §1 menu/popover surfaces | `compositor.css`/`premium.css` structural overlay positioning and legacy glass overrides |
| Shared buttons/inputs/utility controls | `base.css` `.pill`/`.section-label`/`.mono`; area-scoped Phantom rules; compositor composer triggers | `shell.css` `.btn*`/`.input`/`.icon-btn` base; `premium.css` control polish; some legacy surfaces intentionally still use those definitions |

## C. Selector conflicts

- **Cross-sheet overlap:** 489 selectors appear in two or more sheets; most are
  intentional migration overrides in `phantom.css` over legacy shell/compositor/
  premium. Highest-overlap groups: compositor shell (`.compositor-*`,
  `.sidebar-*`, `.statusbar-*`), overlays/drawers (`.palette*`, `.drawer-*`,
  `.approval-*`, `.settings-*`), and migrated D.1-D.3 areas.
- **Within-phantom repetition:** 180 selectors repeat within the 15 sections
  (213 extra occurrences). These are almost all intentional responsive/state
  overrides (e.g. `.pp-workbench .wb-pane-grid` base + 900px media override,
  `.pp-project .project-finding-filters .input` base + narrow override,
  `.pp-home .quick-grid` base + responsive). They are not dead CSS.
- **Identical rule bodies:** 216 repeated declaration bodies inside
  `phantom.css` are simple utility-equivalent declarations across different
  components; `StyleLayers.test.ts` verifies no identical selector+body exists
  across stylesheets and passes. The proposed module split preserves order and
  was simulated against the guard (0 cross-module identical offenses).
- **Media/container query density:** legacy sheets contain 10 `@media` and 8
  `@container` blocks; phantom contains 11 `@media` and 9 `@container` blocks.
  Container queries are scoped to `.pp-*` areas; global Workbench responsive
  behavior uses one scoped `@media (max-width: 900px)` because the overlay is
  outside the tile's container context.
- **Token declarations:** `tokens.css` defines 143 tokens. Repeated definitions
  of core surface/text/accent/motion tokens inside the dark/light theme blocks
  are intentional theme overrides, not duplicate aliases. Compatibility aliases
  exist only for legacy sheets and migrated selectors that still reference old
  names (`--bg-canvas`, `--text-tertiary`, `--glass-highlight`, etc.).
- **`!important` inventory:** actual declarations outside comments: `base.css`
  10, `shell.css` 46, `compositor.css` 117, `premium.css` 77, `phantom.css` 59.
  Every `phantom.css` declaration is documented with a `legacy:` reason or
  overrides an inline/legacy rule; guard test enforces that. The 59 phantom
  declarations cover 25 selector groups: focused tile/split geometry, traffic
  dot, agent badge/status tint overrides, light-theme tile focus, task-panel
  keyboard cursor/gate warning bands, task drawer glass override, legacy path/
  detection/worker-filter overrides, and shared overlay/modal/palette scrim/
  surface/blur overrides.
- **Unnecessary `!important` candidates found:** two agent badge/status
  `background: transparent !important` rules are redundant because the scoped
  Phantom selector already out-specifies the legacy single-class rule; the
  base/premium selection rules duplicate each other with raw colors and
  `!important`; these are removed in E.2. Remaining phantom declarations are
  retained with documented legacy conflicts.

## D. Dead CSS evidence

Removed only after checking TSX/TS source, dynamic class generation, tests,
and CSS references:

| Removed legacy rules | Evidence |
|---|---|
| `.agent-row`, `.agent-row:hover`, `.agent-objective`, `.agent-row--terminal .agent-objective`, `.agent-meta`, `.agent-cancel`, `.agent-cancel:hover` | No source/TSX/test references for these exact classes; current Graph uses `.pp-agent-graph .agent-card-row`/`.agent-objective-text`/`.agent-cancel-btn`; `.agent-row-error` remains (used by AgentTree). |
| `.msg-body`, `.msg--error .msg-body`, `.msg-tools`, `.msg-tool-results` | Legacy Phase 2 chat classes; current chat uses `.zcode-msg-body` and `.pp-chat` trace classes; no exact `.msg-body`/`.msg-tools` references in source/tests. |
| `.tool-chip`, `.tool-result-chip`, `button.tool-result-chip:hover` | No exact source/test references; Playbook tool chips use `.pb-tool-chip`. |
| `.onboard-list` | Old onboarding list; no source/test references. |
| `premium.css ::selection` raw-color rule and duplicate late `base.css ::selection` rule | Superseded by one token-based `::selection` rule; consolidates duplicate selection declarations and removes raw color literals. |

Explicitly **not removed** based on text search alone: dynamic state classes
such as `state--*`, `agent-status-pill--*`, `pp-playbook-state--*`,
`pp-task-status--*`, `project-*-status--*`, `report-compare-heading--*`,
`wb-log-line--*`, settings/project class variants, and legacy responsive rules
are generated by expression templates or retained for structural consumers.
Legacy selectors that still provide layout, scroll, positioning, input, or
unmigrated Settings/overlay behavior remain in place.

## E. Consolidation plan

1. **Split `phantom.css` into ordered component-owned modules** under
   `frontend/src/app/phantom/`, preserving exact cascade order, under the
   existing `frontend/src/app/phantom.css` entry point (`@import` list):
   - `01-shell.css` (§1)
   - `02-home.css` (§2)
   - `03-chat.css` (§3-4)
   - `04-operations.css` (§5-6)
   - `05-light-corrections.css` (§7)
   - `06-right-panel.css` (§8-9)
   - `07-task-drawer.css` (§10-11)
   - `08-overlays.css` (§12)
   - `09-project.css` (§13)
   - `10-library.css` (§14)
   - `11-workbench.css` (§15)
   The entry point retains the original header contract and import order.
   Update style guard tests to load raw modules, verify entry import order, and
   keep cross-sheet duplicate protection.
2. **Token/selection consolidation:** replace duplicated selection rules with
   one token-based `::selection` rule; remove raw-color premium selection rule
   and unused `!important`; keep `tokens.css` authoritative.
3. **Selective legacy retirement:** remove the evidence-backed dead rules in
   §D; retain all structural/compatibility rules required by migrated and
   unmigrated consumers; document remaining ownership in
   `CSS_CONSOLIDATION.md`.
4. **`!important` reduction:** remove the two redundant agent background
   declarations and selection `!important`s; add guard test capping sheet counts
   (base ≤4, shell ≤46, compositor ≤117, premium ≤75, phantom ≤57) so future
   work cannot silently increase them.
5. **Incremental verification:** run tests per group, compare compiled CSS
   order/key computed styles, then product-wide browser responsiveness audit
   and native Wails screenshot set in `the retired Stage E final capture set `.

## F. Stage E migration checklist

- [x] E.1 audit documented (this file).

Post-edit completion notes and measured outcomes are recorded in
`STAGE_E_FINAL_ACCEPTANCE.md`.
- [x] Phantom modules split with identical order and guard tests updated.
- [x] Selection and dead legacy cleanup applied.
- [x] `!important` reduction + guard test added.
- [x] Product-wide dark/light/typography/anti-nested/accessibility audit.
- [x] Responsive audit at 1908/1440/900/760/520.
- [x] Native final captures (20 required + dark/light).
- [x] Docs updated (`PHANTOM_PURPLE_V2`, `ANTI_NESTED_SURFACES`,
  `CSS_CONSOLIDATION`, `COMPONENT_MIGRATION_MAP`, `README`,
  `UI_UX_BEHAVIOR_MAP`, `STAGE_E_FINAL_ACCEPTANCE`).
- [x] Full verification and final acceptance report.
