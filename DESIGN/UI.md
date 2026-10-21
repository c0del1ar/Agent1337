# UI — visual language, interaction spec, and the path there

The design north star: **the app presents like a compositor showing
tiles, not a document with panels.** Hyprland's feel comes from four
properties this app adopts: tiles with gaps, focus as a first-class
visual, cheap motion everywhere, and keyboard-first navigation.

Constraints that shape everything below:

- The renderer is WebKitGTK (Wails). Small-area `backdrop-filter` blur
  and transform/opacity animations are fine; full-screen blur and
  per-frame layout animation (width/height/top) stutter.
- There is an existing token system (`frontend/src/design/tokens.css`)
  and component set. This is an evolution of it, not a UI-kit
  adoption. No heavy dependencies except where named
  (`react-resizable-panels`).
- Everything must respect `prefers-reduced-motion` (all animation off)
  and keep focus-visible rings — compositor feel never justifies
  invisible focus.

## 1. Layout — the tile canvas

```
┌────┬──────────────────────────────────┬─────────────────────┐
│rail│  CHAT tile (focused)             │  TASKS tile         │
│ 48 ├──────────────────────────────────┤                     │
│px  │  COMPOSER (docked to tile bottom)│  agent tree / logs  │
└────┴──────────────────────────────────┴─────────────────────┘
│ status bar: mode · project · provider · approvals · tasks  │
```

- **Rail**: the current left sidebar collapses to a 48px icon strip
  (new chat, projects, tasks, playbooks, settings, approvals badge).
  The full sidebar (projects tree, search, history) becomes an overlay
  drawer that slides over the chat when the rail icon is clicked, or
  pins wide on large screens — user choice, persisted.
- **Tiles, not columns**: Chat, Tasks, Agent Tree, and Log are panel
  instances on a gapped CSS-grid canvas. Default arrangement equals
  today's layout. Draggable gutters resize splits; a focused tile can
  be soloed (expand over the canvas) and restored.
- **Gaps 8px, tile radius 10–12px**, background slightly darker than
  tile surfaces — the gap reads as the compositor "wallpaper".
- **Status bar** (waybar-like, full width, thin): mode pill (colored),
  active project, provider heartbeat dot, pending-approval count,
  running-task count. Content currently scattered across headers
  concentrates here.

## 2. Visual language

| Token | Value | Why |
|---|---|---|
| `--tile-gap` | 8px | The gap IS the wallpaper; smaller reads cramped, larger wastes a data-dense app. |
| `--tile-radius` | 12px | Hyprland-range rounding; below 8px reads "browser card". |
| `--tile-border` | 1px `--border-subtle` | Borders over shadows: shadows read "website", 1px borders read "compositor". |
| `--tile-border-focus` | 1px accent + faint glow | The active-window border — THE compositor signal. Only one focused tile at a time. |
| inactive dim | tile content at ~85% opacity | Focus dimming, like an unfocused window. |
| overlay glass | `backdrop-filter: blur(12px)` + ~75% bg | Modals, drawers, palette, rail overlay — overlays only; never the canvas background (perf). |
| motion | 150–200ms, `cubic-bezier(0.2, 0.8, 0.2, 1)` | Fast-out easing feels responsive; >250ms feels sluggish. |

**Motion inventory** (transform/opacity only, never layout properties):

- tile focus transition: border + glow fade (150ms)
- drawer/rail overlay: slide-in from edge (200ms)
- modal + palette: fade + scale 0.98→1 (150ms)
- approval inbox items: collapse/expand (150ms)
- new task card entrance: fade + translateY 4px (150ms)
- workspace switch: crossfade of the tile canvas (180ms)

All disabled under `prefers-reduced-motion`.

**Type**: data stays monospace, chrome stays sans — already true.
Font-scale system (`--font-scale`) keeps working; tiles size from
tokens, not pixels.

## 3. Interaction — keyboard first

The "smooth" of a compositor is mostly never needing the mouse.

| Keys | Action |
|---|---|
| `Ctrl+P` | Palette as launcher: chats, tasks, actions, projects — fuzzy-scored. Primary navigation. |
| `Ctrl+1..3` | Workspaces = view arrangements (chat / tasks / report) — same panels, different tiles. |
| `Ctrl+;` / `Ctrl+'` | Move focus between tiles (visual: focus border + glow). |
| `Ctrl+W` | Collapse/solo the focused tile. |
| `Ctrl+G` | Approval inbox; `a` approve / `d` deny on the focused item. |
| `Ctrl+N` | New chat (exists). |
| `Ctrl++` / `Ctrl+-` / `Ctrl+0` | UI font scale up / down / reset, stepping the same levels as Settings. |

