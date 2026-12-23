# Phantom Purple V2 — Ethereal Precision

> Authoritative visual identity reference for Agent1337. The Phantom Purple
> visual system was established in the Stage A/B foundation and completed
> through Stage E; it applies across the product.
> Governing scope: `agent1337-ux-architect` (product + compositor constraints),
> `Product Design & UX` (IA, hierarchy, workflows), `Frontend Design` (visual
> art direction), `Web Design Guidelines` (accessibility and responsive
> review). It supersedes the retired Obsidian Solid direction preserved at
> `DESIGN/history/visual/UI_OBSIDIAN_SOLID.md`.

**Core principle: Less Boxes. More Flow.**

Agent1337 is a cybersecurity lab workstation, not a generic AI chat app, a
SaaS dashboard, or an exploit console. Phantom Purple makes that legible
through atmosphere, typography, restrained spectral light, and connected
information flow — not through neon, glass, or more cards.

---

## 1. Audit — what exists today

Inspected baseline: `main` at `1896036`, frontend source, the then-current
Obsidian Solid spec (`DESIGN/history/visual/UI_OBSIDIAN_SOLID.md`),
`DESIGN/ARCHITECTURE.md`, `docs/UI_UX_BEHAVIOR_MAP.md`, and the original
native profile screenshots. Those exhaustive capture sets were retired during
F.5; the curated synthetic showcase lives in `docs/screenshots/showcase/`.

### 1.1 Visual inconsistencies found

1. **Three CSS generations in the cascade.** `shell.css` (9.7k lines),
   `compositor.css` (4.1k), and `premium.css` (9.7k) all style the same
   selectors. `premium.css` alone contains four successive rewrite passes
   (lines ~1–7k instrument skin, ~7k–9k UI.md v2 pass, ~8k/9k final polish).
   A component's real appearance cannot be known without grepping three files.
2. **Nested surface stacks.** Home stacks `.home-setup > .home-setup-step`,
   `.quick-grid > .quick-tile`, and nested concept rows; Chat renders a
   `.zcode-tool` row containing status pills, then an expanded
   `.zcode-tool-foldout` containing `.zcode-foldout-section` blocks,
   `.zcode-foldout-terminal`, and error cards; Operations wraps rows,
   sections, gates and timelines in bordered/backgrounded blocks. The result
   is a dated "component kit" look where almost every datum has its own box.
3. **Boxed metrics and pill proliferation.** Counters, task metadata, status,
   and secondary actions are all badge-shaped. When everything is a pill,
   status loses hierarchy and approvals stop dominating.
4. **Monospace uppercase label saturation.** the superseded Obsidian Solid spec (`DESIGN/history/visual/UI_OBSIDIAN_SOLID.md`) §2.6 made mono
   uppercase labels an identity device; in practice almost every heading,
   tile title, section label, and status readout is registered on the same
   machine-label volume, flattening hierarchy and adding visual noise.
5. **Flat, neutral identity.** The neutral blue-charcoal ramp and single
   violet ring read as "generic dark developer tool". The compositor canvas
   dot-grid is present but barely perceptible; there is no recognizable
   atmospheric signature beyond the brand color itself.
6. **Overly heavy chrome.** Tiles carry 1px borders + tinted header strips;
   sidebars use stacked controls and bordered rows; the status bar reads as a
   strip of boxed widgets. Focus is signalled with accent borders and glow
   that feel like a desktop console rather than a precision instrument.
7. **Typography hierarchy is shallow.** Body and chrome type are close in
   size and weight; display face (Space Grotesk) is mostly used on modal
   titles. Medium body sizes are fine (15px) but headings do not carry a
   distinct editorial voice.
8. **Legacy light theme is an afterthought.** It is a near-white inversion
   with the same structure; it does not have a complementary identity.

### 1.2 What must be preserved (hard constraints)

From `agent1337-ux-architect` and `docs/UI_UX_BEHAVIOR_MAP.md`:

- Compositor layout: left Navigation Rail, collapsible/pinnable/resizable
  Sidebar, central tile workspace, right Tasks & Agents tile, persistent
  Status Bar, Workspaces 1–3, keyboard controls, resizable panes.
