# UI — visual language, interaction spec, and the path there

> **Historical record.** This document records a completed stage of the Phantom Purple visual migration. The exhaustive native capture sets it references were retired during F.5 documentation consolidation; only the curated synthetic showcase in `docs/screenshots/showcase/` is retained. Keep this for engineering context; it is not an active implementation instruction.

> Rewrite v2 — supersedes the "Hyprland glass" direction. The compositor
> identity (tiles, focus, keyboard-first) is kept; the surface language is
> replaced: **solid colors, one accent, generous space, larger type**.
>
> ```
> Hallmark · pre-emit critique of this document: P4 H5 E4 S4 R5 V4
> ```
>
> Genre: modern-minimal (dev tool). Motion stance: motion-cut, subtle.
> Every rule below is grounded in a diagnosed defect — §0 lists them with
> the code locations that caused each complaint.

---

## 0. Diagnosis — what real users hit, and what caused it

A first-run operator (bug bounty on Bugcrowd) reviewed the app and reported:
*"UI-nya klasik, bikin pusing, terlalu banyak text dengan jarak sangat
dekat; pengaturan tidak jelas untuk apa; autoscroll nyangkut ke bawah
mulu selagi model thinking; layout terlalu rame; tiling window tidak
mulus; tool call UI aneh dan kuno; markdown tidak langsung dirender;
tabel harusnya scrollable sendiri, bukan container chat-nya; halaman
setting kuno semua."*

Seven root causes, each verified in code:

| # | Complaint | Root cause | Location |
|---|---|---|---|
| 1 | Chat forcibly stuck to bottom while streaming | **Two competing scroll controllers** with different pin thresholds (80px vs 24px) — both write `scrollTop` on every stream fragment, so the user is yanked down whenever one controller thinks it is "pinned" | `ChatArea.tsx:54-110` (80px) vs `chat/LiveTurn.tsx:28-34` (24px) |
| 2 | Raw markdown visible during streaming, then snaps to rendered | Live text renders `seg.text` as a plain div; markdown only renders after `chat:done` via `MarkdownBody` | `chat/LiveTurn.tsx:98-100` vs `MessageView.tsx:216-217` |
| 3 | Wide tables scroll the whole chat container | No `table` override in the markdown pipeline — GFM tables render bare into the message body | `components/MarkdownBody.tsx` (no `table` mapper) |
| 4 | "Klasik, kuno, rame" — everything looks old and busy | **Three generations of CSS stacked**: `tokens.css` ("Obsidian Glass") + `shell.css` 5.4k lines + `compositor.css` 3.9k lines + `premium.css` 7k lines of overrides = 16.6k lines, inconsistent radii/borders/shadows across generations | `frontend/src/design/`, `frontend/src/app/` |
| 5 | Text too dense, eyes tire | Type scale bottoms out at **10.5px**, body metadata mostly 12–13px, no enforced line-height scale, dense label-heavy rows | `design/tokens.css` (`--text-2xs: 10.5px`), settings rows |
| 6 | Settings unclear "untuk apa" | Sections are stacked feature cards with title-only descriptions; no helper text, no grouping by intent, no section intros; buttons/switches of varying sizes | `components/SettingsPage.tsx` (1.4k lines, one file) |
| 7 | Tiling/sidenav transitions not smooth | Sidebar collapse animates `width` (layout property — the one thing WebKitGTK stutters on, which UI.md itself warns against) | `app/shell.css` sidebar rules |

Also: the "compositor" goal drifted into **glassmorphism + glow + violet
blooms** — effects that read as "AI-generated 2024 dark theme", not as a
precision tool. Premium feel must come from spacing, type, and contrast —
not from surfaces that glow.

---

## 1. Principles

1. **Calm surfaces, sharp focus.** Solid colors only. A surface never
   glows, gradients, or blurs; the *only* emphasis device is the focus
   border and semantic status color. If a screen needs emphasis to be
   understood, its hierarchy is wrong — fix hierarchy, not paint.
2. **One accent.** Violet stays as brand/focus/primary-action — used in
   exactly three places (focus ring, primary button, active nav marker).
   Emerald/amber/rose are *status*, never decoration. Everything else is
   neutral.
3. **Readable first.** Body 15px/1.65. Nothing below 12px. Contrast
   ≥ 4.5:1 for all text including metadata. Comfortable measure (≈ 70ch).
   Space is a feature: when in doubt, add padding, not labels.
4. **Motion is information.** An animation exists only if it tells the
   user where something came from or where it went (panel slide, status
   change). Transform/opacity only, 120–180ms. Nothing else moves.
