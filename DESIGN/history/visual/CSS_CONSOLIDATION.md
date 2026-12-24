# CSS Consolidation Strategy

> **Historical record.** This document records a completed stage of the Phantom Purple visual migration. The exhaustive native capture sets it references were retired during F.5 documentation consolidation; only the curated synthetic showcase in `docs/screenshots/showcase/` is retained. Keep this for engineering context; it is not an active implementation instruction.

Goal: one authoritative token layer, predictable cascade order,
area/component-scoped styling, minimal specificity escalation, and no raw
color literals in component styles — without breaking a mature UI that has
three generations of stylesheets.

---

## 1. Current state (audited at `main` 1896036)

Load order in `frontend/src/main.tsx`:

1. `design/tokens.css` (269 lines, 76 color/raw occurrences — all legitimate
   palette primitives)
2. `design/base.css` (179 lines, 0 raw colors)
3. `app/shell.css` (9,719 lines, 112 raw color/alpha literals)
4. `app/compositor.css` (4,059 lines, 107 raw literals)
5. `app/premium.css` (9,672 lines, 362 raw literals)

Findings:

- `premium.css` contains at least four override passes; later sections
  re-skin earlier ones. There is no single place to change a component's
  look.
- Raw colors exist outside tokens (mostly `rgba()` tints/shadows and a few
  hard-coded status tints) — ~581 occurrences across legacy files.
- `StyleLayers.test.ts` enforces load order and absence of identical rule
  bodies across app sheets, but does not enforce token-only usage,
  scoping, or specificity.
- Nine legacy tokens are referenced but undefined (`--text-tertiary`,
  `--run-tone`, `--glass-highlight`, drawer text aliases, `--dur-focus`).

---

## 2. Target architecture

```
design/
  tokens.css        ← ONLY file with color literals; theme + semantic tokens
  base.css          ← reset, element defaults, focus, reduced motion, utilities
app/
  shell.css         ← legacy gen-1 (freeze: bug-fix only)
  compositor.css    ← legacy gen-2 (freeze: bug-fix only)
  premium.css       ← legacy gen-3 (freeze: bug-fix only)
  phantom.css       ← Phantom Purple component/area-scoped layer (active)
```

Load order (enforced by `StyleLayers.test.ts`):
`tokens → base → shell → compositor → premium → phantom`.

- `phantom.css` is **not** a global override skin. It may only contain rules
  scoped to explicit Phantom component/surface roots (`.pp-*`, or a named
  component root being migrated in that block) and must use tokens only. No
  bare element selectors, no `!important`, no raw hex/rgb/hsl literals.
- Each migrated component receives a `.pp-*` root or area marker in its
  markup, so its Phantom rules are visibly separate from legacy and can be
  deleted safely with the component.
- All selectors stay at single-class or descendant-of-root specificity.
  Avoid stacking three classes or IDs; no inline styles for theme visuals.

### Why not delete `compositor.css`/`premium.css` now?

`DESIGN/history/visual/UI_OBSIDIAN_SOLID.md` §7 proposed deleting them immediately. We have not proven
which of the ~7,000 unique selectors in those files are still referenced by
unmigrated screens (Project Workspace, Library, Workbench, Settings, Task
detail drawer, modals, reports, scope/findings panels). Deleting them would
silently strip those surfaces. The staged strategy below flips each area to
`phantom.css` with proof (screenshots + tests), then removes dead legacy
blocks.

---

## 3. Rules for the new layer (`app/phantom.css`)

1. Tokens only: every color is `var(--token)` or `color-mix(...)` of tokens.
   No literals. Ring/shadow tokens live in `tokens.css`.
2. Area-scoped blocks, in file order:
   - Shell/atmosphere (`.compositor-root`, `.compositor-canvas`,
     `.compositor-rail`, `.sidebar`, `.compositor-tile`, `.compositor-statusbar`)
   - Home (`.pp-home`)
   - Chat trace (`.pp-chat`, `.pp-trace` / `.zcode-tool` within `.pp-chat`)
   - Agent graph (`.pp-agent-graph`)
   - Operations (`.pp-ops`, `.pp-runs`)
3. Responsive rules stay adjacent to their area block (mobile/stacking,
   reduced motion, forced colors).
4. No `!important` except where overriding a legacy `!important` that cannot
   yet be removed (each instance documented with a `/* legacy: ... */`
   comment).
5. New component classes use `pp-` prefix; legacy behavioral class names are
   kept for tests/behavior until the component migrates fully.

Automated guard (in tests):
- `StyleLayers.test.ts` checks layer order including `phantom.css`, no
  duplicate identical rule bodies, and that `phantom.css` contains no raw
  color literals.