- Execution semantics: gateway choke point, approval gates, retry, task
  detail navigation, copy invocation, live progress, error handling, bounded
  logs, private-session discard rules. **No behavior changes in this stage.**
- Operations destinations (Runs / Tasks / Agents / Approvals), Project
  Workspace, Library, Workbench, Settings routes and role/label contracts.
- All existing Wails bindings/stores/events; no mock backend or fixtures in
  production paths.
- Keyboard model (`Ctrl+P/K`, `Ctrl+1–3`, `Ctrl+G`, `Ctrl+B`, `Ctrl+/`,
  `Esc` hierarchy, composer slash/mention) and accessibility contracts
  (focus trap, reduced motion, status not by color alone).
- Existing test contracts: `.zcode-tool*`, `.compositor-*`, `.sidebar`,
  role/button names consumed by tests.

### 1.3 Disposition of the superseded Obsidian Solid rules

| Rule in the superseded Obsidian Solid spec (`UI_OBSIDIAN_SOLID.md`) | Disposition | Rationale |
|---|---|---|
| §1 calm surfaces, focus border, no glow abuse | **Retained (evolved)** | Focus still primary; subtle atmospheric light and controlled gradients are now permitted, never animated/constant glow. |
| §1 one accent, status colors independent | **Retained** | Brand still one accent; semantic colors remain independent. But brand accent is not used for every interaction. |
| §1 readable first, min 12px, 4.5:1 | **Retained** | Non-negotiable. Contrast is tested. |
| §1 motion is information | **Retained** | No decorative animation; reduced-motion honored. |
| §1 no gradients anywhere | **Superseded** | V2 allows controlled spectral gradients and ambient illumination (static, low-noise). |
| §2.1 neutral-only surfaces, no tint | **Superseded** | Phantom Purple uses a deliberately violet-undertoned surface ramp (Void → Obscura → Phantom → Elevated), plus lilac light surfaces. |
| §2.6 mono uppercase "instrument labels" as identity | **Superseded** | Mono is reserved for IPs, ports, commands, IDs, logs, telemetry and code. Headings/labels use sentence-case sans. |
| §2.6 dot-grid canvas + target brackets | **Evolved** | Keep a faint measurement field / canvas texture; replace boxy brackets with a "spectral filament" active-edge signature and orbital arcs in Home. |
| §2.2 `--accent` = `#8B5CF6`, fixed status values | **Superseded** | New Phantom brand palette + new semantic palette (see §2). |
| §2.3 type scale (15px body, 12px floor) | **Retained & extended** | Add display hierarchy (38–40px hero) while keeping body readable. |
| §2.4 space/radius (10px tiles, 36px controls) | **Retained** | Radii stay disciplined: 6/8/10/12, never pill-shaped controls. |
| §4.1 scroll contract (single owner, 120px threshold) | **Retained** | Behavior untouched. |
| §4.2 live markdown | **Retained** | Behavior untouched. |
| §4.4 role-marker message anatomy, no bubbles | **Evolved** | Still no bubbles; role becomes an editorial gutter marker and author line. |
| §4.5 quiet tool row until expanded | **Evolved** | Becomes Inline Execution Trace: even quieter collapsed state, single inset output well expanded. |
| §5 settings anatomy | **Retained** | Layout retained; palette/typography inherited through the Phantom layer. |
| §7 delete `compositor.css`/`premium.css` | **Superseded by phased plan** | Cannot prove migration for all 24k lines yet; see `CSS_CONSOLIDATION.md`. |
| "no raw hex outside tokens.css" | **Retained as target** | Enforced for the new `phantom.css` layer; legacy files are on a burn-down schedule. |

---

## 2. Identity — Phantom Purple

### 2.1 Mood

Futuristic, atmospheric, sophisticated, calm, precise, modern, approachable,
distinctive. Think a quiet laboratory at night: dim violet ambient light,
spectral interference only where it carries meaning (active target, primary
action, focused tile, live trace), crisp instrument typography, and generous
negative space. **Not** neon cyberpunk, not glassmorphism, not Material, not
SaaS cards.

### 2.2 Color tokens

