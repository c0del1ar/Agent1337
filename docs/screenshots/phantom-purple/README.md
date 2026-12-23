# Phantom Purple — Stage A/B screenshots

Captured from the native Wails build of `feat/design/phantom-purple-foundation`
(`~/go/bin/wails build`, Linux WebKitGTK `webkit2_41`), using an isolated copy
of the existing profile (`/tmp/phantom-ws`, `AGENT1337_WORKSPACE=/tmp/phantom-ws`).
The only exception is an explicitly labeled fixture-based design preview
(see file 09).

| File | Surface | Notes |
|---|---|---|
| `01-home-dark.png` | Home / Command Center | Phantom Void theme, real profile data, sidebar open, 1908×1027 native window. |
| `02-home-light.png` | Home / Command Center | Moonlit Lilac theme, same state. |
| `03-chat-dark.png` | Chat / Inline Execution Trace | Real conversation with 8 sequential tool invocations, collapsed trace rows, task side tile. |
| `04-chat-expanded.png` | Chat / Inline Execution Trace | Same conversation with one task-backed tool row expanded: single inset well, inline metrics, bounded output. |
| `05-agent-graph.png` | Multi-agent execution | Tasks Solo (Ctrl+3) on the real assessment conversation: connected orchestrator/worker graph, flat task list. |
| `05b-agent-detail.png` | Multi-agent execution | Orchestrator node expanded: inline detail, single inset result well. |
| `06-operations-runs.png` | Operations / Runs | Real Runs inventory + selected run detail, tasks/agents/gates/timeline. |
| `07-narrow-operations.png` | Narrow compositor | 900×800 window: Runs list stacks above detail, sidebar collapsed. |
| `08-narrow-chat.png` | Narrow compositor | 900×800 window: Chat Solo with execution trace. |
| `09-chat-runtime-preview.png` | Chat runtime states (design preview) | **Isolated fixture-based Playwright preview** of states absent from the historical profile: running tool row, pending approval gate (Allow/Deny), task-backed expanded output, and multi-agent side tile. Same production components/CSS, mock Wails bindings; not a live backend capture. |

Comparison baseline: the existing numbered native set in `docs/screenshots/`
(`01`–`63`).

## How the native captures were made

- Built with `~/go/bin/wails build`; launched with `GDK_BACKEND=x11 DISPLAY=:1`.
- Window captured with `import -window <xwayland-id>` at the 1908×1027 tiled
  size (and 900×800 for narrow), so the captures are exact client pixels.
- Navigation used the app's own keyboard shortcuts (Ctrl+P palette, Ctrl+1/3,
  Ctrl+B, Home, Ctrl+N) and theme toggle click; no backend data was mutated.
