# Stage E — Final Design System Acceptance

> **Historical record.** This document records a completed stage of the Phantom Purple visual migration. The exhaustive native capture sets it references were retired during F.5 documentation consolidation; only the curated synthetic showcase in `docs/screenshots/showcase/` is retained. Keep this for engineering context; it is not an active implementation instruction.

Branch `feat/design/phantom-purple-foundation` at base commit `8f24c68`.
Stage E is a consolidation and acceptance pass; no product behavior, backend
API, authorization, gateway/approval, filesystem security, scheduler, or
runtime semantics were changed.

## Stage E migration checklist

- [x] E.1 CSS architecture audit documented in `STAGE_E_CSS_AUDIT.md`.
- [x] `phantom.css` split into 11 ordered component-owned modules under an
  ordered entry point; cascade order preserved (`@import` order guarded).
- [x] Selection duplication consolidated to one token rule; raw-color premium
  selection rule removed.
- [x] Evidence-backed dead legacy rules retired (15 selectors + duplicate
  selection rule).
- [x] `!important` reduced by 10 across base/premium/phantom; budget guard
  added to `StyleLayers.test.ts`.
- [x] Visible sub-12px legacy labels tokenized to `--text-meta`; inline 10px
  task badge styles removed.
- [x] Generic pill/settings/chat badge uppercase styling normalized to
  sentence case while retaining intentional instrument captions/status labels.
- [x] Product-wide dark/light, typography, anti-nested, accessibility, and
  responsive audits completed (automated DOM/AT-SPI/geometry evidence).
- [x] Final native Wails captures in `the retired Stage E final capture set `
  (20 required primary captures).
- [x] Full verification commands executed and passing.
- [x] Design docs updated.

## Final CSS architecture and module ownership

Entry point: `frontend/src/app/phantom.css` (27 lines; import contract only).
Loaded last in `main.tsx` after tokens → base → shell → compositor → premium.
Order is enforced by `test/StyleLayers.test.ts`.

| Module | Lines | Owns |
|---|---:|---|
| `phantom/01-shell.css` | 1,394 | Compositor root/canvas, tile/split frame, rail, sidebar, status bar, menu/popover surfaces. |
| `phantom/02-home.css` | 994 | Home command center / hero / setup / recent / signature orbits. |
| `phantom/03-chat.css` | 1,224 | Chat surface, inline execution trace, tool foldouts, agent graph. |
| `phantom/04-operations.css` | 924 | Operations Runs/tasks/agents/approvals/timeline; responsive/accessibility guards. |
| `phantom/05-light-corrections.css` | 112 | Moonlit Lilac legacy-override corrections for shell/home/chat/operations. |
| `phantom/06-right-panel.css` | 1,181 | Right contextual inspector (`pp-task-panel`) and compact composer. |
| `phantom/07-task-drawer.css` | 2,405 | Task Detail Drawer, results readability table, responsive drawer rows. |
| `phantom/08-overlays.css` | 365 | Shared overlay scrim/elevated surfaces/modals/panels, shell guard media rules. |
| `phantom/09-project.css` | 2,097 | Project Workspace, Overview, Assets, Findings, Evidence, Reports, report comparison. |
| `phantom/10-library.css` | 1,418 | Tools, Playbooks, Integrations library, filter controls, technical insets. |
| `phantom/11-workbench.css` | 1,158 | Contextual Workbench Files tree/preview, Output, Artifacts, Terminal deferral, selection scrolling. |

## Token architecture

`frontend/src/design/tokens.css` remains the authoritative token source:
- Phantom Void dark + Moonlit Lilac light surfaces, text, borders, accent,
  status colors, atmosphere, geo-map tokens.
- Typography tokens: Space Grotesk display, Inter sans, JetBrains Mono code;
  type scale floor 12px wrapped in `--font-scale`; spacing/radius/elevation/
  motion/focus/ring tokens.
- Compatibility aliases retained only for legacy sheets (`--zcode-violet-*`,
  `--bg-canvas`, `--text-tertiary`, `--glass-highlight`, `--run-tone*`, etc.).
  No duplicate new aliases were added.
- `DesignTokens.test.ts` verifies dark/light text contrast ≥ 4.5:1 across all
  surfaces, geo-map contrast, and no raw px font sizes.
