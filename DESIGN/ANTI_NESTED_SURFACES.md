# Anti-Nested Surfaces — Less Boxes. More Flow.

This specification defines the surface taxonomy and the decision rules that
keep Agent1337 from becoming a stack of cards. It was authored for the Stage
A/B benchmark surfaces (Home, Chat, Operations) and now applies product-wide
across all migrated surfaces — shell/compositor, Home, Chat, Operations,
Project/Assets/Findings/Evidence/Reports, Library, Workbench, overlays, right
panel, task drawer, and legacy-aligned Settings — whenever a surface is
added or revised.

---

## 1. Why this rule exists

The baseline app gave every datum its own container: tile → panel → card →
row → chip. Each additional border/background competes for attention and
flattens hierarchy. The user must parse structure (boxes) before content
(text, evidence, state). Phantom Purple replaces container-first hierarchy
with **flow-first hierarchy**: one canvas, one workspace surface, one
contextual layer where genuinely needed, and one deliberate output inset for
technical content. Everything else is spacing, typography, alignment,
indentation, hairlines, and semantic color.

---

## 2. Surface taxonomy (four levels, no more)

| Level | Token(s) | Purpose | Allowed treatments |
|---|---|---|---|
| **0 — Canvas** | `--bg-app` / `--bg-compositor` | The "wallpaper" behind tiles/workspace, with static ambient light and measurement field. | Ambient gradients (tokens only), dot grid. No content containers. |
| **1 — Workspace surface** | `--bg-surface` | Main tile/workspace surface, sidebar, and primary content plane. | Hairline edge on tiles; flat background; no inner card fills. |
| **2 — Contextual / elevated surface** | `--bg-surface` / `--bg-surface-3`, `--shadow-float` | One layer for things that genuinely float or change interaction mode: sidebar drawer, composer, context panels, modals, drawer, popover, command palette, gate band. | Solid surface, hairline, float shadow only when floating. Never nest another level-2 surface inside a tile except a single contextual panel. |
| **3 — Intentional technical inset** | `--bg-inset` | Code blocks, log/output wells, expanded tool invocation/output, terminal-like bounded data. | Single inset well per expanded region; internal scroll; hairline; mono content. |

**Rule of thumb:** a screen should normally show level 0 + level 1. Level 2
appears only for a floating/contextual element. Level 3 appears only when
showing technical output the user intentionally opened or that must scroll
independently. Level 2 never contains another level-2 card; level 3 never
contains another bordered container.

---

## 3. Decision test before adding a container

Ask, in order:

1. **Does this element float above or temporarily replace the workspace?**
   Yes → level 2 (one surface). No → continue.
2. **Is this raw command/log/code output that needs its own scroll/reading
   surface?** Yes → level 3 (one inset well). No → continue.
3. **Is this a genuinely independent interaction boundary** (a modal form,
   an approval gate that blocks execution, a separate pane/drawer, an inline
   confirmation, a disclosure that contains its own controls)? Yes → one
   level-2 or level-1 boundary, with its own controls inside. No → **do not
   add a background or border**.
4. Otherwise use: vertical/horizontal spacing, typography weight/size,
   alignment, indentation, a hairline divider, a status dot + label, inline
   metadata, hover tint (on existing surface), or controlled disclosure.

### Justified boundaries in the current product

- Approval/gate prompt (blocks execution; must dominate).
- Expanded tool foldout content well (technical output).
- Modal/drawer/palette/popover/floating composer (floating interaction).
- Sidebar drawer and context pane (level-2 regions of the compositor).
- Code blocks, log streams, result table scroll wrappers (technical inset).

Everything else — setup steps, recent projects/chats, workflow choices,
agent nodes, task list rows, run list rows, run metadata, timeline entries,
task/agent inventory rows, metrics, status chips — must be **flat editorial
content**, not cards.

---

## 4. Patterns

### 4.1 Editorial rows
Use for lists (Home recent/setup/workflows, Tasks, Runs, Agents, results).
- Structure: optional icon/status node · title (600) · secondary line or
  inline metadata · trailing state/action.
- Separation: hairline `border-bottom: 1px solid var(--border-subtle)` or
  spacing; no per-row background/border/radius.
- Hover: subtle `--surface-hover` tint; focus-visible ring; selected rows may
  carry a 2px left filament and slightly raised tint.