- `DesignTokens.test.ts` continues to enforce contrast and font-scale.

---

## 4. Migration phases

| Phase | Scope | Exit criteria |
|---|---|---|
| **0. Foundation (this stage)** | Rewrite tokens; add Moonlit Lilac; define aliases for previously undefined tokens; introduce `phantom.css`; migrate Home, Chat trace + Agent graph, Operations Runs; update style tests. | Tests/build pass; native screenshots captured; no behavior diffs. |
| **1. Shell & global chrome** | Move rail, sidebar, tiles, status bar, composer shell, modals/palette/toast into `phantom.css` with `pp-` markers; port legacy rules that still apply; remove their premium/compositor counterparts one selector group at a time. | Screenshot parity on all destinations; legacy blocks removed with grep proof. |
| **2. Remaining chat surfaces** | Live turn, markdown, thinking, error cards, queue/slash/mention, task drawer chat touches. | Chat tests pass + visual check. |
| **3. Project Workspace / Library / Workbench** | Area-by-area migration, each scoped under `.pp-project`, `.pp-library`, `.pp-workbench`. | Per-area visual acceptance; remove matched legacy rules. |
| **4. Task detail drawer / Settings / modals** | Highest density screens; retire `premium.css` last. | `premium.css` reduced to nothing (delete); `compositor.css`/`shell.css` either migrated or reduced to base structural rules. |
| **5. Token burn-down** | Replace remaining raw literals in legacy CSS with tokens/aliases; remove obsolete tokens. | Raw literal count outside `tokens.css` = 0. |

Each phase must include: dependency grep of the selectors being moved,
component/test impact list, before/after screenshots, and only then deletion
of legacy rules. Large files are never rewritten in one pass.

---

## 5. Token layer ownership

`design/tokens.css` remains the only palette source. Structure:

- Primitive brand/status values per theme.
- Compatibility aliases mapping old names (`--bg-canvas`, `--bg-base`,
  `--surface-2`, `--surface-hover`, `--zcode-violet-*`, `--drawer-text-*`,
  `--run-tone*`, etc.) to the new semantic surface tokens.
- New semantic surface tokens: `--surface-canvas`, `--surface-workspace`,
  `--surface-context`, `--surface-elevated`, `--surface-inset`,
  `--surface-hover`, `--surface-selected`.
- Atmosphere tokens: `--atmosphere-primary`, `--atmosphere-secondary`,
  `--atmosphere-grid`, `--filament-edge`, `--shadow-float`,
  `--shadow-overlay`.
- Motion/layout tokens unchanged in meaning; reduced motion zeroes durations.

Legacy raw colors inside old files are tolerated during migration only; the
new layer never introduces them.


---

## Stage C — Global shell consolidation notes

Stage C touched only `app/phantom.css` (no new stylesheet, no legacy file
edits). Safe consolidation performed:

- **Tile header single owner:** the duplicate `.compositor-tile-header` /
  `.compositor-tile-title-group` / `.compositor-tile-title` rule block from
  Stage B.1.1 (§9) was removed after merging its narrow behavior into the §1
  shell frame rules. §9 now owns only compact composer rules.
- **Split frame ownership:** §1 now owns `.compositor-split-group`,
  inner-tile border reset, contextual `[data-tile-id="tasks"]` surface, gutter
  hairline/handle, and the single `.compositor-tile--focused` inset rule.
- **Drawer scrim:** the duplicate `.pp-drawer-overlay` base/light scrim rules
  in §10 were removed; §12 owns one scrim for `.drawer-overlay`,
  `.approval-modal-overlay`, and `.palette-overlay` in both themes.
- **Light corrections:** split-group, contextual tile, primary sidebar action,
  and statusbar mode corrections stay in §7/§12 because legacy
  `:root[data-theme="light"]` selectors still outrank single-class rules.

### Remaining legacy dependencies (intentional for this stage)

| Legacy sheet | Still owns | Phantom boundary |
|---|---|---|
| `shell.css` | Base structure/overflow for unmigrated Home/Project/Library/Workbench/Settings internals; drawer base layout | Do not delete until Phase 3/4 area migrations complete |
| `compositor.css` | `react-resizable-panels` base geometry, drawer/sidebar structural layout, task/sidebar legacy states | Shell layout stays; visual overrides live in `phantom.css` |
| `premium.css` | Glass `!important` blocks for modals/palette/drawer/tile focus/light palette; unmigrated screens | Every surviving override in §1/§7/§10/§12 carries a `legacy:` comment; remove paired rules together when legacy block is deleted |