- `StyleLayers.test.ts` verifies order, token-only Phantom modules (zero raw
  colors), legacy `!important` comments, import order of all 11 modules,
  duplicate-sheet protection, and `!important` budgets.

## Retired legacy CSS (evidence-backed)

- Removed dead old-chat/agent selectors from `shell.css`:
  `.agent-row`, `.agent-row:hover`, `.agent-meta`, `.agent-objective`,
  `.agent-row--terminal .agent-objective`, `.agent-cancel`,
  `.agent-cancel:hover`, `.msg-body`, `.msg--error .msg-body`, `.msg-tools`,
  `.msg-tool-results`, `.tool-chip`, `.tool-result-chip`,
  `button.tool-result-chip:hover`, `.onboard-list`.
  Evidence: no TSX/TS/test references; current surfaces use `.pp-agent-graph`,
  `.zcode-*`, `.pp-chat`, `.pb-tool-chip`; dynamic state selectors were not
  removed by text search alone.
- Removed duplicate raw-color `::selection` rule from `premium.css` and the
  superseded late `::selection` override from `base.css`; one token-based
  rule remains in `base.css`.
- Tokenized visible sub-12px legacy labels in `shell.css` / `compositor.css` /
  `premium.css` to `var(--text-meta)`: `.task-timer--compact`,
  `.storage-metric-*`, `.settings-back-kbd`, `.settings-nav-section-title`,
  `.model-trigger-provider`, `.mode-trigger`, `.settings-card-head .pill`.
- Removed inline 10px font-size styles from `App.tsx` running-task pills and
  normalized MCP panel inline 10px labels to `--text-meta`.
- Normalized generic `.pill`, `.settings-sublabel`, `.storage-metric-label`,
  `.settings-nav-section-title`, and chat trace badges (`.zcode-assistant-badge`,
  `.pp-chat .pp-trace .zcode-badge`, `.zcode-status-tag`) from uppercase to
  sentence-case tokens; rail section captions and statusbar mode readouts remain
  intentional instrument labels.

## Legacy CSS retained and reasons

| Sheet | Final size | Retained because |
|---|---:|---|
| `design/tokens.css` | 318 lines / 143 tokens | Authoritative token layer; theme blocks intentionally override dark defaults for light. |
| `design/base.css` | 176 lines | Reset, base elements/controls, shared utilities, reduced-motion catch-all, scrollbar, focus-visible ceiling. |
| `app/shell.css` | 9,601 lines | Structural grid/layout/form/scroll/responsive base still consumed by migrated Project/Library/Workbench and unmigrated Settings/task surfaces; legacy raw colors remain burn-down debt. |
| `app/compositor.css` | 4,059 lines | react-resizable-panels geometry, overlay/sidebar positioning, Settings/Scope/Findings/Playbook graph structural and legacy overrides. |
| `app/premium.css` | 9,667 lines | High-specificity legacy skin/override layer still required by Settings panels, Task Drawer internals, attack matrix, toast, and legacy controls; Phantom overrides explicitly cut conflicts with documented `!important`. |

No wholesale legacy stylesheet deletion was performed; structural consumers
were checked and preserved.

## `!important` audit and reduction

Actual declaration counts (comments excluded):

| Sheet | Before E | After E | Disposition |
|---|---:|---:|---|
| `design/base.css` | 10 | 4 | Remaining 4 are reduced-motion catch-all; selection override consolidated without `!important`. |
| `app/shell.css` | 46 | 46 | User-select/legacy layout/phase-specific compatibility; retained. |
| `app/compositor.css` | 117 | 117 | Resizable panel/overlay/focus-system legacy compatibility; retained. |
| `app/premium.css` | 77 | 75 | Removed raw selection `!important` pair; remaining glass/contrast overrides retained. |
| `app/phantom/*` modules | 59 | 57 | Removed two redundant agent badge/status background overrides; remaining 57 are documented legacy overrides grouped in 25 selector blocks (focused tile/split, traffic dot, light focus, task panel selection/gate band, drawer glass, worker filters, overlays/modals/palette, etc.). |

`StyleLayers.test.ts` now enforces budgets (base ≤4, shell ≤46, compositor
≤117, premium ≤75, phantom ≤57) and legacy comments on every Phantom
`!important`; future increases fail tests.