5. **Progressive disclosure.** The default view shows one screen worth of
   signal. Details (logs, params, JSON, settings descriptions) live one
   deliberate click away — never stacked into the first glance.

The compositor identity is **kept but simplified**: tiles with gaps, a
single focused-tile border, a status bar, keyboard-first. What dies: glass
blur on every surface, gradient blooms, per-tile shadows, dimming opacity
games, and the "3-state adaptive workspace" choreography that made the
shell feel busy (the Side Tile keeps its tabs; the shell stops
re-arranging itself).

---

## 2. Token system — "Obsidian Solid"

One file (`design/tokens.css`) owns every value. The rewrite deletes the
glass/glow/bloom tokens and the 10.5px step. All colors OKLCH-authored,
shipped as solid hex/oklch — **no gradients anywhere in the palette**.

### 2.1 Surfaces (solid, neutral, blue-leaning dark)

| Token | Dark | Light | Contrast role |
|---|---|---|---|
| `--bg-canvas` | `#0C0D10` | `#F4F4F2` | behind tiles (the "wallpaper") |
| `--bg-surface` | `#14161A` | `#FFFFFF` | tiles, chat, panels |
| `--bg-surface-2` | `#1A1D23` | `#FAFAF8` | raised rows, inputs, hover |
| `--bg-surface-3` | `#22262E` | `#F0F0EC` | active/hover row, code header |
| `--bg-inset` | `#0F1115` | `#ECECE8` | code blocks, log wells |

Neutral-only ramp — no blue tint in surfaces (blue-tinted darks are the
 loudest "AI dark theme" tell). Text and hairlines:

| Token | Dark | Light | Contrast |
|---|---|---|---|
| `--text-hi` | `#EDEEF0` | `#1A1C20` | 13.5:1 body/heading |
| `--text` | `#C9CCD2` | `#3A3E46` | 8.9:1 body secondary |
| `--text-mute` | `#9AA0AB` | `#5C6270` | 5.4:1 metadata (≥4.5 enforced) |
| `--border` | `rgba(255,255,255,.07)` | `rgba(20,22,26,.10)` | hairlines |
| `--border-strong` | `rgba(255,255,255,.14)` | `rgba(20,22,26,.18)` | inputs, dividers |

### 2.6 Identity — "Obsidian Violet" (what makes it ours)

Calm-solid risks reading generic. Four signature devices give the shell a
recognizable face **without** returning to glass/glow/bloom:

**a. Violet accent — the purple-team brand.** The accent stays violet
`#8B5CF6` (dark) / `#7C3AED` (light): this is a purple-teaming tool and
the color IS the name. One accent, three uses (focus ring, primary
action, active marker) — the rule from §1 is unchanged. Status colors
stay emerald/amber/rose/sky — distinct hues, so semantics never blur.

**b. Three-face type system.** Each face has one job:

| Face | Role | Where |
|---|---|---|
| **Space Grotesk** (bundled variable) | Display — chrome titles only | drawer names, settings card titles, sidebar title, dialog titles, empty state |
| **Inter Variable** | Body — all prose | chat, markdown, settings copy, inputs |
| **JetBrains Mono** | Instrument labels + code | section labels, tile titles, status bar, timestamps, logs, code |

Chat prose is never display-faced — Space Grotesk appears only where the
app "speaks" as a tool (titles/labels), which is what makes it identity
instead of decoration.

**c. Instrument labels.** Mono, uppercase, +6% tracking, 12px — used for
tile titles, section labels, and the status bar. This is the structural
signature: every surface carries small mono "engravings", like range
equipment labels. Cap: labels are metadata only; never for actions or
body copy.

**d. Dot-grid canvas + target brackets.** The compositor gap (the
"wallpaper") gets an ultra-subtle dot grid (1px dots, 22px pitch, 4.5%
alpha — pattern, not gradient) so the canvas reads as graph paper for
marking targets. The focused tile gets **target brackets**: two accent
corner brackets (top-left, bottom-right, 14px arms, 2px stroke) sitting
just outside the tile border — the compositor focus signal turned into
the app's namesake gesture. Transform-free, decorative-only.

**e. SaaS premium polish rules.** The difference between "plain" and
"premium" is state discipline, not more decoration:

1. **Every interactive surface has hover → focus → active states.** A
   control without a hover state reads unfinished.
2. **Depth = elevation, not tint.** Floating layers (composer, mission
   bar, toasts, palette, modals) get `--shadow-float` + solid surface;
   in-flow surfaces get hairlines only.
3. **The composer is the hero.** Focus-within turns its border accent;
   radius-xl; it is the most polished element on screen.