### Documented `!important` override inventory

`phantom.css` currently has 78 `!important` declarations, all but a few in
legacy-override blocks guarded by `StyleLayers.test.ts` (comment
`legacy:` within the preceding 6 lines). They fall into four groups:

1. Focused tile border/shadow/dot (premium !important).
2. Drawer/overlay/modal/palette surface, radius, blur and scrim (premium
   !important).
3. Task row selected/gate state (compositor/premium !important).
4. Light-theme corrections for the same legacy `!important` rules.

No new selector uses `!important` for visual preference; when the matching
premium/compositor block is removed in a later phase, delete its Phantom
override in the same commit. No raw color literals are present in
`phantom.css` (guard test enforces).


---

## Stage D.1 — Project & Investigation Workspace consolidation notes

Stage D.1 added §13 in `app/phantom.css` (no new stylesheet, no legacy file
edits) and scoped every rule under `.pp-project`, `.pp-evidence-list`, or the
existing `.report-compare-modal` root. No new `!important` declarations were
added.

### Consolidated / shared rules

- Project tabs reuse the existing Stage A/B `.project-ws-tabs` /
  `.project-ws-tab` / active-filament rule groups by extending their selectors
  with `.pp-project`; no duplicate tab-style block was added.
- The project Runs tab continues to use the shared `.pp-runs` layer; §13 only
  removes the legacy `.project-runs-panel` card padding/height collision.
- Finding prose is styled on `.project-finding-prose` itself because
  `MarkdownBody` renders a ReactMarkdown fragment (no `.md` wrapper element);
  the legacy `.project-finding-prose .md` rule was ineffective.
- Evidence detail is one level-3 inset well; nested `pre` blocks inside
  `.evidence-detail` override legacy bordered pre styling to transparent,
  borderless content separated by section hairlines.
- Report comparison internals are flattened in §13 against
  `compositor.css` legacy selectors; the modal shell/header remains owned by
  Stage C §12.

### Remaining legacy dependencies (intentional)

| Legacy sheet | Project-owned selectors still present | Disposition |
|---|---|---|
| `shell.css` | Full Project Workspace structural block (~5887–7340): layout widths, search/filter flex, drawer/editor inputs, responsive base | Kept frozen; Phantom §13 overrides surfaces/typography/spacing with `.pp-project` scope |
| `compositor.css` | `.finding-state-pill` raw-color base, `.report-compare-*` internals | Kept frozen; scoped Phantom overrides restore token colors and flat structure |
| `premium.css` | Global `.pill` mono/uppercase base and report-compare title font | Kept frozen; `.pp-project .pill` and report modal rules override in scope |

All visual colors in §13 resolve through existing tokens/`color-mix`; the
StyleLayers guard still passes (no raw color literals, no duplicate identical
rule bodies across sheets, all `!important` declarations documented).


### Stage D.1.1 correction notes

- Reports header fix: the 22px checkbox column now renders an empty spacer
  span; `Report` and `Actions` remain in the data/action columns, with the
  Actions label right-aligned to the action cell edge. Report-row checkbox
  labels are unchanged, so selection behavior and accessibility remain
  preserved.
- Duplicate selector review in §13: repeated selectors are intentional
  container/media overrides except the finding-prose base rule, which was
  consolidated into one selector block (layout + typography declarations
  merged). No duplicate identical rule bodies or redundant new visual rules
  were added in D.1.1.
- Remaining Stage D.2 ownership concerns: legacy `shell.css` still carries the
  structural Project Workspace block (panel/detail/row card declarations,
  editor/form layout, filter flex defaults) and `compositor.css` still owns
  `.finding-state-pill` base colors and `.report-compare-*` internals.
  `.pp-project` overrides them; do not remove the legacy blocks until all
  remaining project consumers are migrated and `phantom.css` selectors are
  audited against `project-ws-*`, `project-asset-*`, `project-finding-*`,
  `project-report-*`, and `evidence-*` inventories.

---

## Stage D.2 — Library Workspace consolidation notes

Stage D.2 added §14 in `app/phantom.css` (no new stylesheet, no legacy file
edits) and scoped every rule under `.pp-library`, `.pp-library-tools`,
`.pp-library-playbooks`, or `.pp-library-integrations`. No new `!important`
declarations were added; the file's `!important` count remains 78.

### Consolidated / shared rules

- Library tabs reuse the existing `.project-ws-tabs` / `.project-ws-tab`
  active-filament selector group by extending the `.pp-ops` group with
  `.pp-library`; no duplicate tab block was added.
- Library inline errors/actions extend the shared `.project-inline-error`
  selectors in §13 with `.pp-library` instead of adding another alert style.