## Duplicate / selector cleanup

- 489 selectors shared across sheets are intentional migration overrides;
  Phantom modules retain scoped overrides under `.pp-*` roots.
- 180 repeated selectors inside Phantom are intentional responsive/state
  overrides (base + media/container/state variants), documented rather than
  deleted.
- Identical selector+bodies across sheets: **0** (guard passes).
- Compiled CSS comparison before/after consolidation:
  - No selector added.
  - 18 removed selector groups = exact 15 dead legacy blocks + 3 selection
    selector variants consolidated into one.
  - Property-only edits were limited to the intended agent badge
    `!important` removals, selection token consolidation, and the documented
    typography/case normalizations (sub-12px labels, generic pills/settings/
    chat badges); no cascade order changed.
  - Compiled CSS shrank ~631 KB → ~629 KB.

## Product-wide visual consistency audit

- **Dark theme:** Phantom Void canvas/surfaces/status synced across Home,
  Chat, Operations, Project, Library, Workbench; covered by token contrast
  tests and browser computed-style audits.
- **Light theme:** Moonlit Lilac verified across shell/Home, Project,
  Workbench, Library, Integrations, drawers/overlays; no un-tokenized white/
  black surfaces introduced; light selection/disabled/error/warning states
  preserve token contrast.
- **Typography:** no visible sub-12px text on audited Home/Chat/Operations/
  Settings pages after tokenization; small labels now use `--text-meta`.
  Space Grotesk heading/display, Inter UI/prose, JetBrains Mono technical
  values retained; raw inline 10px labels removed.
- **Anti-nested surfaces:** flat editorial rows/hairlines/technical insets
  carry through Home, Operations, Project, Library, Workbench; no card grids
  or nested cards reintroduced. Surviving technical insets are single-purpose
  output/JSON/hex/diagnostic wells.
- **Residual uppercase:** rail instrument captions, `empty-badge`, mission
  target label, statusbar mode readout, and legacy chat status tags remain
  intentional short instrument labels; no dense uppercase label saturation.

## Accessibility & interaction results

- Automated visible-control audit across Home, Chat, Operations, Settings,
  Project (Overview/Assets/Findings/Reports), Library (Tools/Playbooks/
  Integrations), Workbench (Files/Output/Artifacts):
  - icon/action controls without accessible name: **0**
  - visible inputs/selects/textareas without label/aria-label: **0**
  - duplicate IDs: **0**
  - document horizontal overflow: **0**
- Contrast token suite passes in dark/light (all text tokens ≥ 4.5:1 across
  surfaces; geo map contrast ≥ 1.25:1).
- Keyboard/focus contracts preserved: base `:focus-visible` accent outline,
  scoped focus rings, focus traps in drawers/dialogs/palette, Escape close
  chain, sidebar collapse/pin, workspace shortcuts.
- Reduced motion: token durations zeroed + base catch-all + scoped reduced
  motion rules for Workbench chevrons/legacy animations.
- Non-color status: dots + text labels, severity/confidence differentiated by
  symbol + text; technical controls have explicit aria-labels.

## Responsive results

Audited at 1908, 1440, 900, 760, 520:
- Shell/Home/Chat/Operations/Settings: 0 doc/body overflow; critical status
  stays visible; sidebar collapses; composer controls fit/wrap intentionally;
  Settings nav/sections remain reachable.
- Project Workspace (Overview/Assets/Findings/Reports): 0 overflow; all tabs
  and header actions visible; 520px stacked layout retains controls.
- Library (Tools/Playbooks/Integrations): 0 doc/catalog/detail/scroll/toolbar
  overflow; filters visible; integration actions stay inside rows; 520px
  sidebar correctly collapses.
- Workbench (Files/Output/Artifacts): 0 overflow; stacked tree/preview and
  outputs; selected-file scroll keeps complete row inside effective clipped
  viewport (4px edge margin) at 900/760/520; filter search 30px high, no
  vertical expansion; all filters/actions reachable.
- Native final narrow capture `20-narrow-compositor.png` at 900×800 confirms
  collapsed sidebar, stacked chat/tasks canvas, critical status bar visible.

## Native visual evidence