Dark theme name: **Phantom Void**. Light theme name: **Moonlit Lilac**.
All values below are validated by `frontend/src/test/DesignTokens.test.ts`
for ≥ 4.5:1 text contrast across every surface pair.

#### Dark — Phantom Void

| Role | Token | Value |
|---|---|---|
| Application canvas | `--bg-app`, `--bg-compositor` | `#0B0814` Phantom Void |
| Sidebar / contextual chrome | `--bg-sidebar` | `#100C1A` |
| Main workspace surface | `--bg-surface` | `#151020` Obscura |
| Raised / hover surface | `--bg-raised` | `#211831` Phantom Surface |
| Elevated surface (popovers, menus) | `--bg-surface-3` | `#302341` |
| Inset / code & output well | `--bg-inset` | `#0D0917` |
| Primary text | `--text-primary` | `#F4EFFF` |
| Secondary text | `--text-secondary` | `#D2C6EA` |
| Muted text | `--text-muted` | `#A99EC4` |
| Brand accent (focus, primary) | `--accent` | `#9270F5` Spectral Purple |
| Accent hover | `--accent-hover` | `#B69AFF` Phantom Lavender |
| Accent foreground | `--accent-fg` | `#120B20` |
| Brand lavender / mist | `--violet-300` / `--violet-400` | `#C9B8FF` / `#B69AFF` |
| Deep iris | `--violet-500` | `#7047C6` |
| Success mint | `--ok` | `#75DAB5` |
| Warning amber | `--warn` | `#F2C27F` |
| Error coral | `--error` | `#F1849F` |
| Information ice | `--info` | `#84D9EC` |

#### Light — Moonlit Lilac

| Role | Token | Value |
|---|---|---|
| Application canvas | `--bg-app` | `#EFEAF8` |
| Compositor canvas | `--bg-compositor` | `#EAE3F6` |
| Sidebar | `--bg-sidebar` | `#F5F1FC` |
| Main workspace surface | `--bg-surface` | `#FBF9FF` |
| Raised | `--bg-raised` | `#F1EBFB` |
| Elevated | `--bg-surface-3` | `#E8DFF6` |
| Inset / output well | `--bg-inset` | `#E6DDF4` |
| Primary text | `--text-primary` | `#1B1230` |
| Secondary text | `--text-secondary` | `#3C3059` |
| Muted text | `--text-muted` | `#584C74` |
| Accent | `--accent` | `#7047C6` Deep Iris |
| Accent hover | `--accent-hover` | `#5C36A8` |
| Accent foreground | `--accent-fg` | `#FFFFFF` |
| Brand text tokens | `--violet-300` / `--violet-400` | `#5C36A8` / `#4C2B8F` |
| Success | `--ok` | `#176B55` |
| Warning | `--warn` | `#7C4F12` |
| Error | `--error` | `#A12645` |
| Information | `--info` | `#1E6377` |

Status tokens are **never** used as decoration. Success = completed/healthy,
warning = approval/pause/needs attention, error = failed/blocked/critical,
info = running/informational technical signal.

### 2.3 Atmosphere and signature motifs

Atmosphere is static and functional, built from tokens:

1. **Spectral ambient wash** — one very low-alpha radial glow at the top of
   the compositor canvas (`--atmosphere-primary`, `--atmosphere-secondary`),
   enough to make the workspace feel lit from within. No animation; removed
   under forced-colors/high contrast or reduced transparency concerns.
2. **Spectral filament** — a 1px→2px hairline gradient edge used only for the
   active navigation destination, focused tile edge, and live execution
   trace thread. It is the app's recognizable gesture and survives accent
   removal as a directional line (gradient from `--filament-strong` to
   transparent).
3. **Orbital precision arcs** — Home hero carries two hairline concentric
   arcs (CSS borders, no image), like an instrument dial / radar sweep frozen
   in place. Decorative only, `aria-hidden`.
4. **Measurement field** — faint dot grid on canvas gaps retained at lower
   contrast than the old versions, reads as lab paper rather than texture.
5. **Trace thread** — chat execution steps are connected by a thin vertical
   thread with a state-colored node per call. Collapsed rows are flat on the
   conversation surface; the thread communicates sequence without boxes.

