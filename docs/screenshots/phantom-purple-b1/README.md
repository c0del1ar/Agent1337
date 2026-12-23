# Phantom Purple Stage B.1 — Context Panel, Task Inventory & Home Refinement

Captured from the native Wails build of `feat/design/phantom-purple-foundation`
(WebKitGTK `webkit2_41`) using an isolated copy of the existing profile
(`/tmp/phantom-b1-ws`, `AGENT1337_WORKSPACE=/tmp/phantom-b1-ws`).

| File | Surface | Notes |
|---|---|---|
| `01-home-dark.png` | Home dark + Right Panel | Phantom Void, sidebar + right panel (Workspace Context + Quick Scans), hero/launch refinement. |
| `02-home-light.png` | Home light + Right Panel | Moonlit Lilac equivalent. |
| `03-split-view-tasks.png` | Split View with multiple task rows | Real conversation with persisted tasks; right panel uses flat editorial execution rows. |
| `04-tasks-solo-agent-graph.png` | Tasks Solo | Connected agent graph + execution task inventory in one panel. |
| `05-pending-approval-right-panel.png` | Pending approval in Right Panel | Single contextual warning band with warning rail, reason, subject, consequence, Allow/Deny. |
| `06-expanded-task-detail.png` | Expanded task detail | Existing Task Detail Drawer opened from a right-panel task row. |
| `07-narrow-compositor.png` | Narrow compositor | 900×800 window: 52px rail, sidebar collapsed, chat + right panel split with compact rows. |

## Fixture note

The copy of the profile contains one realistic pending-confirmation task staged
in the isolated database after app startup (the runtime automatically closes
un-approved gates found on restart, so the fixture is inserted once the process
has started, never in the production workspace). It uses the existing
`pending_confirmation` task shape and does not alter backend code, schema, or
execution/approval semantics. Screenshots 01–04 and 07 otherwise use the
existing captured workspace data.

## Comparison set

Compare directly with the Stage A/B captures in `docs/screenshots/phantom-purple/`
(`01-home-dark.png`, `02-home-light.png`, `03-chat-dark.png`, `04-chat-expanded.png`,
`05-agent-graph.png`, `06-operations-runs.png`, `07-narrow-operations.png`).
The Stage B.1 set brings the right panel into the same flat, connected visual
language as the central workspace.