20 captures in `the retired Stage E final capture set ` (see its README).
All captured from the final native Wails production build with isolated
synthetic fixture `/tmp/phantom-final-ws`. Verified via native AT-SPI state/
extents (Home/Chat/expanded trace/agent graph/Operations/Project tabs/Library/
Workbench/task drawer/pending gate) and browser geometry/accessibility
audits.

No Stage A/B/C/D screenshot regression was inferred from computed styles
alone; structural/state comparisons and native captures are the acceptance
evidence. **Human pixel-level visual review could not be performed in this
environment** (no image pixels provided to the model); this is documented as
the remaining acceptance limitation, not claimed as signed off.

## Verification results

- `npm test -- --run`: **74 files / 491 tests passed**
- `npm run build`: passed (CSS bundled; module order preserved)
- `npx tsc --noEmit`: passed
- `npm audit --audit-level=high`: **0 vulnerabilities**
- `git diff --check`: passed
- Native `wails build` (`linux/amd64`, `webkit2_41`): passed
- Go backend unchanged; no Go test rebuild required (existing Workbench/
  library Go tests remain green from D.2/D.3 baseline).

## Known limitations / compatibility exceptions

- Human pixel-level visual sign-off remains outstanding due environment image
  input limitation.
- Legacy `shell.css`/`compositor.css`/`premium.css` retain structural and
  compatibility rules and raw-color burn-down debt for unmigrated Settings/
  task-drawer/legacy surfaces; they are not deleted wholesale.
- 57 documented Phantom `!important` declarations remain because legacy
  premium/compositor `!important`/glass/geometry rules still win the cascade;
  removing them requires retiring matching legacy blocks in a future pass.
- Native Wails minimum-size hint remains 880px; narrow 760/520 captures use
  floating-window override via XWayland (production code/CSS unchanged).
- Fixture data lives only under `/tmp/phantom-final-ws`; no production data
  or secrets are in the repo.


## Post-acceptance final polish — Cross-workspace filter control consistency

Scoped correction after Stage E acceptance; no backend, filter semantics,
accessibility labels, or workspace redesign changes.

- Added shared `.pp-select-control` token primitive in
  `frontend/src/app/phantom/01-shell.css` (transparent base, hairline border,
  30px height, `--radius-sm`, `--text-meta`, custom `ChevronDownIcon`, hover
  surface, accent `:focus-visible` ring, theme-aware option colors, disabled
  state). Removed duplicated `.library-select-wrap` implementations from
  `phantom/10-library.css` and `phantom/11-workbench.css`.
- Migrated Tools Inventory, Workbench Output, Operations Runs (and related
  Tasks/Agents `.runs-filters`), Project Assets, and Project Findings filter
  selects to the shared wrapper; removed the generic `.input` modifier from
  filter selects. Playbook, finding editor/export/lifecycle, and Settings form
  selects intentionally retain their inset `.input` form treatment.
- Workspace CSS now owns layout only: Operations filter flex/wrap, Project
  filter wrapper flex sizing and narrow layout, Workbench stacked filter
  layout. No new stylesheet, raw colors, `!important`, or selector escalation
  added.
- Automated computed-style/accessibility audit at 1908, 1440, 900, 760, and
  520:
  - runs: 3 filter selects; assets: 2; findings: 4; all `appearance: none`,
    transparent idle background, 30px height, custom chevron, and inside
    viewport at every width.
  - focus-visible accent input on all filter groups; 0 document/row overflow;
    0 unnamed controls; 0 unlabeled inputs/selects/textareas; 0 duplicate IDs.
  - light theme evaluator confirmed unchanged token colors/transparent idle
    surfaces; option colors remain `--surface-elevated` / `--text-primary`.
- Native Wails captures (8) in
  `the retired final-polish capture set `:
  Operations Runs filters dark/light, Project Assets filters dark/light,
  Project Findings filters dark/light, narrow Findings at 760×800 and
  520×800. Native AT-SPI confirmed filter select names/roles, screen extents
  inside the window, and focusable/enabled state.
- Verification: `npm test -- --run` (74 files / 491 tests), `npm run build`,
  `npx tsc --noEmit`, `git diff --check`, and native `wails build`
  (`linux/amd64`, `webkit2_41`) all passed. Go backend unchanged.