Removing brand colors still leaves the identity legible: orbital arcs,
filament active edges, trace thread, display typography, and the layered
violet-ink surface depth.

### 2.4 Typography

| Face | Role |
|---|---|
| **Space Grotesk** | Display: Home hero, workspace/page titles, drawer/modal titles, major section headings. Used with sentence case and tight tracking. |
| **Inter** | Interface + prose: body copy, buttons, labels, navigation, metadata. |
| **JetBrains Mono** | Technical values only: IPs, ports, commands, IDs, logs, code, timings, counters. Lowercase/technical, never as the default heading/label face. |

Scale (all scaled by `--font-scale`):

| Token | Size / line-height | Use |
|---|---|---|
| `--text-display` | 38px / 1.08, 600 | Home hero title |
| `--text-display-sm` | 28px / 1.15, 600 | Workspace hero titles |
| `--text-title` | 21px / 1.25, 600 | Page/section titles |
| `--text-h3` | 16.5px / 1.35, 600 | Section titles |
| `--text-body` | 15px / 1.65 | Prose and primary interface copy |
| `--text-sm` | 13.5px / 1.5 | Secondary UI and descriptions |
| `--text-meta` | 12px / 1.4 | Metadata, timestamps (floor, never smaller) |
| `--text-code` | 13px / 1.6 | Code, commands, logs |

Rules:
- No monospace uppercase headings or section labels. Section labels use
  Inter 12–13px, weight 600, slight tracking, sentence case (or small-caps
  only when needed, never monospace).
- Metadata can be mono when it is a machine value (ID, address, duration),
  but rendered in normal case and readable size.
- Avoid a single accent color on one headline word; hierarchy is carried by
  scale, weight, and spacing.
- Measure: chat prose max ~760px; Home main column max ~1040px.

### 2.5 Shape, elevation, motion

- Radius: `--radius-sm 6`, `--radius-md 8`, `--radius-lg 10`,
  `--radius-xl 12`. Controls are rounded rectangles, **not** pills. Pills
  are reserved for status/metadata chips and counts, and kept sparing.
- Elevation: canvas → workspace → contextual surface → inset. Shadows only
  on floating layers (drawers, modals, palette, popover). Workspace tiles use
  hairline borders, no drop shadow.
- Motion: 120–180ms; transform/opacity/color only. One orchestrated reveal
  max per surface (e.g., Home hero fade/rise on first mount), none on every
  list row. `prefers-reduced-motion` zeroes durations globally (existing
  base.css override remains).
- Focus: 2px accent ring + 2px offset, never removed; focused tile uses a
  filament edge + thin outer ring (no bloom).

### 2.6 Controls language

- **Buttons:** three levels — primary (accent fill with dark/light accent-fg),
  secondary (hairline border, transparent), ghost (hover tint only). 36px
  default / 30px compact; 4× pressed translate 1px; consistent focus ring.
- **Inputs:** recessed inset surface, hairline border, accent focus ring,
  13.5–15px type, 36px height. Search fields share the same language.
- **Tabs:** text + underline filament on active; no boxed tab cards.
- **Selectors:** compact bordered fields; monospace only when the value is
  technical.
- **Status indicators:** dot + text label, colored by semantic token; no
  colored background box by default. Chips only for counts / gate severity.
- **Tool rows:** see Anti-Nested Surfaces + Chat benchmark.
- **Approvals:** single warning-railed band, high-contrast Allow primary +
  Deny danger; strongest weight on the surface.
- **Drawers/modals:** one elevated surface, solid on dark (restrained
  translucency only on scrim or a single elevated surface), clear close/Esc.
- **Context menus/popovers:** raised surface, hairline border, float shadow,
  one level deep.

### 2.7 Accessibility and responsive

- All text ≥ 12px, contrast ≥ 4.5:1 verified by token test; status is never
  color-only (labels/dots/icons).
- Responsive: Navigation rail stays 52px; at ≤ 1100px sidebar auto-collapses
  to overlay (existing App behavior); at ≤ 860px split tiles stack vertically
  (existing). New grids collapse to single column at ≤ 760px. Home target
  row wraps; tool row meta wraps below title at narrow widths; Runs detail
  stacks under list at narrow widths.
