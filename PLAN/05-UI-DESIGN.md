# 05 — UI & Design System

> Draft v1.1 · 2026-10-01 · Updated 2026-10-02 · Visual direction: **Charcoal + Muted Teal, dark-first**

## 1. Design principles

Product character: a **quiet security workspace** — calm, precise, modern.
Not a hacker terminal, not a chart-heavy SOC dashboard.

1. **Chat is the primary control**; the task card is the primary visual object.
2. **Colour as function, not decoration.** One teal accent; status colours
   are only for status.
3. **Controlled information density** — elegance comes from hierarchy and
   consistent spacing, not ornament.
4. **Respect the data:** numbers, paths and IPs are always monospace and
   never wrapped aggressively.
5. **Accessibility from the start**, not bolted on.

## 2. Design tokens

> Initial values — to be calibrated with a contrast checker before final.

### 2.1 Colours — Dark theme (default)

```css
:root[data-theme="dark"] {
  /* surfaces */
  --bg-app:        #111315;   /* app background              */
  --bg-sidebar:    #0D0F10;   /* sidebar, slightly darker    */
  --bg-surface:    #191D21;   /* card / panel                */
  --bg-raised:     #22282E;   /* hover, input, table header  */
  --bg-inset:      #0F1113;   /* code, log shell             */

  /* lines */
  --border-subtle: #262C31;
  --border-strong: #303840;

  /* text */
  --text-primary:  #EDF1F5;
  --text-secondary:#A7B2BE;
  --text-muted:    #6B7684;

  /* accent — muted teal */
  --accent:        #54B8AD;
  --accent-hover:  #6BC9BF;
  --accent-fg:     #0B1512;   /* text on top of accent       */

  /* status */
  --ok:            #5DBB7B;
  --warn:          #D9A441;
  --error:         #D96A5F;
  --info:          #5FA8D3;

  /* status bg (10% tint for pills) */
  --ok-bg:     rgba(93,187,123,.12);
  --warn-bg:   rgba(217,164,65,.12);
  --error-bg:  rgba(217,106,95,.12);
}
```

### 2.2 Colours — Light theme

```css
:root[data-theme="light"] {
  --bg-app:        #F7F8F9;
  --bg-sidebar:    #EEF0F2;
  --bg-surface:    #FFFFFF;
  --bg-raised:     #F1F3F5;
  --bg-inset:      #F4F5F6;

  --border-subtle: #E3E7EA;
  --border-strong: #C9D1D7;

  --text-primary:  #1A2430;
  --text-secondary:#52616F;
  --text-muted:    #8A97A4;

  --accent:        #1F8A7D;
  --accent-hover:  #17756A;
  --accent-fg:     #FFFFFF;

  --ok:    #2E9E5B;
  --warn:  #B07C1F;
  --error: #C24A3F;
  --info:  #2D7CA8;
}
```

### 2.3 Typography

| Role | Font | Size |
|---|---|---|
| General UI | System sans (`Inter` if bundled) | 14–15 px |
| Monospace (IP, port, path, log) | `JetBrains Mono` / mono fallback | 12.5–13.5 px |
| Section heading | Sans, weight 600 | 12 px uppercase + tracking |
| Task title | Sans 600 | 15 px |

Scale: `12 / 13 / 14 / 15 / 17 / 20 / 24` — no odd sizes in between.

### 2.4 Spacing, radius, elevation

- Spacing base 4 px: `4 8 12 16 20 24 32 40 48`.
- Radius: `6` (input, pill) · `10` (card) · `14` (large panel).
- Shadow only for floating layers (dropdown, modal, drawer):
  `0 8px 24px rgba(0,0,0,.35)` — static panels use borders, not shadows.
- A 1 px `--border-subtle` border is the default separator.

### 2.5 Motion

- Durations: 120 ms (hover/press) · 200 ms (panel/tab) · 300 ms (drawer).
- Easing: `cubic-bezier(0.2, 0, 0, 1)`.
- `prefers-reduced-motion: reduce` → all transitions to 0 except opacity.
- **No** typing effects on logs, particles, or animated glow.

## 3. Layout shell

