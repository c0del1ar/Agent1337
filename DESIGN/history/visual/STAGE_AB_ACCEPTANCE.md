# Stage A/B Acceptance — Phantom Purple Foundation

> **Historical record.** This document records a completed stage of the Phantom Purple visual migration. The exhaustive native capture sets it references were retired during F.5 documentation consolidation; only the curated synthetic showcase in `docs/screenshots/showcase/` is retained. Keep this for engineering context; it is not an active implementation instruction.

Branch: `feat/design/phantom-purple-foundation` (from verified `main` @ `1896036`).

---

## 1. Deliverables map

| Requested deliverable | Where |
|---|---|
| Design audit of existing application | `DESIGN/PHANTOM_PURPLE_V2.md` §1 (findings, preserved constraints, `UI.md` rule dispositions) |
| Phantom Purple v2 visual specification | `DESIGN/PHANTOM_PURPLE_V2.md` §2–§3 |
| Anti-nested-surface specification | `DESIGN/ANTI_NESTED_SURFACES.md` |
| CSS consolidation strategy | `DESIGN/history/visual/CSS_CONSOLIDATION.md` |
| Component migration map | `DESIGN/history/visual/COMPONENT_MIGRATION_MAP.md` |
| Home / Command Center spec + implementation | `DESIGN/PHANTOM_PURPLE_V2.md` §3A; `EmptyState.tsx`; `app/phantom.css` §2 |
| Chat / Inline Execution Trace spec + implementation | §3B; `ChatArea.tsx`, `ZCodeToolRow.tsx`, `MessageView`/`LiveTurn` via scoped CSS; `app/phantom.css` §3 |
| Multi-agent graph | §3B / migration map D; `AgentTree.tsx`; `app/phantom.css` §4 |
| Operations / Runs spec + implementation | §3C; `OperationsWorkspace.tsx`, `RunsPanel.tsx`; `app/phantom.css` §5 |
| Tokens + Moonlit Lilac light theme | `frontend/src/design/tokens.css`, contrast verified in `test/DesignTokens.test.ts` |
| CSS layer consolidation | `frontend/src/main.tsx`, `frontend/src/app/phantom.css`, `test/StyleLayers.test.ts` |
| Native visual acceptance captures | `the retired Stage A/B capture set ` (index + capture notes in its README) |

---

## 2. Token / contrast verification

`DesignTokens.test.ts` passes for both themes:
Phantom Void surfaces (`#0B0814`, `#100C1A`, `#151020`, `#211831`, `#0D0917`)
and Moonlit Lilac surfaces (`#EFEAF8`, `#EAE3F6`, `#F5F1FC`, `#FBF9FF`,
`#F1EBFB`, `#E6DDF4`) with every text/status token ≥ 4.5:1. Minimum measured
ratios: dark 5.81:1 (`--text-muted` on elevated `#302341`), light 4.90:1
(`--ok` on inset). No font-size below 12px; all new sizes use `--font-scale`.

---

## 3. DOM / computed-style audit (Playwright, production bundle)

Run with realistic fixtures against `frontend/dist` (the same bundle embedded
in the native app), 1440×900, dark + light:

| Check | Result |
|---|---|
| Home hero title | Space Grotesk 38px; light-theme computed color `rgb(27, 18, 48)` (legacy transparent text-fill overridden) |
| Home section labels | Inter 12px, `text-transform: none` (no mono uppercase) |
| Home setup rows / workflow rows / recent rows | background `rgba(0,0,0,0)`, border-top `0px` (hairline row borders only) |
| Home horizontal overflow | `0` after hero orbit clipping |
| Chat collapsed trace row | background transparent, border `0px`, header 42px, tool name Inter 600 13.5px, status text transparent bg |
| Chat gate row | single warning band: 2px amber left border (`rgb(242,194,127)`), Allow + Deny buttons present |
| Chat expanded well | one inset surface `rgb(13,9,23)`, 1px border, 8px radius; child sections/metrics/terminal all transparent with 0 border; 15 bounded log lines; light theme resolves inset to `rgb(230,221,244)` |
| Chat light theme | user bubble transparent, trace row transparent, gate band light-corrected, page `rgb(239,234,248)` |
| Agent graph | 4 nodes, card bg transparent / border 0px, 1px child connector border, role badge transparent, title Inter sentence case |
| Operations Runs | 2 flat rows; selected row transparent+13% accent tint with 2px inset accent rail; inventory border-right 1px, no outer card border; metadata grid transparent/0 border; entity rows transparent/0 border; gate row 2px warning rail; timeline thread 1px; title Space Grotesk 28px; active tab underline 2px |
| Horizontal overflow (Chat/Operations/Home) | `0` |
| Narrow 900px Operations | single-column grid (`grid-template-columns: 475px`), list border-bottom 1px, no horizontal overflow |
| Console/page errors during audit | none |

