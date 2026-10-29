# UI — visual language, interaction spec, and the path there

The design north star: **the app presents like a tactical compositor showing
tiles, not a document with panels, and operates as an investigation workbench,
not a chat-centric agent harness.**

Hyprland's feel comes from four properties this app adopts: tiles with gaps,
focus as a first-class visual, cheap motion everywhere, and keyboard-first
navigation.

Product positioning:
> **"Agent1337 is a local-first, keyboard-driven security investigation compositor.**  
> *A workspace where operators orchestrate tasks, inspect live intelligence, and work with evidence—not merely prompt an AI to execute tools."*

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
- **Zero fake data**: when an engagement has no hosts, ports, geo points,
  or MITRE tactics, widgets hide cleanly or display environment context;
  they never render zeroed dummy gauges or empty maps.

---

## 1. Layout — the tile canvas

```
┌────┬──────────────────────────────────┬─────────────────────┐
│rail│  MAIN tile (focused)             │  SIDE tile          │
│ 48 ├──────────────────────────────────┤                     │
│px  │  COMPOSER (docked to tile bottom)│  adaptive context   │
└────┴──────────────────────────────────┴─────────────────────┘
│ status bar: mode · project · gateway · policy · approvals · tasks │
```

- **Rail**: 48px icon strip (new mission, projects, tasks, playbooks, settings,
  approvals badge). Overlays drawer on click or pins wide on large displays.
- **Tiles, not columns**: Main Tile and Side Tile are panel instances on a gapped
  CSS-grid canvas (`react-resizable-panels`). Draggable gutters resize splits; a
  focused tile can be soloed (`Ctrl+W`) and restored.
- **Gaps 8px, tile radius 10–12px**, background slightly darker than tile
  surfaces (`#0B0C10` vs `#12141C`) — the gap reads as the compositor "wallpaper".
- **Status bar** (waybar-like, full width, thin): mode pill (colored), active project,
  provider/gateway heartbeat dot, active scope guard, pending-approval count,
  running-task count.

---

## 2. Visual language

| Token | Value | Why |
|---|---|---|
| `--tile-gap` | 8px | The gap IS the wallpaper; smaller reads cramped, larger wastes space. |
| `--tile-radius` | 12px | Hyprland-range rounding; below 8px reads "browser card". |
| `--tile-border` | 1px `--border-subtle` (`rgba(255,255,255,0.08)`) | Borders over shadows: shadows read "website", 1px borders read "compositor". |
| `--tile-border-focus` | 1px accent (`#8B5CF6`) + faint glow | The active-window border — THE compositor signal. Only one focused tile. |
| inactive dim | tile content at ~85% opacity | Focus dimming, like an unfocused window. |
| overlay glass | `backdrop-filter: blur(12px)` + ~75% bg | Modals, drawers, palette, rail overlay — overlays only; never the canvas. |
| motion | 150–200ms, `cubic-bezier(0.2, 0.8, 0.2, 1)` | Fast-out easing feels responsive; >250ms feels sluggish. |

### Color Semantics
- **Obsidian Canvas (`#0B0C10`) & Tile (`#12141C`)**: High contrast, minimal glare.
- **Violet Accent (`#8B5CF6`)**: Reserved for keyboard focus ring, primary action pill, and brand marks. Never painted indiscriminately across every card.
- **Emerald (`#10B981`)**: Live host, open port, successful run, active verified asset.
- **Amber (`#F59E0B`)**: Approval gate required (`Ctrl+G`), scope boundary warning, suspicious finding.
- **Rose (`#EF4444` / `#F43F5E`)**: Critical/High finding, blocked run, fatal execution error.
- **Slate / Cyan (`#64748B` / `#06B6D4`)**: Technical metadata (IP/CIDR, ASN, MITRE technique ID, hashes).

---

## 3. Interaction — keyboard first

The "smooth" of a compositor is mostly never needing the mouse.

| Keys | Action |
|---|---|
| `Ctrl+P` | Palette as launcher: missions, tasks, actions, projects — fuzzy-scored. |
| `Ctrl+1..3` | Workspaces = view arrangements (default / tasks / report). |
| `Ctrl+;` / `Ctrl+'` | Move focus between tiles (visual: focus border + glow). |
| `Ctrl+W` | Collapse/solo the focused tile. |
| `Ctrl+G` | Approval inbox; `a` approve / `d` deny on the focused item. |
| `Ctrl+N` | New mission / clear engagement. |
| `Ctrl+I` | Focus operator composer from any tile. |
| `Ctrl++` / `Ctrl+-` / `Ctrl+0` | UI font scale up / down / reset. |

- **Which-key hint bar**: while `Ctrl` is held, a small bottom-right overlay lists
  available continuations.