- **Which-key hint bar**: while `Ctrl` is held, a small bottom-right
  overlay lists available continuations (Hyprland cheatsheet energy).
  Cheap: a static map of the table above.
- Focus management: every interactive list (tasks, chats, results)
  supports arrow-key navigation with a visible cursor; focus-visible
  rings stay on for keyboard users.
- The composer is always reachable: `Ctrl+I` focuses it from any tile.

## 4. Component treatments

- **Task cards**: read as mini-windows inside the Tasks tile — header
  bar with traffic-light-like status dots, monospace body, expand into
  the full drawer on click. Entrance/exit animated per the inventory.
- **Approval items**: the strongest visual weight in the app — warn
  accent border, keyboard-first (a/d), nothing else competes for
  attention while one is pending.
- **Modals/drawers**: glass surface, radius 12, slide/fade per
  inventory; the canvas behind dims to ~60%.
- **Streaming output**: no entrance animation on log lines (perf);
  virtualized as today. Only the card containing it may animate once.
- **Live results**: while a task runs, the Results tab is a feed, not a
  page. Rows arrive on the same 200 ms batch as logs, filtered and
  sorted in the client, newest last. Pagination is hidden in that state
  because offsets shift under every flush; when the run ends the live
  buffer is dropped and the table goes back to DB pages. The event
  carries only the tail of each batch — the database still receives
  every row.
- **Engagement tile**: the top of the Tasks sidebar summarises the whole
  session — hosts touched, distinct open ports, findings by severity,
  and the top targets. Its numbers come from an aggregate over
  `task_results`, never from summing per-task counters: re-scanning a
  host must not double-count the same open port. It hides itself when
  the conversation has recorded nothing, so it never reads as an empty
  placeholder.
- **Geo map**: the Map tab plots the `latitude`/`longitude` that
  `ip_geo` writes into `extra`. The coastline is a constant path
  (`lib/worldLand.ts`) projected once at build time, so the map needs no
  tiles, network, or mapping library, and the markers use the same
  equirectangular formula as the coastline — a point can never drift off
  its own city. Rows without coordinates are skipped rather than drawn
  at 0,0: private and reserved addresses genuinely have no location, and
  inventing one would be a false claim. Hosts sharing a city merge into
  one marker labelled with the count. The tab only exists for tools that
  record coordinates.
- **ATT&CK coverage matrix** (`Ctrl/⌘+Shift+A`): one column per tactic in
  ATT&CK Enterprise order, one cell per technique the build can emulate.
  A cell's colour answers one question — "if this technique was tried in
  this engagement, did defenders see it?" — so `detected` wins over
  `not_detected` when a technique ran twice with different verdicts, and
  `unknown` outranks `not_detected` so ignorance never reads as safety.
  Techniques that never ran stay visible as dashed, colourless cells: a
  gap in coverage is information, and hiding it would make the matrix
  look complete. Tactic membership is derived in the backend from
  `MitreID` (`internal/registry/attack.go`) rather than repeated in 65
  tool manifests, and an id with no known tactic is listed as "unmapped"
  instead of being guessed into a column. Cells open the tasks that ran
  them.

## 5. Implementation phases

**Phase A — tokens & surfaces (reskin, no logic changes).** Add
gap/radius/focus/dim tokens; wrap sidebar, chat, and task sidebar as
bordered rounded tiles on a gapped grid; add the status bar; unify
modals/drawers on glass. The app reads "Hyprland-ish" immediately;
everything else still works.

**Phase B — real tiles.** Introduce the panel system with
`react-resizable-panels` (headless, keyboard-accessible splitters —
do not hand-roll drag logic). Panels become registered components with
persisted layouts. Rail + overlay sidebar conversion lands here.

**Phase C — workspaces & motion.** `Ctrl+1..3` view arrangements,
focus traversal (`Ctrl+;`/`Ctrl+'`), which-key bar, the full motion
inventory, and a focus-management audit.

**Perf gate throughout**: the worst case is the task drawer streaming
(counters + progress + logs) while tiles animate. Test that scenario
on WebKitGTK at every phase; drop any animation that drops frames.