### Container reduction vs baseline (qualitative, grounded in CSS + captures)

| Surface | Baseline | Phantom Purple |
|---|---|---|
| Home | setup card grid, 4 workflow cards, nested variant panels, boxed status strip, row cards | one bordered input control; flat hairline-separated setup/recent/workflow rows; transparent/0-border verified |
| Chat | `.zcode-tool` card per invocation + nested foldout sections/metrics/terminal cards + boxed status pills | flat trace rows connected by thread/dot; only expanded output well is a surface; metrics/terminal transparent inside it |
| Operations Runs | two bordered panels, bordered list rows, boxed metadata grid, per-entity cards, gate cards | two flow columns separated by hairline; flat rows/sections; one warning band per gate; inline metadata; vertical timeline thread |
| Agent tree | bordered card per agent + nested detail box | connected node rows on surface, hairline child connector, single inset for result |

---

## 4. Test & build verification

- `cd frontend && npm test -- --run` → **70 files, 470 tests passed**
- `cd frontend && npm run build` → success (CSS 454 kB / gzip 67 kB)
- `cd frontend && npm audit --audit-level=high` → **0 vulnerabilities**
- `~/go/bin/wails build` → success (`build/bin/agent1337`, WebKitGTK `webkit2_41`)
- `gofmt -l .` clean; `go vet -tags webkit2_41 ./...` clean; `staticcheck ./...` clean; `GOOS=darwin CGO_ENABLED=0 go build ./internal/...` clean
- `go test -race -tags webkit2_41 ./...` → all packages pass
- Native app launched from isolated copy of real profile; captures listed in
  `the retired Stage A/B capture set`
- No Go backend, database migration, gateway, scope, approval semantics, or
  existing CSS files were modified.

---

## 5. Known limitations / next steps

- Legacy `shell.css` / `compositor.css` / `premium.css` remain in the cascade
  frozen at bug-fix; all ~581 legacy raw color literals remain on the burn-down
  plan in `DESIGN/history/visual/CSS_CONSOLIDATION.md`. `phantom.css` is token-only and scoped.
- Light theme requires a small correction block (§7 in `phantom.css`) because
  legacy `premium.css` light rules outrank single-class selectors; these
  corrections disappear when legacy rules are deleted in Phase 4.
- Settings, Project Workspace, Library, Workbench, and Task Detail Drawer keep
  their structure; they inherit the new palette/typography but are not
  redesigned in Stage A/B.
- `09-chat-runtime-preview.png` is fixture-based (isolated testing context) to
  demonstrate live/gate states; the seven required acceptance captures are
  native.

---

## 6. Stage B.1 refinement verification

- `cd frontend && npm test -- --run` → **71 files, 473 tests passed**
  (added `RightPanelInspector.test.tsx`: 3 tests).
- `npm run build` → success; `npm audit --audit-level=high` → 0 vulnerabilities.
- `git diff --check` → clean.
- Native Wails rebuild (`~/go/bin/wails build`) succeeded; captures stored in
  `the retired Stage B.1 capture set `.