- Tool rows, meta/requirement/parameter rows, Playbook workflow steps/fields,
  and Integration rows use flat hairline-separated structure with one
  technical inset for JSON (`library-json`) or MCP tools/diagnostics
  (`mcp-tool-list` / `mcp-diag-box`).
- Playbook connected sequence is owned by `.pb-workflow-list::before` plus
  `.pb-step-num`; steps themselves carry no border/background.
- Narrow Library containment is one `@container (max-width: 760px)` block
  inside §14, refining shared padding, stacked integration rows, field grid,
  and summary wrapping without a duplicate media query.

### Remaining legacy dependencies (intentional)

| Legacy sheet | Library-owned selectors still present | Disposition |
|---|---|---|
| `shell.css` (~8056–8981) | Library layout/split/catalog/detail base, toolbar/form/input layout, legacy `.integration-*`/`.pb-*` structure and responsive base | Kept frozen; Phantom §14 overrides surfaces, typography, spacing, and flat rows under `.pp-library` |
| `compositor.css` | Unrelated Settings `PlaybookGraph` `.pb-node`/`.pb-graph-*` selectors and custom-provider Settings rows | Kept frozen; not Library-owned |
| `premium.css` | Settings provider master-detail selectors and global `.pill` base | Kept frozen; Settings/Integrations scoped providers retain their structural styles; `.pp-library .pill` overrides in scope |

Do not delete legacy Library blocks until the remaining Library consumers are
audited against `library-*`, `pb-*`, `integration*`, and `mcp-*` inventories
and the Phantom selectors cover their layout states.

---

## Stage D.2.1 — Library interaction consolidation notes

- Added no stylesheet and no legacy edits; §14 in `app/phantom.css` gained:
  - `.library-filters` / `.library-filter-field` token-based select controls with `appearance: none`, custom `ChevronDownIcon`, hover/focus rings, and transparent base surfaces (the wrapper was originally `.library-select-wrap` and is now the shared `.pp-select-control` primitive; see final polish notes below).
  - Bounded `.integration-row-actions` wrapping (`flex: 0 1 auto; max-width: 100%; white-space: nowrap` on controls), full-width action rows in the narrow container query, and compact-row flex safeguards.
  - Flat `.integration-error-summary` hierarchy and flat hairline `.mcp-diag-box` disclosure with `.mcp-diag-facts` / `.mcp-diag-error` (no nested diagnostic card).
- No new `!important` declarations were added.
- Legacy `shell.css` still owns base `.integration-row` / `.library-toolbar` layout; Phantom §14 overrides remain scoped under `.pp-library`.

---

## Stage D.3 — Contextual Workbench consolidation notes

Stage D.3 added §15 in `app/phantom.css` (no new stylesheet, no legacy file
edits) and scoped Workbench overrides under `.pp-workbench`, with the shared
tab group extended for `.pp-workbench .project-ws-tabs`,
`.pp-workbench .wb-output-toggle`, and `.pp-workbench .project-ws-tab`.

- Workbench header/tabs reuse the Stage C overlay surface and shared tab
  filament; the header eyebrow/context/origin are refined in scope without
  duplicating the overlay shell.
- Files tree rows, Output task/log rows, Artifact rows, related rows, and
  terminal state are flat; the only visible insets are the intentional
  technical preview/output wells (`wb-preview-text`/`wb-preview-image-frame`/
  `wb-hex-wrap`, `wb-log-list`, `wb-table-wrap`, `library-json`).
- Workbench stacking uses one scoped `@media (max-width: 900px)` block in §15
  (base `.pp-workbench .wb-pane-grid` specificity otherwise overrides the
  legacy media query); no duplicate container/media queries were added.
- Existing legacy Workbench block in `shell.css` (~8985–9716) remains frozen
  until the Workbench consumer inventory is fully audited; `phantom.css` owns
  the migrated surfaces and responsive behavior in scope.
- No new `!important` declarations were added; StyleLayers/DesignTokens guards
  pass.

---

## Stage D.3.1 — Workbench selection visibility & filter consistency

- All changes remain inside the existing `.pp-workbench` section of
  `app/phantom.css`; no new stylesheet and no new `!important` declarations.
- Selected-file visibility is behavior in `FilesPane` (internal `.wb-tree`
  scrollTop adjustment on selection/restoration only), not a layout change;
  tree/preview proportions and typography are unchanged.