- Expandable: chevron affordance; expanded content is indented under the
  row with a hairline/inset only when it is technical data.

### 4.2 Inline metadata
Metrics, counts, durations, IDs, and timestamps are inline text/definition
rows: label in muted sans, value in mono when machine data. Do not box each
metric. Use a single hairline row with separators (`border-inline-start` or
padding/gap) for grouped metrics.

### 4.3 Status indicators
Dot (6–8px) + text label. Color comes from semantic tokens; text is always
present. Reserve background tints/chips for:
- gate severity (`high risk`), counts, pending approvals;
- status inside dense technical tables where rows are compact.
Never render status as a colored box plus another status box in the same row.

### 4.4 Hairline separators
Use `1px solid var(--border-subtle)` (or `--hairline`) between sections/rows;
stronger `--border-strong` for inputs/active boundaries. Separators carry
structure instead of enclosing boxes.

### 4.5 Controlled expansion
Collapsed content shows one line of signal (status, name, target/command
summary, duration). Details open in place with a single disclosure affordance.
Do not duplicate the same info in a card header and a card body.

### 4.6 Connected graphs
Agent/task relationships use a thin shared thread/rail and state nodes rather
than cards in a column:
- Parent → child indentation and hairline connector.
- Node row flat on surface, with hover tint; expanded detail is flat
  hairline-separated content (or one technical inset for results).
- No fabricated hierarchy; only real `parentId`/parent links.

### 4.7 Approval prominence without nesting
A gate prompt is one band: warning-tinted surface + 2px warn left rail +
reason/subject + Allow/Deny actions + consequence line. Do not place it
inside another bordered card; it replaces the quiet tool row styling when
active.

### 4.8 Output wells
One inset surface (`--bg-inset`) with a hairline edge and mono 13px content.
Sections inside are separated by hairlines, not nested boxes. The output well
owns its own scroll (`overflow: auto`, bounded max-height). Tables/code
blocks scroll internally, never the conversation.

### 4.9 Empty / loading / error
Empty and loading states are plain text + one action, on the surface, with
no card wrapper. Errors use one inline alert band with action; within an
expanded tool well, the error is integrated at the top of the well.

---

## 5. Anti-patterns (do not ship)

- Card around a list item, list item around a row, row around a chip.
- A bordered invocation block inside a bordered tool row inside a bordered
  conversation panel.
- KPI grids / metric cards on Home or Operations.
- Boxed section wrappers (`background` + `border` + `radius`) for every
  section of a page.
- Nested shadows; shadow on in-flow workspace content.
- Three or more pill/badge types in one row (status + tag + count + chip).
- Monospace uppercase labels as the default section/heading treatment.
- Accent color on every icon, border, and hover state.
- Decorative glow/animation without state meaning.

---

## 6. Verification checklist

For each redesigned view:
1. Count visible bordered/backgrounded containers in a screenshot; compare
   with baseline. Benchmark target: only interactive/technical boundaries
   (input, gate band, expanded output well, floating panels).
2. Confirm every remaining container passes §3 decision test.
3. Tab from top to bottom: every action reachable, visible focus, no hidden
   content required to operate.
4. Check narrow width (≤ 760px) — flow collapses to one column without
   introducing horizontal scrolling or nested boxes.
5. Check both Phantom Void and Moonlit Lilac themes; no raw colors, contrast
   preserved.

---

## Stage E final acceptance

- All migrated surfaces (Home, Chat/trace/agents, Operations, Project tabs,
  Library, Workbench, overlays, Right Panel, Task Drawer) follow the
  canvas → workspace → contextual/elevated → single technical-inset taxonomy.
- Remaining insets are purposeful technical wells only: output/log/results,
  JSON manifest/schema, hex/image preview, diagnostics/tool lists.
- File/artifact/task/integration rows are flat editorial rows with hairlines
  and selection filaments; no nested cards or card grids were reintroduced.
- Stage E audit evidence and responsive/accessibility results live in
  `DESIGN/history/visual/STAGE_E_FINAL_ACCEPTANCE.md`; legacy structural CSS
  retained for legacy surfaces is documented in
  `DESIGN/history/visual/CSS_CONSOLIDATION.md`. The original exhaustive
  screenshot sets were retired during F.5; curated synthetic captures live in
  `docs/screenshots/showcase/`.