- **Focus management**: every interactive list (tasks, results, findings) supports
  arrow-key navigation with a visible cursor.

---

## 4. The 3-State Workspace Lifecycle

The tile layout adapts dynamically across the engagement lifecycle:

### State 01 · Idle (Mission Setup)
* **Main Tile**: Mission & Workflow Launcher.
  - Polymorphic target input: Domain, Web URL, CIDR/IP, Cloud ARN, or Handle.
  - Structured Action Intents (e.g. *Surface Discovery*, *Exposure Verification*, *OSINT*).
  - Parameter pills with instant execution (`[Target: api.target.internal] [Mode: Passive] -> [Run ⏎]`).
  - Docked Operator Console for natural language queries or slash commands.
* **Side Tile**: Environment & Scope Context.
  - Active Project / Target Scope (`Guard: Enforced` / `Allowed Targets`).
  - Gateway health, latency, active provider posture.
  - Recent sessions for rapid resumption.
  - Zero fake metrics or empty maps.

### State 02 · Running (Live Execution Stream)
* **Main Tile**: Execution Stream & Plan.
  - Multi-step progress (`PlaybookStepper`).
  - Real-time agent turn and tool streaming events.
  - Inline Human Approval Gate (`<kbd>a</kbd>` Approve / `<kbd>d</kbd>` Deny).
  - Docked Operator Console to steer or ask questions mid-run.
* **Side Tile**: Live Intelligence.
  - Adaptive tabs:
    - `Assets / Surface`: Discovered hosts, open ports, service banners.
    - `Findings`: Live exposures with evidence links.
    - `Tasks & Logs`: Sub-workers and raw log tails.
    - `Map`: Geo markers (mounted only when coordinates exist).
    - `ATT&CK Matrix`: Technique coverage heatmap (mounted only when MITRE IDs exist).

### State 03 · Completed (Assessment Results & Evidence)
* **Main Tile**: Assessment Summary.
  - Executive & technical verdict.
  - Mapped assets count, omitted/skipped scopes, failed vectors.
  - Report export buttons (Markdown / STIX 2.1) and re-test triggers.
* **Side Tile**: Evidence & Findings Ledger.
  - Filterable findings list with severity pills, affected assets, and reproducible proof.
  - Generated artifacts list (`.jsonl`, `.sqlite`, `.txt`).

---

## 5. Component treatments

- **Workflow Action Cards**: Clicking or focusing an action presents parameter pills
  and a direct execute trigger; it does not simply paste raw prompt text into the chat.
- **Task cards**: Mini-windows inside the Tasks tile — traffic-light status dots,
  monospace body, expands into detail drawer on click.
- **Approval items**: The strongest visual weight in the app — warn accent border,
  keyboard-first (`a`/`d`), nothing else competes for attention while one is pending.
- **Engagement tile**: Summarises the whole session — hosts touched, open ports,
  severity counts. Hides itself completely when the conversation has recorded nothing.
- **Geo map**: Equirectangular vector land path (`lib/worldLand.ts`), zero network
  tiles, active only for tools with coordinate outputs.
- **ATT&CK matrix**: One column per tactic in Enterprise order; detected vs not-detected
  verdicts; dashed for untried; opens linked tasks on click.

---

## 6. Implementation phases & Acceptance Criteria

**Phase A — Tokens & Surfaces**: Refined dark obsidian theme, 8px gaps, 1px border,
selective violet focus, Waybar status bar.

**Phase B — Structured Task Launcher & Idle Context**: Transform `EmptyState.tsx` into
a direct parameter launcher and `TaskSidebar.tsx` into an environment & scope posture tile.

**Phase C — Adaptive Side Tile & 3-State Workspace**: Dynamic tabs in Side Tile based on
real run data; Completed assessment summary view with Findings integration.

**Phase D — Compositor & Keyboard Motion Polish**: Focus traversal (`Ctrl+;`/`Ctrl+'`),
solo/restore (`Ctrl+W`), which-key bar, WebKitGTK frame-rate audit.

### Acceptance Criteria Checklist
1. [ ] Workflow launcher creates a structured task/intent, not merely pasting a prompt string into the composer.
2. [ ] Right panel (Side Tile) provides immediate utility in all three states (Idle, Running, Completed).
3. [ ] Zero fake data or empty charts displayed when no data exists.
4. [ ] Operator can smoothly navigate and focus panels using keyboard shortcuts.
5. [ ] Findings and evidence are traceable and reviewable without scrolling through long chat history.
6. [ ] Scope boundaries and approval gates are immediately visible at decision points.
7. [ ] WebKitGTK frame rates stay smooth during streaming logs and transitions.
