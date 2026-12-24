# Stage C — Global Compositor & Contextual Surfaces Audit

> **Historical record.** This document records a completed stage of the Phantom Purple visual migration. The exhaustive native capture sets it references were retired during F.5 documentation consolidation; only the curated synthetic showcase in `docs/screenshots/showcase/` is retained. Keep this for engineering context; it is not an active implementation instruction.

Audited at `feat/design/phantom-purple-foundation` / `c454edf` before Stage C
edits. No backend, runtime, scope, gateway, approval, or schema behavior is in
scope.

---

## 1. Shell architecture audit

### Dimensions & layout

| Area | Current behavior | Evidence |
|---|---|---|
| Root | `.compositor-root` is `100vw × 100vh`, flex column: body + status bar. Overflow hidden. | `app/compositor.css` |
| Rail | `--rail-w: 52px`; fixed vertical icon strip, top/bottom groups. Collapses to 42px below 640px. | `tokens.css`, `compositor.css` |
| Sidebar | Default 280px, resizable 220–560px through `.sidebar-resize-handle`; `localStorage` owns `open/pinned/width`; pinned in flow, overlay absolute at `left: var(--rail-w)` with z-index 35/backdrop 30. Pin/unpin and 180ms closing animation in `App.tsx`. | `App.tsx`, `compositor.css` |
| Central canvas | `.compositor-canvas` flex 1, padding 8px, holds either one solo `Tile` or a react-resizable-panels split group. | `compositor.css`, `App.tsx:1624` |
| Split group | Horizontal ≥861px, vertical ≤860px; both tiles own border/radius/shadow today so split reads as two cards separated by canvas gap. | `compositor.css`, `premium.css`, `App.tsx` |
| Tiles | Header 38px with traffic dot, optional icon, title, badge, actions; body scrolls internally. `container-type: inline-size` allows composer/title queries. | `Tile.tsx`, `compositor.css` |
| Right panel | Uses the same `Tile` (`id="tasks"`) with embedded `TaskSidebar`, so the tile header supplies title/solo/close controls. In narrow split it stacks below chat. | `App.tsx`, `TaskSidebar.tsx` |
| Status bar | 30px bar; left mode/full-access/guard/project, center tile indicator, right approvals/running/provider/palette. No JS responsive collapse; legacy CSS hides tile/project at breakpoints and can clip critical labels at very narrow widths. | `StatusBar.tsx`, `compositor.css` |
| Layer order | `tokens → base → shell → compositor → premium → phantom`. Premium has repeated skin passes and `!important` on focused tile, overlay scrim, modal glass, drawer radius. | `main.tsx`, `StyleLayers.test.ts` |

### Focus, keyboard, workspaces, overlays