- Playwright computed-style audit (production bundle, dark + light):
  - Home: 3 orbital rings present; target input 54px (16.5px mono), dark inset
    `rgb(13,9,23)` / light `rgb(230,221,244)`; workflows head present; zero
    horizontal overflow; quick/setup rows transparent with hairline-only borders.
  - Right panel session summary: transparent/0-border root with 1px bottom
    hairline; metrics `display:flex`, transparent/0-border each (inline, not cards).
  - Task inventory: normal rows transparent, 0 border, 0 radius; gate row is a
    single warning band with 2px warn rail and Allow/Deny; light theme resolves
    the warn tint and rail from semantic tokens; panel overflow 0.
  - Workspace Context/Quick Scans: transparent/0-border container, 1px hairline
    rows, single-column launch list, sentence-case Inter headings.
  - Operations Agents: flat rows (0 border top, 1px bottom hairline), transparent
    status pills, 3 status nodes, 13.5px objective copy, zero row gaps.
  - Console/page errors: none.
- Updated captures: `the retired Stage B.1 capture set 01`–`07`.

---

## 7. Stage B.1.1 corrections

- **Session metrics semantics**: `EngagementTile.tsx` labels `summary.tasks` as
  `tasks` (backend `COUNT(*) FROM tasks`, never a Run count). Regression test in
  `EngagementTile.test.tsx` asserts the label list ends in `tasks` and never
  `runs`; no Run count is fabricated.
- **Workspace Context**: the provider-status row is labeled `Model provider`
  (from `providerStatusView`), not `Gateway`. Regression test in
  `RightPanelInspector.test.tsx` asserts `Model provider` is present and
  `Gateway` is absent.
- **Narrow composer / tile header**: `Composer.tsx` groups controls into left
  (mode + attachments) and right (model, quality/effort, stop/send) groups;
  `phantom.css` adds container-query wrapping at tile width ≤ 620px and ≤ 420px,
  right-anchors model menus, ellipsizes long tile titles before action buttons,
  and keeps title text available via tooltip. Verified at 900×800 and 760×800:
  zero horizontal overflow, no tile-title/action collision, zero clipped
  composer controls, model menu fully inside the tile and viewport.
- **Task Detail Drawer**: `.pp-drawer` scope flattens the drawer into one
  elevated surface + editorial header + underline tabs + compact run summary /
  inline metrics / flat hairline blocks / one technical inset (JSON panel, log
  console, artifact preview, or result detail) with flat rows in Results, Files,
  Detection, and Agents tabs. All tabs, Run again, Workbench, Copy summary,
  Results, Logs, Files, Detection, and Agents behavior remain intact. Legacy
  `!important` surface/selection overrides are explicitly marked `legacy:`.
- **Verification**: `npm test` 71 files / 474 tests passed; `npm run build`
  passed; `npx tsc --noEmit` passed; `git diff --check` clean; native Wails build
  succeeded. Captures: `the retired Stage B.1.1 capture set 01`–`09`.

---

## 8. Stage B.1.2 results readability & task terminology

- **Task summary terminology**: `OverviewTab.tsx` now labels the single-task
  drawer summary `Task summary` (aria-label, visible kicker, copy tooltip). The
  data source is the individual `TaskDTO` (task status, task counters, task
  timeline), not a Run aggregate. New regression test
  `TaskSummaryTerminology.test.tsx` asserts `Task summary` is present and
  `Run summary` is absent.
- **Results table**: `.pp-drawer` results table uses a stable fixed layout at
  normal drawer width (min-width 560px, fits the 562px content width at the 600px
  drawer — no horizontal scroll, no arbitrary word-breaking). `Finding` action
  stays on one line (`white-space: nowrap`, auto height). The results wrapper
  keeps `overflow-x: auto` when narrower widths require it.
- **Compact narrow results**: `ResultsTab.tsx` adds `data-label` to all flat and
  child row cells; at drawer container width ≤ 540px, the table becomes a
  labelled compact row presentation (thead hidden, rows stacked, clear field
  labels) with expanded detail rows preserved as a single inset surface.
  Search, filters, sorting, pagination, host grouping, live results, raw JSON
  disclosure, and Finding promotion are unchanged.
- **Verification**: `npm test` 72 files / 475 tests passed; `npm run build`
  passed; `npx tsc --noEmit` passed; `git diff --check` clean; native Wails build
  succeeded. Captures: `the retired Stage B.1.2 capture set 01`–`08`
  (normal/narrow/expanded Results + Overview in dark and light).
