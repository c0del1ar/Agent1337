# DESIGN — how Agent1337 works, and what to build next

The original build plans lived in `PLAN/` and were removed after every
phase shipped (they remain in git history — the ~220 `PLAN/NN §x`
references in code comments point there). This folder carries what is
still alive: the durable design of the system as it IS, and the design
needed for the NEXT milestone.

| File | What it is |
|---|---|
| [ARCHITECTURE.md](ARCHITECTURE.md) | Module map, dependency rules, event contract, data flow end to end |
| [TOOLS.md](TOOLS.md) | **Start here to add a tool**: manifest anatomy, chaining, output design, and why each rule exists |
| [UI.md](UI.md) | The compositor-style UI: tile canvas, visual language, keyboard map, implementation phases (v2 Obsidian Solid) |
| [PHANTOM_PURPLE_V2.md](PHANTOM_PURPLE_V2.md) | **Current visual direction (Stage A/B):** Phantom Purple — Ethereal Precision, audit, tokens, typography, benchmark specs |
| [ANTI_NESTED_SURFACES.md](ANTI_NESTED_SURFACES.md) | Surface taxonomy and "Less Boxes. More Flow." rules for all screens |
| [CSS_CONSOLIDATION.md](CSS_CONSOLIDATION.md) | Cascade layers, token ownership, and phased stylesheet migration plan |
| [COMPONENT_MIGRATION_MAP.md](COMPONENT_MIGRATION_MAP.md) | Which components migrated in Stage A/B, what changed, and what stays untouched for now |
| [STAGE_C_SHELL_AUDIT.md](STAGE_C_SHELL_AUDIT.md) | **Stage C audit & migration map:** compositor shell dimensions, rail/sidebar/tile/right-panel/statusbar/overlay audit and pre-edit component migration map |
| [STAGE_D1_PROJECT_AUDIT.md](STAGE_D1_PROJECT_AUDIT.md) | **Stage D.1 audit & migration map:** Project/Assets/Findings/Evidence/Reports component tree, nested-surface findings, and migration plan |
| [STAGE_D2_LIBRARY_AUDIT.md](STAGE_D2_LIBRARY_AUDIT.md) | **Stage D.2 audit & migration map:** Library (Tools/Playbooks/Integrations) component tree, nested-surface findings, fixture notes, and migration plan |
| [STAGE_D3_WORKBENCH_AUDIT.md](STAGE_D3_WORKBENCH_AUDIT.md) | **Stage D.3 audit & migration map:** Contextual Workbench component tree, preview/security contracts, nested-surface findings, and migration plan |
| [STAGE_E_CSS_AUDIT.md](STAGE_E_CSS_AUDIT.md) | **Stage E CSS architecture audit:** stylesheet inventory, component ownership, conflicts, dead-CSS evidence, and consolidation plan |
| [STAGE_E_FINAL_ACCEPTANCE.md](STAGE_E_FINAL_ACCEPTANCE.md) | **Stage E final acceptance:** final module/token architecture, retired/retained legacy CSS, accessibility, responsive, native evidence, and verification |
| Stage D.2.1 | MCP startup reload recovery, Integrations action/error hierarchy, Tools filter refinement, task-producing Playbook Run verification, and updated native captures (`docs/screenshots/phantom-purple-d2-1/`) |
| [STAGE_AB_ACCEPTANCE.md](STAGE_AB_ACCEPTANCE.md) | Verification evidence for Stage A/B: tests, DOM audit metrics, screenshot index, limitations |
| [SECURITY.md](SECURITY.md) | The security invariants every change must preserve |
| [NEXT-MILESTONE.md](NEXT-MILESTONE.md) | The remaining backlog, sized and ranked, with design sketches |

## The system in one page

A Wails v2 desktop app (Go backend + React frontend) where an LLM agent
drives a local security-scanning toolkit:

```
React (stores + components)
   │  Wails bindings + events
   ▼
app.go (bridge) ──► agent.Runtime (turn loop, BuildContext, compaction)
   │                     │ gateway.Execute  ← THE choke point
   │                     ▼
   │                gateway ──► taskmgr ──► tool.Run (registry)
   │                     │           │           │
   │                     ▼           ▼           ▼
   │                 audit       store       Workdir/Results
   │                     └──────► SQLite ◄── artifacts
   ▼
MCP servers (stdio / streamable-HTTP) also enter through gateway.Execute
```

Non-negotiable shape (details in the files above):

- **"LLM proposes, Go disposes."** The model never runs anything
  directly; every tool call passes `gateway.Execute` — validation,
  targets, modes, deny list, gates, audit.
- **Raw tool output never reaches the model.** Only capped
  `SummarySpec`s and the task ledger do.
- **The audit log is append-only and central.** Every security-relevant
  act — tool calls, gates, mode changes, MCP, workspaces, playbooks —
  is recorded there.