- Touch/hit targets ≥ 32px visual with padded hit area; keyboard paths
  preserved.
- Forced-colors: atmosphere/orbs hidden (`@media (forced-colors: active)`).

---

## 3. Benchmark specifications

### A. Home / Command Center

**Purpose:** first impression + starting actions. Must feel like a lab
workstation's command deck.

Layout (desktop, max 1040px, left-aligned editorial flow):

```
[ rail | sidebar ]  ┌─────────────────────────────────────────────────┐
                    │  ◈ Agent1337   tactical lab workstation          │
                    │  New Mission                                     │
                    │  Subtitle ··························  posture →  │
                    │  ──────────────────────────────────────────────  │
                    │  [ Setup / Continue work flow — flat rows ]      │
                    │  ──────────────────────────────────────────────  │
                    │  Assessment Target                               │
                    │  [ 127.0.0.1/32                 ] [ Use prompt ] │
                    │  ──────────────────────────────────────────────  │
                    │  Workflows                                       │
                    │  Host Discovery        Port Scan                 │
                    │  ───────────────       ───────────────           │
                    │  Subdomain Enumeration Template Scan             │
                    │  ···· variants ····                              │
                    └─────────────────────────────────────────────────┘
```

Requirements:
- Clear Agent1337 identity (logo mark, display title, signature orbital arcs
  in the hero background).
- Hero: badge text retained, `New Mission` display title, subtitle, runtime
  posture as a single inline status row (provider, scope, running/audit).
- Guided starting actions: setup status as flat editorial rows (status dot +
  title + explanation + action), no card border/background. Retain real
  backend status only, no fake metrics.
- Assessment Target input: a single large command-line-like field with label
  above, primary `Use prompt` action.
- Workflows: 2×2 flat rows separated by hairlines (no card tiles), each with
  icon, small category tag (sentence case, not mono uppercase), title,
  description, and a `Variants` disclosure with preset buttons.
- Continue work: recent projects and chats as two hairline-separated lists;
  active/completed tasks as inline rows; no boxed KPIs.
- Remove redundant nested cards; keep all copy/roles/actions that tests and
  users rely on.
- States: first-run setup vs returning work (existing logic preserved);
  empty lists show actionable copy.

Acceptance: no more than one bordered container visible in the main flow
(the input field); setup/recent/workflow sections are separated by hairline
and space; dark/light both harmonious; all existing Home tests pass.

### B. Chat / Inline Execution Trace

**Purpose:** the critical benchmark demonstrating anti-nested philosophy.

Layout:

```
assistant head (role mark · Agent1337 · time)
  │  prose (markdown, 760px measure)
  │
  ●  port_scan  10.0.0.0/24 --ports 80,443     running  01:12  ⌄
  │     └─ progress hairline
  │
  ●  dns_enum   --domain example.test          completed  2.4s  Task ↗ ⌄
  │
  ✓  tls_inspect --host example.test           completed  1.1s  Task ↗ ⌄
  │
  └─ prose continues…
```

Collapsed tool row:
- Trace thread (1px vertical line) + state node (running = pulsing info dot,
  done = mint dot, error = coral dot, gate = amber ring).
- Tool name (Inter 13.5px 600, sentence case display name), concise
  invocation preview in mono 12.5px muted.
- State label (`running`/`completed`/`Needs approval`) + elapsed/duration
  (mono), task link when background task, expand chevron.
- No background, no border, 44px minimum row height; hover shows subtle
  surface tint.

Expanded:
- One inset technical well (single surface) containing:
  - Invocation: command/args line (copy + JSON toggle).
  - Compact inline metrics: status · duration · progress · counters as
    label/value pairs on a single hairline row (no metric cards).
  - Output: single bounded log well (mono, internal scroll, last-N).
  - Actions row: Task details, Copy info; error callout integrated at top
    of well (not a second card).
- Gate state: single warning-tinted band with left amber rail, reason and
  subject, inline Allow/Deny buttons and consequence copy. It must visually
  dominate every other row on the surface.