- Output filter selects reuse the Stage D.2.1 token-based select wrapper
  (originally `.library-select-wrap`, now `.pp-select-control`, with
  `ChevronDownIcon`), scoped under `.pp-workbench`,
  replacing the old native-looking select surface. The legacy
  `.wb-filter-row--stack` column layout now explicitly uses `flex-wrap:
  nowrap` and full-width search/selects in scope so narrow filters cannot
  wrap into horizontal overflow.
- One scoped `@media (max-width: 900px)` block continues to own narrow
  Workbench containment; search/filters wrap intentionally without hiding
  controls or adding a new toolbar card.

---

## Stage D.3.1.1 — Final Workbench selection & filter layout

- Workbench CSS remains inside the `.pp-workbench` section; no new stylesheet,
  no global rules, no new `!important`, no raw colors.
- `.pp-workbench .wb-tree` gained a small `padding-bottom` cushion so a
  selected last row can sit fully above the effective clipping boundary.
- Stacked filter ordering was corrected: `.wb-filter-row--stack .runs-search`
  now follows the base `.wb-filter-row .runs-search` rule and explicitly sets
  `flex: 0 0 auto; width: 100%; height: 30px`, preventing column-mode vertical
  expansion while keeping desktop horizontal search flex behavior intact.
- All other Workbench filter rules remain in the existing scoped §15 block.

---

## Stage E final consolidation notes

- `app/phantom.css` is now a 27-line ordered entry point; the former 13,307-line
  monolith was split without reordering into 11 modules under `app/phantom/`:
  `01-shell`, `02-home`, `03-chat`, `04-operations`, `05-light-corrections`,
  `06-right-panel`, `07-task-drawer`, `08-overlays`, `09-project`, `10-library`,
  `11-workbench`. `StyleLayers.test.ts` guards the import order and cross-module
  duplicate-body rule.
- Selection styling consolidated into one token-based `::selection` rule in
  `base.css`; raw-color premium selection rule and dead late base rule removed.
- Evidence-backed dead legacy rules removed from `shell.css` (old `.agent-row*`,
  `.msg-*` chat classes, `.tool-chip`, `.tool-result-chip`, `.onboard-list`);
  see `STAGE_E_CSS_AUDIT.md` §D for evidence and retained dynamic selectors.
- `!important` actual declarations reduced: base 10→4, premium 77→75, phantom
  59→57; shell (46) and compositor (117) retained. Budget + legacy-comment guards
  added in `StyleLayers.test.ts`.
- Visible sub-12px legacy labels tokenized to `--text-meta`; inline 10px styles
  removed; generic pills/settings/chat badges normalized from uppercase to
  sentence case while intentional instrument captions remain.
- Final compiled CSS rule diff added no selectors and changed only the intended
  18 removed/3 changed blocks; legacy stylesheet structural/visual blocks remain
  frozen and documented with their remaining ownership reasons in
  `STAGE_E_FINAL_ACCEPTANCE.md`.

---

## Final polish — cross-workspace filter select consistency

- Added one shared token-based filter select primitive in
  `frontend/src/app/phantom/01-shell.css`:
  - `.pp-select-control` owns the wrapper positioning and custom
    `ChevronDownIcon` placement; descendant `select` owns the transparent base
    surface, hairline border, `30px` height, `--radius-sm`, `--text-meta`
    typography, hover surface, accent `:focus-visible` ring, theme-aware
    `option` colors, and disabled state.
  - No raw colors, no new `!important`, and no new stylesheet.
- Removed the duplicated `.library-select-wrap` select implementations from
  `phantom/10-library.css` and `phantom/11-workbench.css`; Tools Library and
  Workbench Output now use `.pp-select-control` and keep only workspace layout
  sizing.
- Migrated equivalent filter selects in Operations Runs (plus the related
  Tasks/Agents `.runs-filters` controls), Project Assets, and Project Findings
  to `.pp-select-control` with `ChevronDownIcon`. Filter selects no longer
  carry the generic `.input` class so legacy inset input styling cannot win.
- Genuine form/configuration selects — Playbook fields, finding editor,
  export template, lifecycle transition, and Settings controls — remain on
  `.input` inset surfaces and were intentionally not restyled as filters.
- Workspace CSS is layout-only for these controls: `.runs-filters` and project
  filter wrappers flex/wrap within their existing toolbars; Workbench retains
  its stacked filter layout at narrow widths.
- Browser computed-style/accessibility audit at 1908, 1440, 900, 760, and 520
  confirmed `appearance: none`, transparent idle backgrounds, matching 30px
  controls, visible custom chevrons, accent focus rings, zero horizontal
  overflow, zero unlabeled controls, and zero unnamed buttons across Runs,
  Assets, and Findings.
- Native Wails captures (8) are in
  `the retired final-polish capture set `.