4. **Press feedback everywhere**: `:active` buttons translate 1px.
5. **First impression is a product surface**: the mission launcher is a
   composed hero (badge → display title → status → target bar → workflow
   tiles), never a bare "type here" input.

### 2.2 Accent + status (solid, no glow)

| Token | Value | Used only for |
|---|---|---|
| `--accent` | `#8B5CF6` | focus ring, primary button, active nav marker |
| `--accent-hover` | `#7C4EE8` | primary button hover |
| `--ok` | `#2BB673` | success, live task, approved |
| `--warn` | `#D9A13B` | approval gate, scope warning |
| `--danger` | `#E5484D` | critical finding, blocked, error |
| `--info` | `#58A6FF` | links, neutral-technical highlight |

Contrast floors: status text on its surface ≥ 4.5:1 (status colors are
used as text with tinted `bg` at ≤ 12% alpha, never as gradient chips).
**The `--glow`, `--bloom`, `--glass-highlight`, and gradient tokens from
v1 are deleted.** Overlay = solid `--bg-surface` + `--border` + shadow —
blur is reserved for at most one full-screen modal scrim at 40% black.

### 2.3 Typography

Inter Variable + JetBrains Mono stay (already bundled — keep, they read
neutral and technical). The scale loses `--text-2xs` and gains enforced
leading:

| Token | Size / line-height | Use |
|---|---|---|
| `--text-body` | 15px / 1.65 | chat body, settings copy — the default |
| `--text-sm` | 13px / 1.5 | secondary UI, labels |
| `--text-meta` | 12px / 1.4 | metadata, timestamps, badges — **floor: nothing smaller** |
| `--text-h3` | 16px / 1.4 / 600 | card and section titles |
| `--text-h2` | 19px / 1.3 / 600 | page titles |
| `--text-code` | 13px / 1.6 | code, logs, tool rows |
| `--text-chat` | 15px / 1.7 | markdown prose in chat (airier than UI chrome) |

Rules: headings are roman (never italic); emphasis via weight/color;
max two font weights in chrome (400/600); `--text-meta` only for
timestamps/counts/IDs, never for actions or descriptions.

### 2.4 Space, radius, elevation

```
--space-1..12: 4 / 8 / 12 / 16 / 24 / 32 / 40 / 48 / 64 / 80
```
- Chat measure: `max-width: 760px` (≈ 70ch at 15px); message vertical
  gap `--space-5` (24px); block gap inside a message `--space-3`.
- Tiles: radius 10px (was 14–18px — large radii read "consumer card");
  gap 8px; **1px border only, zero shadows** on tiles; shadow reserved
  for overlays/modals/drawers.
- Inputs, buttons, rows: height 36px (comfort) — compact 30px variant
  exists for the status bar only.
- Hit target floor: 32px visual + padded hit area to 40px.

---

## 3. Layout — the shell, simplified

```
┌────┬───────────────────────────────┬───────────────────────┐
│rail│  CONVERSATION (chat + composer)│  CONTEXT (tabs)       │
│ 48 │                                │  scope · tasks ·      │
│    │                                │  findings · sessions  │
└────┴───────────────────────────────┴───────────────────────┘
│ status bar: mode · project · approvals · tasks · gateway     │
```

Kept from v1: rail, tile grid, status bar, keyboard model (`Ctrl+P`
palette, `Ctrl+G` approvals, font scale). Changed:

- **The shell has two panes, not a choreographed tile theater.** The
  Context pane is a fixed 380–440px column (resizable) with tabs; it does
  not swap content per "workspace state" — it always shows scope, tasks,
  findings, sessions, and the operator picks. Predictable beats adaptive.