- App owns `activeWorkspace` (default 2), `focusedTile`, `soloTile`, `tasksOpen`,
  sidebar state. `Ctrl+1..3` select workspaces, `Ctrl+;`/`'` focus tiles,
  `Ctrl+\` solo, `Ctrl+B` sidebar, `Ctrl+Shift+T` tasks, `Ctrl+P` palette,
  `Ctrl+G` approvals, `Esc` unwinds top-down overlays before sidebar/tile
  changes.
- Tile click focuses unless text is selected; clicking header also focuses;
  header double-click toggles solo. Actions stop propagation.
- Sidebar overlay has backdrop; pinned sidebar has resize separator; search
  ArrowDown enters conversation list; ArrowUp returns; project actions use
  native `<details>`.
- Overlay focus traps exist for palette/approvals/shortcuts/settings/attack/
  scope/findings/create-project/report-compare/task-drawer. Escape handling is
  present per component and globally in `App.tsx` escape chain.
- Shared overlays currently have inconsistent radii/glass/backdrop due to
  premium's one-size `!important` glass block; task drawer already migrated to
  one flat elevated surface (`pp-drawer`).

---

## 2. Component migration map (before edits)

| Component / files | Active legacy selectors | Existing Phantom rules | Stage C action | Behavior preserved |
|---|---|---|---|---|
| **Navigation rail** `NavigationRail.tsx` | `.compositor-rail`, `.rail-top/.rail-bottom`, `.rail-logo`, `.rail-btn`, `.rail-btn.is-active`, `.rail-badge-warn`, `.rail-badge-dot`, `.rail-divider` (`compositor.css`, `premium.css`) | Section 1 rail block (`phantom.css:111–160`) | Restructure into primary destinations (Home, Projects, Operations, Library), utility tools, and workspaces 1–3 with labels; add `aria-current` on active destinations; numeric running badge; remove inline 11px workspace style. Restyle as an instrument: full-bleed active rail/filament, no rounded-square active chip, structural group captions, consistent 12px text token, accessible hover/focus. | Every callback/prop, labels/roles/titles, workspace switching, approvals/tasks badges, theme/settings/shortcuts. |
| **Sidebar** `Sidebar.tsx` | `.sidebar*`, `.sidebar-head`, `.sidebar-brand*`, `.btn-new-chat`, `.sidebar-search`, `.task-list-item`, `.conv-row`, `.conv-btn`, `.conv-delete`, `.conv-active`, `.project-btn`, `.project-chats`, `.project-actions-menu`, `.sidebar-gate-*` (`shell.css`, `compositor.css`, `premium.css`) | Section 1 sidebar block + light corrections (`phantom.css:162–286`, `3594–3608`) | Add `.sidebar-actions` group, explicit project action text label, current-project class marker; calm header/actions; flat rows without per-row card boxes; tree connector indentation with branch hairlines; selected project/conversation = left filament + weight + tint (not color alone); hover/focus-revealed delete with persistent keyboard access; plain mono counts; flat approvals inbox. Remove inline header styles. | All props/state, search/content matching, keyboard traversal, pin/unpin/close, resize, project add/remove/export/open/workspace/scope/findings/playbooks, private sessions, delete confirmation, dev panel. |
| **Compositor frame** `Tile.tsx` / `App.tsx` | `.compositor-canvas`, `.compositor-split-group`, `.compositor-gutter*`, `.compositor-tile*`, `.compositor-tile-header`, `.tile-traffic-dot`, `.compositor-tile-title`, `.tile-action-btn`, `.compositor-tile-body` (`compositor.css`, `premium.css`) | Section 1 tile rules + B.1.1 tile header block (`phantom.css:30–109`, `4694–4780`) | Move split frame onto `.compositor-split-group` (one border/radius/surface); tiles within split become borderless regions separated by a hairline gutter; solo tile remains one framed surface. Refine header hierarchy/height, focus ring via inset filament + accessible `:focus-visible` on tile/actions, inactive state subtle not dimmed, stronger drag handle feedback, padding rhythm, data attributes. Remove duplicate tile header rules from B.1.1 section after consolidating into section 1. | Solo/split/tasks-solo workspaces, tile focus, double-click solo, solo button/actions, resize panels, composer container queries, scroll ownership. |
| **Right panel** `TaskSidebar.tsx` / `Tile.tsx` | `.task-sidebar*`, `.task-sidebar-tabs`, `.task-sidebar-card`, `.workspace-context-*`, `.engagement-*`, `.agent-*` (`shell.css`, `compositor.css`, `premium.css`) | Section 8 full flat inspector (`phantom.css:3640–4520`) | Preserve flat inspector; add scoped frame treatment for `data-tile-id="tasks"` (context surface, hairline left/connector relationship, compact header tabs/heading alignment), refine tab strip/heading/close-solo relationship, ensure state preserved across close/reopen/resize. No new cards; no changes to Session summary/context/quick scans/agent graph/gate band. | Tabs, keyboard traversal, cancel, details, approvals/deny rollback, quick scans, project destinations, run links, close. |
| **StatusBar** `StatusBar.tsx` | `.compositor-statusbar`, `.statusbar-left/center/right`, `.statusbar-mode-pill`, `.statusbar-mode-full-tag`, `.statusbar-scope-chip`, `.statusbar-project-chip`, `.statusbar-tile-indicator`, `.statusbar-solo-tag`, `.statusbar-widget*` (`compositor.css`, `premium.css`, media 860/640) | Section 1 status bar block (`phantom.css:288–363`) + light correction | Restructure into always-visible critical group (workspace mode, full access, guard/scope, pending approvals, running count) and a `.statusbar-secondary` group (tile focus/solo, project context/size, provider, palette). Wide: `display: contents` inline flow. Narrow (≤1120px): secondary becomes an accessible `Details` disclosure popover (`aria-expanded`, `aria-controls`, Escape closes, close on action); critical items remain visible and wrap at very narrow widths instead of clipping. Flat editorial bar without pill borders except the single warning approval band; semantic state dots; no arbitrary hiding of guard/security. | Existing text/classes/roles (`WS 2: SPLIT`, `GUARD: ACTIVE`, `FULL ACCESS`, `CHAT`, `SOLO [Ctrl+\]`, path/size, approvals/running/provider/palette), callbacks, radio status semantics, aria labels. |
| **Shared overlays** modal/drawer/popover components | `.drawer-overlay`, `.approval-modal-overlay`, `.palette-overlay`, `.palette`, `.approval-inbox-modal`, `.settings-page`, `.settings-modal`, `.shortcuts-modal`, `.attack-modal`, `.scope-panel-modal`, `.findings-panel-modal`, `.report-compare-modal`, `.create-project-modal`, `.compositor-context-menu`, `.mode-menu`, `.model-menu`, `.mention-menu`, `.project-actions-menu-body`, `.workbench-overlay` | `.pp-drawer-overlay`, `.pp-drawer` only | Add one shared Phantom overlay layer: solid elevated surface, restrained scrim token, consistent header rhythm/typography, consistent close/focus ring, internal scroll, `modal-enter` fade+scale for dialogs, slide only for edge drawer/sidebar, and explicit reduced-motion coverage. Documented legacy overrides for premium's glass `!important` block; task drawer stays reference. | Focus traps, Escape/backdrop close, keyboard shortcuts, scroll, all modal content/actions. |
| **CSS** `phantom.css` | Legacy sheets remain frozen bug-fix only | 7,260 lines; duplicate tile header rules between §1 and §9; statusbar rules split | Consolidate Stage C shell rules inside §1/§8 rather than appending a new skin; remove duplicated tile-header block from §9 while retaining narrow composer rules; add §12 for shared overlay language and narrow shell guards. No new stylesheet, no raw colors, no uncontrolled `!important`; each unavoidable legacy override carries a `legacy:` comment. | StyleLayers/DesignTokens tests. |

---

## 3. Responsive verification targets

1. `1908×1027` desktop wide.
2. `1440×900` medium desktop.
3. `900×800` narrow split (vertical).
4. `760×800` narrow split (vertical).
5. Narrow floating compositor (520–600px) with critical status visible,
   details accessible, tiles/controls reachable.
6. Light theme equivalents for wide shell and contextual surfaces.

Checks: no horizontal overflow, no clipped controls, sidebar navigable,
tile controls reachable, right panel usable, status bar never hides
guard/security/approvals/running/mode, focus visible and not behind
overlays, reduced motion honored.

---

## 4. CSS consolidation opportunities this stage

- Move the lone `.compositor-tile-title` / `.compositor-tile-header` narrow
  rules from §9 into §1 shell frame rules (single owner).
- Keep §8 right-panel flat inspector rules; add only frame/relationship rules
  at the top of §8.
- Replace duplicate `.pp-drawer-overlay` scrim declaration with the shared
  overlay scrim in §12 (task drawer keeps its drawer-specific surface rules).
- Do not delete legacy sheets wholesale: premium/compositor/shell still own
  unmigrated Project/Library/Workbench/Settings internals; record remaining
  legacy selector ownership in `CSS_CONSOLIDATION.md`.