```text
┌─────────────────────────────────────────────────────────────────────────┐
│ ⬢ Agent1337                                    workspace ▾    ⚙  ◫ theme │
├──────────────┬──────────────────────────────────────────────────────────┤
│              │  Chat header: conversation title + provider status       │
│  SIDEBAR     ├──────────────────────────────────────────────────────────┤
│  (collapsible│                                                          │
│  )           │   CONVERSATION AREA (scroll)                            │
│              │                                                          │
│  + New chat  │   [user message block]                                  │
│  ──────────  │   [assistant block + task card]                         │
│  Recent      │                                                          │
│  Tasks ▾     │                                                          │
│  Results ▾   │                                                          │
│  ──────────  ├──────────────────────────────────────────────────────────┤
│  Provider:   │  Composer: [📎] [input autosize]            [Send ⏎]     │
│  status      │                                                          │
└──────────────┴──────────────────────────────────────────────────────────┘
```

- Sidebar 260 px, collapsible to a 56 px icon rail.
- **Task detail is not a permanent third column** — a right drawer
  (480–560 px) or a full page on "View details"; below 900 px width the
  drawer becomes a full-width sheet.
- The user can collapse/minimize a task card in chat without stopping the
  task (collapse, not cancel — icons and labels differ clearly).

## 4. Core components

### 4.1 Task Card (the most important component)

```text
┌─────────────────────────────────────────────────────────────┐
│ ⛭ Port Scan                       ✓ detected    ● Running   │
│ 38 hosts · top1000 · conc 64                                 │
│                                                              │
│ ▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓░░░░░░░░░░░░░░░░░  152 / 512                 │
│ 87 open      210 closed      3 errors                        │
│                                                              │
│ ▸ Recent activity                       [Details] [Cancel]   │
│   14:32:01  10.10.0.12   2 ports open                       │
│   14:32:02  10.10.0.18   timeout                            │
└─────────────────────────────────────────────────────────────┘
```

Required anatomy: **(1) tool name + status, (2) parameter summary, (3)
progress or counters, (4) last activity (3 lines), (5) actions.** A detection
badge (purple) appears when the task has been rated.

The status pill uses colour + icon + text (never colour alone).

### 4.2 Task Detail (drawer/page) — tabs: Overview · Results · Logs · Files · Detection

**Overview:** tool + version, full parameters, start time/duration,
counters, first error if any.

**Results:** virtualized table — columns follow the tool:

```text
Target         Port   State   Service   Banner
10.10.0.12     22     open    ssh       OpenSSH 8.9
10.10.0.12     443    open    https     nginx
10.10.0.18     —      error   —         connection timeout
```

Search box, state filter (open/closed/error), column sort, click a row →
detail flyout. Pagination from SQLite (50 rows/page).

**Logs:** virtualized — timestamp + level chip + msg, level filter,
auto-follow toggle ("⏸ pause scroll" ≠ "■ stop task"), a "N new lines"
indicator when not following, copy line, download `task.log`.

**Files:** artifact list — name, size, entry count, `[Open]` `[Show in
folder]`; PNG artifacts preview inline; `[Export HTML report]`.

**Detection:** purple rating (detected / not detected / unknown), detection
rule ID, note (`07-SECURITY.md` S12).

### 4.3 Chat components

- **Blocks, not inflated bubbles:** a small sender name (You/Assistant),
  full-width text. Bubbles only for short user messages.
- **Markdown rendering** for assistant messages (GFM): lists, code blocks,
  tables, blockquotes; user messages stay plain text.
- **Attachment chip:** file icon + name + line count. Click → preview flyout
  (max 200 lines, monospace).
- **Utility chip:** a small card for `read_input` etc — one line: icon,
  name, result summary ("targets.txt · 256 entries").
- **Param form mini:** appears when the AI asks for a numeric/choice
  parameter — input + Start; it can also be answered in plain chat text.
- **Result summary block:** after a task finishes — small counter card +
  artifact list + action buttons.
- **Status line thinking:** one line of icon + text ("Preparing scan…") —
  not long narration; multi-step work shows as a compact checklist (4.4).

### 4.4 Plan/step indicator (while chaining tools)

```text
Steps
  ✓ Read target list        done
  ⟳ Discover live hosts     running · 152/256
  · Check HTTP services     pending
```

Based on real tasks (not AI text): each line = a task ID; click = open detail.

### 4.5 Landing screen (empty state)