- **Sidebar collapse animates `transform`, never `width`.** The rail is
  always laid out at its final width; the wide panel slides
  (`translateX(-100%)` + opacity, 160ms) over/under it. No layout
  animation → smooth on WebKitGTK (fixes diagnosis #7).
- **Pane resize** stays `react-resizable-panels`; gutter is 6px, hover
  shows a 2px `--border-strong` line; no animation on drag.
- **Scroll ownership is a contract, not a component detail** (see §4.1).

---

## 4. Conversation — the surface users live in

### 4.1 The scroll contract (fixes diagnosis #1)

One owner, one algorithm, one threshold:

- `ChatArea` is the **only** component allowed to write scroll position.
  `LiveTurn` reports stream growth through the existing `onActivity`
  callback and **never touches `scrollTop`** (delete `LiveTurn.tsx:28`).
- Pinning: pinned when within **120px** of bottom; user scroll up of any
  distance unpins immediately (`wheel`/`touchmove` with deltaY < 0 counts
  even inside the threshold — this kills the "yanked back" race).
- While pinned, follow stream with `requestAnimationFrame`-batched
  `scrollTop = scrollHeight` (max once per frame, no smooth behavior
  during streaming — smooth scroll during rapid fragments looks broken).
- Unpinned: a "↓ N new" pill appears fixed above the composer; clicking
  it (or pressing `End`) pins again. The pill is the *only* new-message
  affordance; no passive-aggressive auto-jumps.
- Conversation switch jumps to bottom instantly (no animation).

### 4.2 Markdown renders live (fixes diagnosis #2)

- Streamed text renders through the **same** `MarkdownBody` pipeline as
  final messages, re-parsed on a 150ms trailing throttle. react-markdown
  on a ≤ 4KB fragment is sub-millisecond; throttle exists to bound GC
  pressure, not correctness.
- "Thinking" blocks: collapsible by default (header + last line visible),
  expand shows the **full** thought — the tail-crop (`LIVE_THOUGHT_TAIL`)
  is deleted; cropping mid-sentence reads as a glitch.
- Incomplete markdown during stream is fine (a lone `**` shows as `**`
  for 150ms) — never fake-render partial syntax.

### 4.3 Markdown content rules (fixes diagnosis #3)

| Element | Rule |
|---|---|
| **Tables** | wrapped in `.md-table-scroll { overflow-x: auto; max-width: 100% }`; the **table scrolls horizontally, the chat never does**; header row sticky top within the wrapper; row height ≥ 36px; zebra off — hairline row borders |
| **Code blocks** | `--bg-inset` solid block, radius 8px, internal scroll (`max-height: 480px; overflow: auto`), copy button top-right, language label left — one hairline header, no fake window chrome |
| **Inline code** | `--bg-surface-2` chip, mono 13px, no border |
| **Lists** | spacing 6px between items; nested lists indent 20px |
| **Blockquote** | 2px `--border-strong` left rail + `--text-mute` |
| **Links** | `--info`, underline on hover only, `:focus-visible` ring |
| **Images** | max-width 100%, radius 8px, hairline border |

### 4.4 Message anatomy

```
┌ author row: role marker · name · time ─ 12px meta, 8px gap ┐
│ body: 15px/1.7 markdown, max 760px                         │
└ hover actions (copy) right-aligned, appear on hover only   ┘
```
- Role marker: 2px left border on the message block (accent for user,
  neutral for assistant) — replaces avatar bubbles entirely; bubbles are
  the #1 "chat app" tell this app must not have.
- Streaming cursor: 2px `--accent` block caret on the last line only.
- No typing indicators, no animated dots.

### 4.5 Tool calls (fixes "aneh dan kuno")

A tool call is **one quiet row until asked to be more**:

```
▸ browser_snapshot            ● 240ms      12px mono row
```
- Row: chevron · tool name (mono 13px) · one-line arg summary
  (`--text-mute`) · status dot (ok/warn/danger) · duration. Height 36px.
- Expanded (click): args as label/value pairs (`--bg-surface-2` rows),
  then result — bounded text, tables/code per §4.3, artifacts as file
  chips. Expanded body sits in a solid inset well, not a nested window.
- No terminal-green, no chrome dots, no "console cosplay". The row is
  calm; the drawer carries the depth.
- Approval-required calls keep the strongest visual weight in the app:
  2px `--warn` left border + inline Approve/Deny buttons — unchanged
  from v1, still correct.

### 4.6 Composer

One input, one row of context chips above it (model · mode · project —
each opens a menu), send button. Placeholder text states the one action
("Describe the target or ask the agent…"). Height grows to 8 lines then
scrolls internally. No rich toolbar.

---

## 5. Settings (fixes diagnosis #6)

One column, `max-width: 720px`, left nav for sections. Every setting
follows the same anatomy:

```
┌ Setting name (15px/600)                                    ┐
│ One-sentence explanation of what it does and when to use   │
│ it. (13px, --text-mute, ≤ 2 lines)                         │
│                                             [control] →    │
└ 16px vertical padding per row, hairline between rows       ┘
```

- Sections group by **intent**: Appearance · Agent behavior · Providers ·
  Integrations (MCP, Browser sessions) · Privacy & audit · Desktop. The
  section title states the goal ("Make the agent ask before it acts"),
  not the feature name.
- Controls are uniform: one switch style, one select style, one button
  row style; all 36px tall; destructive actions right-aligned in
  `--danger` text buttons with confirm.
- The nav (left) shows the six sections; active state = accent left
  marker; the page scrolls to the section (scroll-margin-top set).
- Platform sessions (browser picker, login buttons) keeps its current
  structure — it already follows this anatomy.

---

### 5.1 Vibe — "measured work" (the ZCode lesson)

The reference vibe: *simple, fast, atmospheric* — the transcript is the
product, and work-in-progress is **measured, never a bare spinner**.
Concretely:

- **Turn activity strip** (`zcode-turn-strip`): a mono pill at the top of
  the live turn — `● WORKING · 3 tools · 02:14` (accent dot pulse, tool
  count, elapsed clock). Data lives in `turnStartedAt`/`turnTools` on the
  chat store; no backend event needed.
- **Keyboard hints stay visible**: the composer hint row lists ⌘P / ⌘G /
  ⌘N — the harness invites keyboard use instead of hiding it in a
  shortcuts modal.
- **The transcript carries evidence inline** (tool rows expand to args +
  results + artifacts) — ZCode shows diffs and terminal output in the
  transcript; Agent1337 shows the same via tool foldouts. Do not move
  evidence out of the transcript into separate screens.

---

## 6. Motion spec

| Interaction | Spec |
|---|---|
| Sidebar collapse | `translateX` + opacity, 160ms, `--ease` |
| Drawer/modal | fade + 8px rise, 140ms; scrim fade 120ms |
| Tool row expand | height via grid-template-rows trick (`0fr→1fr`) — animates layout-free in practice; fallback: no animation, instant |
| Status dot change | color crossfade 120ms |
| New message enter | opacity 120ms, no rise |
| Tab switch | content instant; underline moves 120ms |
| Reduced motion | everything → opacity 100ms or none; scroll follow becomes instant |

Hard rules: never animate `width/height/top/left`; never animate the
focus ring; nothing loops (except a 1s status-dot pulse while a task
runs, removed under reduced-motion).

---

## 7. CSS consolidation (the "klasik/kuno" fix)

Three generations of styling is the root cause of the inconsistent look.
Consolidation is part of this design, not cleanup:

1. **`design/tokens.css`** — rewritten per §2 (single source of truth).
2. **`design/base.css`** — reset, typography, focus ring, scrollbars.
3. Per-area files, **one rule per component, one generation**: `app/chat.css`,
   `app/context.css`, `app/settings.css`, `app/shell.css` (rail, status
   bar, modals), `app/markdown.css`.
4. `app/compositor.css` and `app/premium.css` are **deleted**; their
   surviving rules are folded into the area files. Target: ≤ 8k lines
   total (from 16.6k). Every selector must resolve to a token — grep gate:
   no raw hex in component files.

---

## 8. Implementation phases & acceptance criteria

**Phase A — Tokens & consolidation**: rewrite `tokens.css` per §2; fold
`premium.css`/`compositor.css` into area files; delete glow/glass tokens;
global type/leading/spacing lift. *Accept: no raw hex outside tokens.css;
min text size 12px; all text contrast ≥ 4.5:1 (axe or manual audit).*

**Phase B — Scroll & markdown correctness**: single scroll owner per
§4.1 (delete `LiveTurn` scrollTop writes, unify threshold, add
unpin-on-wheel + "↓ N" pill); live markdown per §4.2; table/code scroll
containers per §4.3. *Accept: scrolling up during a long stream never
snaps back; streamed text is markdown-rendered; a 30-column table scrolls
horizontally inside its own wrapper while the chat stays put.*

**Phase C — Conversation & tool rows**: message anatomy §4.4, tool rows
§4.5, composer §4.6. *Accept: tool list reads as quiet rows; approval
cards still dominate when pending.*

**Phase D — Settings rebuild**: §5 anatomy across all sections; section
nav; uniform controls. *Accept: every setting has a one-sentence "what
this does" line; all controls 36px; nav jumps work.*

**Phase E — Shell motion**: transform-based sidebar, overlay spec, status
bar polish. *Accept: sidebar collapse is tear-free in WebKitGTK
(frame-time p95 < 12ms); reduced-motion honored everywhere.*

Global acceptance:
1. [ ] New-operator test: from launch to running a first Bugcrowd scan
      without reading docs — settings self-explanatory.
2. [ ] Reading a 3k-word streamed answer never hijacks scroll position.
3. [ ] Every table/code block scrolls inside itself.
4. [ ] One accent; zero gradients/glass on working surfaces.
5. [ ] No CSS file contains raw hex outside `tokens.css`.
6. [ ] Reduced-motion: no motion except opacity fades.
