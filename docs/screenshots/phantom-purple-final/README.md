# Phantom Purple — Stage E Final Acceptance Captures

Captured from the native Wails production build of
`feat/design/phantom-purple-foundation` (WebKitGTK `webkit2_41`) using the
isolated final fixture workspace `/tmp/phantom-final-ws`.

## Capture index

| File | Surface | Notes |
|---|---|---|
| `01-home-dark.png` | Home — Phantom Void | Command center, sidebar, rail, composer, right panel, status bar. |
| `02-home-light.png` | Home — Moonlit Lilac | Light-theme equivalent. |
| `03-chat-sequential-tool-calls.png` | Chat | Fixture conversation with sequential trace rows (todo/skill/agent calls) and right-panel context. |
| `04-expanded-tool-invocation.png` | Expanded tool invocation | Agent Spawn trace row expanded into the single output well. |
| `05-multi-agent-visualization.png` | Multi-agent graph | Tasks Solo view with orchestrator/worker DAG. |
| `06-operations-runs.png` | Operations Runs | Runs inventory + selected Playbook run detail with tasks/timeline. |
| `07-global-compositor-split-view.png` | Global compositor | Split view with chat and Tasks/Agents/context surfaces. |
| `08-project-overview.png` | Project Overview | Fixture Lab project overview, scope posture, facts and recent activity. |
| `09-assets-detail-provenance.png` | Assets | Selected HTTPS asset with provenance, observations, coverage, edges and related findings. |
| `10-findings-detail-evidence.png` | Findings + Evidence | Selected high-severity finding with supporting task/traffic/attachment references and revealed redacted traffic detail. |
| `11-reports-history.png` | Reports | Report history with comparison controls and Workbench actions. |
| `12-tools-inventory-detail.png` | Tools | Dynamic registry inventory/detail with Phantom filter controls. |
| `13-playbook-workflow-configuration.png` | Playbooks | Surface Recon connected workflow and configuration/pre-execution summary. |
| `14-integrations-connected-error.png` | Integrations | Provider section + MCP connected (`fixture_echo`), disabled (`fixture_disabled`), and error rows. |
| `15-workbench-files.png` | Workbench Files | Project tree, selected file and bounded preview. |
| `16-workbench-output.png` | Workbench Output | Task output facts, tokenized filters and bounded log tail. |
| `17-workbench-artifacts.png` | Workbench Artifacts | Artifact inventory/provenance and related rail. |
| `18-task-detail-drawer.png` | Task Detail Drawer | Editorial drawer header, overview fields and controls. |
| `19-pending-approval.png` | Pending approval | Pending confirmation gate band with Allow/Deny in the contextual task panel. |
| `20-narrow-compositor.png` | Narrow compositor | 900×800 floating app window with collapsed sidebar and stacked canvas. |

## Fixture and capture notes

- `/tmp/phantom-final-ws` is a copy of the prior isolated fixture with all
  domains rewritten to `fixture-lab.test` and synthetic project assets,
  findings, reports, traffic, attachment, and Workbench files. No production
  secrets or real user data are included.
- The pending approval row in `19-pending-approval.png` is a
  `pending_confirmation` fixture task belonging to the fixture conversation;
  the backend recovery behavior was preserved (no Go/backend changes).
- **Visual-review limitation:** screenshot pixels were not available to the
  model in this environment. Captures are from the actual final native build
  and were validated with native AT-SPI state/extent checks plus browser
  geometry, computed-style, accessibility, and overflow audits. Human
  pixel-level visual sign-off remains outstanding and is not claimed.