```text
                    What would you like to check?

  ┌────────────────┐ ┌────────────────┐ ┌────────────────┐
  │ 📡 Discover    │ │ 🔌 Check TCP   │ │ 🌐 Probe HTTP  │
  │ live hosts     │ │ ports          │ │ services       │
  └────────────────┘ └────────────────┘ └────────────────┘
  ┌────────────────┐ ┌────────────────┐
  │ 🔒 Inspect TLS │ │ 🧭 Enumerate   │
  │ certificates   │ │ subdomains     │
  └────────────────┘ └────────────────┘

  Recent tasks: Host Discovery · 2h ago · 38 live hosts

  [📎] Describe your task…                        [Send]
```

A quick action is a shortcut to an intent; afterwards the flow is the same
as chat (the agent still clarifies parameters). **Not a second scanner.**

### 4.6 Provider status

- Sidebar footer: compact provider/worker status (no scope — removed,
  `07-SECURITY.md` S9).
- Chat header: provider status dot (ok/warn/error) + model name; click →
  Settings. Tooltip: "Tools run locally. Chat, shell commands and tool
  summaries are sent to the configured AI service as needed."

### 4.7 Settings

Sections: **Provider** (base URL, model, API key, Test button),
**Defaults** (concurrency, timeout, workspace path), **Appearance** (theme,
font size), **Privacy** (what is sent to the provider — explanation +
export audit log button), **About** (version, tool versions from the registry).

### 4.8 Agent tree & risk gate (PLAN/11)

- **Agent tree view:** orchestrator → workers as an indented list with live
  status; each node opens its own task list and message thread.
- **Shell task card:** command, exit code, stdout/stderr tail, "Open
  terminal log", a risk badge (`high` in warning colour).
- **High-risk confirmation:** a modal — "This command is risky: `<cmd>` —
  run?" with deny/allow; the approver and time are recorded.

## 5. Frontend state management

| Store (zustand) | Contents |
|---|---|
| `chatStore` | Active messages, streaming buffer, turn status |
| `taskStore` | Task map by ID (from events + initial query), subscribed IDs |
| `agentStore` | Agent tree + mailbox view (PLAN/11) |
| `settingsStore` | Theme, provider meta, defaults |

- All Wails events flow through `lib/wails.ts` → dispatched to stores —
  components never subscribe to raw events.
- Safe re-render at high volume: task cards subscribe to narrow selectors
  (`task.counters.open`), not the whole task object.
- Small UI preferences persist via localStorage; business data always comes
  from Go.

## 6. Accessibility

- Contrast: primary text ≥ 7:1, secondary ≥ 4.5:1 (audited with axe).
- Focus ring 2 px `--accent` with offset — never removed.
- Status is always colour + icon + text (e.g. a `● Running` pill).
- Shortcuts: `Ctrl+N` new chat · `Ctrl+K` command palette (shipped:
  actions + recent conversations, `CommandPalette.tsx`) ·
  `Esc` close drawer · `Ctrl+Enter` send · `Ctrl+Shift+C` cancel focused task.
- Logs and tables: keyboard navigation, `aria-live=polite` for task status.
- Optional font size 90–110%.

## 7. UI performance

- Virtualization: logs (`@tanstack/react-virtual`), result table, task list.
- Text streaming: buffer `chat:delta` → flush per frame
  (`requestAnimationFrame`), not setState per token.
- DOM cap: at most 500 rendered log/result row nodes.
- Task card updates are selector-based; the progress bar uses a CSS transform.
- Dev mode: React StrictMode + event listener audit (EventsOff leak check).

## 8. Deliberately absent (MVP)

Dashboard charts, workflow node editor, plugin marketplace, a general
terminal, big agent avatars, long "thinking" animations, pause/resume
(backend not supported), multi-window.

## 9. Decisions

| # | Decision | Reason |
|---|---|---|
| U1 | Dark-first + a complete light theme | Security-tool preference + flexibility |
| U2 | Task detail = drawer, not a third column | Room for tables/logs; better responsive behaviour |
| U3 | Collapse ≠ Cancel | A common mistake; icon+label differ sharply |
| U4 | Quick action = intent, not a second scanner | One execution path (chat), no fork |
| U5 | Log & table virtualization is mandatory | Scan volume can be large |
| U6 | Optional mini param form in chat | Precise input without forcing a full form |
| U7 | High-risk confirmation is colour + text, never silent | Risk must be visible, not implied |