Also restyle:
- Turn activity strip: inline hairline header with live dot, sans status
  text, tool count, timer — not a mono pill.
- Messages: no bubbles; role marker gutter line, assistant header subtle,
  user message marked by a slim lavender rail/quiet lifted surface so it is
  distinct without a chat-app bubble.
- Composer: one elevated console surface with a thin filament top edge on
  focus; controls uniform 32–36px; hints quiet.

Preserve: all behavior already in `ZCodeToolRow`, `LiveTurn`, `MessageView`,
`ChatArea`, `Composer`. No change to gate semantics, log bounds, retry.

### C. Operations / Runs

**Purpose:** execution monitoring that reads as a timeline/system, not a
card dashboard.

Layout (desktop split):

```
Operations
Runs & runtime activity
[ Runs ]  Tasks   Agents   Approvals
──────────────────────────────────────────────────────────────
┌ Runs list (320–380px) ┐ │ Selected run detail
│ search · filters      │ │  ● Completed   user_message   run_01…
│ ───────────────────── │ │  title / context / actions
│ ● Completed  run_01…  │ │  ── metadata inline row ──────────
│   Acme · Alpha recon  │ │  Created Sep 12 · Duration 14s        │
│ ───────────────────── │ │  ── Tasks ── flat rows ────────────
│ ● Executing  run_02…  │ │  port_scan  completed   → Open task
│ ───────────────────── │ │  ── Agents ── connected nodes ─────
│ …                     │ │  ├─ orchestrator …                    │
└───────────────────────┘ │  ── Gates ── warning band ────────
                          │  ── Timeline ── vertical thread ──
```

- List: flat editorial rows, hairline dividers, selected row gets a 2px
  filament accent bar + subtle raised tint (no card border). Live rows show
  a pulsing node; metadata inline.
- Detail: header with status line, display title (run id), context and
  action links; metadata as inline definition rows separated by hairline;
  tasks/agents as flat rows; gates inside a warning band; timeline as
  vertical thread with dots and monospace timestamps; continuation chips as
  text links/rows rather than cards.
- Preserve all filters, selection, loading/empty/error states, links, and
  buttons.

---

## 4. Acceptance criteria

1. Existing behavior and tests preserved; no backend/gateway/scope changes.
2. Token contrast test passes both themes; no font sizes below 12px.
3. `phantom.css` contains no raw color literals; legacy sheets on documented
   burn-down plan.
4. Visible bordered containers on Home/Chat/Operations substantially reduced
   relative to baseline screenshots; no card-inside-card patterns on the
   benchmark surfaces.
5. Native Wails build launches and screenshots captured for: Home dark,
   Home light, Chat with several tool calls, expanded tool invocation/output,
   multi-agent execution, Operations Runs, narrow compositor.
6. Keyboard navigation, approvals, drawer/modal behavior unchanged.

---

## Stage E final state

Phantom Purple is now the authoritative migrated design layer. Stage E did not
change the visual identity; it consolidated ownership and verified consistency:

- `app/phantom.css` is an ordered CSS entry point importing 11 component-owned
  modules (`phantom/01-shell` … `phantom/11-workbench`) in deterministic order.
- `tokens.css` remains the only palette/type/spacing/elevation/motion authority.
  Phantom modules contain zero raw color literals; contrast and font-scale
  guards remain green.
- Migrated surfaces: shell/compositor, Home, Chat + trace + agent graph,
  Operations, Right Panel, Task Detail Drawer, overlays, Project/Assets/
  Findings/Evidence/Reports, Library (Tools/Playbooks/Integrations), and
  Workbench (Files/Output/Artifacts/Terminal deferral).
- Accessibility, responsive (1908/1440/900/760/520), and anti-nested-surface
  acceptance results are recorded in `DESIGN/history/visual/STAGE_E_FINAL_ACCEPTANCE.md`.
- Legacy `shell.css`/`compositor.css`/`premium.css` remain as documented
  compatibility/structural layers where unmigrated consumers or legacy
  `!important` conflicts still require them; dead rules and duplicated
  selection styling were retired with evidence.
