# Phantom Purple Stage C — Global Compositor & Contextual Surfaces

Captured from the native Wails production build (`webkit2_41`) of
`feat/design/phantom-purple-foundation` with the isolated profile copy
`/tmp/phantom-b1-ws`. The app ran with a fresh WebKit profile so sidebar/theme
state started from defaults; the theme was toggled through the real rail
control.

| File | Surface | Notes |
|---|---|---|
| `01-full-shell-dark.png` | Full shell dark | 1908×1027, split conversation, pinned sidebar, contextual right panel, flat StatusBar. |
| `02-full-shell-light.png` | Full shell light | Moonlit Lilac equivalent, toggled through the rail control. |
| `03-sidebar-expanded.png` | Sidebar expanded | Project tree expanded with indented chats, hairline connectors, current project/conversation filament, explicit `More` action label. |
| `04-sidebar-collapsed.png` | Sidebar collapsed | `Ctrl+B`; rail and composed workspace remain fully usable. |
| `05-navigation-rail-active.png` | Navigation rail active state | Operations destination active: left filament, diamond end marker, heavier icon stroke; workspace index active. |
| `06-split-view.png` | Split view | Single composed split surface; borderless inner regions separated by hairline gutter; contextual right-panel surface. |
| `07-chat-solo.png` | Chat solo | Workspace 1 (`Ctrl+1`). |
| `08-tasks-solo.png` | Tasks solo | Workspace 3 (`Ctrl+3`). |
| `09-right-panel-open.png` | Right panel open | Split with right panel focused; flat inspector + pending approval band from staged fixture. |
| `10-right-panel-closed.png` | Right panel closed | `Ctrl+Shift+T`; chat expands to composed single surface. |
| `11-task-detail-drawer.png` | Task detail drawer | Existing reference drawer: solid surface, editorial header, no legacy blur. |
| `12-statusbar-desktop.png` | StatusBar desktop | 1440×900 desktop: all contextual metadata inline, flat separators, critical posture inline. |
| `13-statusbar-narrow.png` | StatusBar narrow | 760×800: critical mode/guard/approvals/running inline; `Details` disclosure open with tile, project/size, provider, palette. |
| `14-narrow-compositor.png` | Narrow compositor | 900×800: sidebar collapsed, split visible, composer/right panel/status controls reachable. |
| `15-narrow-floating-520.png` | Narrow floating compositor | 520×800: vertical split, compact StatusBar with `Details` disclosure open; verifies the narrow floating case. |

## Notes

- The pending approval task is staged in the isolated workspace after app
  startup using `/tmp/insert_gate_fixture.py` (the runtime intentionally closes
  unapproved gates on restart). No backend, schema, approval, or execution
  behavior was changed.
- `880px` is the Wails native minimum width (`main.go:303`). The 760 and 520
  captures were produced by resizing the floating window through Hyprland
  while keeping the production build and its window hints unchanged.
- Window captures are 1908×1027, 1440×900, 900×800, 760×800, and 520×800
  client areas using `import -window`; no mock rendering was used.

Compare with `docs/screenshots/phantom-purple-b1-2/` (Stage B.1.2) and
`docs/screenshots/phantom-purple-b1/` (Stage B.1).
