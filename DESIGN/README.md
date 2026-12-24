# DESIGN — architecture, security, tools, and design references

This directory contains the active engineering references for Agent1337 and
keeps completed historical design records separate.

## Active references

| File | What it is |
|---|---|
| [ARCHITECTURE.md](ARCHITECTURE.md) | Module map, dependency rules, event contract, data flow end to end |
| [SECURITY.md](SECURITY.md) | The security invariants every change must preserve |
| [TOOLS.md](TOOLS.md) | **Start here to add a tool**: manifest anatomy, chaining, output design, and why each rule exists |
| [UI.md](UI.md) | Current UI documentation entry point and pointers |
| [PHANTOM_PURPLE_V2.md](PHANTOM_PURPLE_V2.md) | **Authoritative visual identity reference:** Phantom Purple — Ethereal Precision (established Stage A/B, completed Stage E) |
| [ANTI_NESTED_SURFACES.md](ANTI_NESTED_SURFACES.md) | Product-wide surface taxonomy and "Less Boxes. More Flow." rules |
| [ROADMAP.md](ROADMAP.md) | Current milestone status, verified backlog, and deferred work |

Related active documentation outside this directory:

- [docs/UI_UX_BEHAVIOR_MAP.md](../docs/UI_UX_BEHAVIOR_MAP.md) — current UI
  behavior, shells, overlays, keyboard controls, and state matrix.
- [docs/adr/](../docs/adr/) — architecture decision records (ADR 0001–0006).
- [docs/screenshots/README.md](../docs/screenshots/README.md) — curated
  synthetic screenshot showcase (the only retained screenshot set).

## Historical records

Completed migration/audit records live under [history/](history/README.md),
separated by subject. The Phantom Purple design-system history is under
[history/visual/](history/visual/README.md). The superseded Obsidian Solid UI
specification is preserved as
[history/visual/UI_OBSIDIAN_SOLID.md](history/visual/UI_OBSIDIAN_SOLID.md);
[UI.md](UI.md) is now the short current entry point.

Historical documents keep their original technical conclusions, but the
exhaustive screenshot capture sets they describe were retired during F.5.
Treat historical documents as engineering context, not active implementation
instructions.

## The system in one page

A Wails v2 desktop app (Go backend + React frontend) where an LLM agent
drives a local security-investigation toolkit:

```
React (stores + components)
   │  Wails bindings + events
   ▼
app.go + *_binding.go (bridge) ──► agent.Runtime (turn loop, BuildContext, compaction)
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
