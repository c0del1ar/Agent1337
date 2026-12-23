# Phantom Purple Stage B.1.1 — Semantic Fixes, Narrow Composer & Task Detail

Captured from the native Wails build of `feat/design/phantom-purple-foundation`
(WebKitGTK `webkit2_41`) using the isolated profile copy `/tmp/phantom-b1-ws`.

| File | Surface | Notes |
|---|---|---|
| `01-home-dark.png` | Home dark | Phantom Void, sidebar + right panel. |
| `02-home-light.png` | Home light | Moonlit Lilac, sidebar + right panel. |
| `03-right-panel-session-metrics.png` | Right Panel session metrics | Inline metrics now label the backend task count as **tasks** (never runs); provider row reads **Model provider**. |
| `04-narrow-900.png` | Narrow compositor — 900×800 | Compact composer wraps into two rows; every control remains visible; tile title ellipsizes before action buttons. |
| `05-narrow-760.png` | Narrow compositor — 760×800 | Split stacks vertically; composer remains complete and readable. |
| `06-task-detail-overview.png` | Task Detail Drawer — Overview | Editorial header, compact run summary, inline metrics, flat hairline sections, single inset JSON well. |
| `07-task-detail-results.png` | Task Detail Drawer — Results | Flat results table with internal scroll; inset row detail only. |
| `08-task-detail-logs.png` | Task Detail Drawer — Logs | Single technical inset console; log view itself is flat inside it. |
| `09-approval-state.png` | Existing approval state | Pending approval band in the Right Panel from the staged isolated fixture. |

## Notes

- A realistic `pending_confirmation` task is staged in the isolated profile copy
  after app startup (the runtime intentionally closes unapproved gates found on
  restart). No backend, schema, approval, or execution behavior is changed.
- Capture sizes are the native client areas: 1908×1027 for desktop, 900×800 and
  760×800 for the two narrow widths. The 760px window was produced via Hyprland
  resize while the app was floating (Wails' 880px minimum hint remains
  unchanged).

Compare with `docs/screenshots/phantom-purple-b1/` (Stage B.1) and
`docs/screenshots/phantom-purple/` (Stage A/B).
