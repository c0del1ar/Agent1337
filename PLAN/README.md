# Agent1337 — Product & Technical Plan

> Status: **Draft v1.1** · Created: 2026-10-01 · Updated: 2026-10-04 · Working name: **Agent1337**

A complete plan for a chat-driven security toolkit: a **generic agent
foundation** (free shell execution, multi-agent) with **purple-team tooling**
as the differentiator. See `11-SHELL-AND-MULTIAGENT.md` and
`10-ALLINONE-TOOLKIT.md`.

## How to read this document set

| Order | Document | Contents |
|---|---|---|
| 1 | `00-OVERVIEW.md` | Product vision, problems solved, pillars, non-goals, MVP definition |
| 2 | `01-ARCHITECTURE.md` | System architecture, process model, core services, event bus, repo layout |
| 3 | `02-AGENT-RUNTIME.md` | Agent loop, tool-call contract, LLM context, guardrails, error handling |
| 4 | `03-TOOLS.md` | Tool registry, manifest format, detailed spec of every MVP tool |
| 5 | `04-TASK-MANAGER.md` | Task lifecycle, workers, progress, log pipeline, cancellation, crash recovery |
| 6 | `05-UI-DESIGN.md` | Design system, layout, components, state, interaction, accessibility |
| 7 | `06-DATA-MODEL.md` | SQLite schema, filesystem layout, artifact format, attachment lifecycle |
| 8 | `07-SECURITY.md` | Scope history, prompt injection, secrets, audit, closed source, legal |
| 9 | `08-ROADMAP.md` | Execution phases, completion criteria, testing strategy, CI, risks |
| 10 | `09-API-MODEL.md` | Production model: developer API + credit system (S11) |
| 11 | `10-ALLINONE-TOOLKIT.md` | Four-domain toolkit direction + scope limits |
| 12 | `11-SHELL-AND-MULTIAGENT.md` | Audited shell execution + multi-agent runtime |
| 13 | `12-MCP.md` | MCP (Model Context Protocol) support — user-extensible tools |
| 14 | `13-MODES.md` | Agent modes — permission & autonomy policy (Plan/Cautious/Standard/Full) |

## One-page summary

**Product:** a desktop application (Windows/macOS/Linux) — a **generic
agent as the foundation** plus **security tooling** across four domains
(pentest & red team, reverse engineering, obfuscation & hardening, threat
analysis). The primary interface is chat. The AI (LLM) picks tools,
collects parameters, runs shell commands and delegates to sub-agents; the
actual work is done by **bundled Go-native tools** (for tasks we implement
ourselves) and by **any shell command**, executed under full audit.

**Core flow:**

```
User input → agent reasons → calls tool / runs shell →
live progress shown → results stored → agent summarises
```

**Agreed product boundaries:**

- No user-supplied plugins/skills (closed source) — but the agent **may run
  any shell command** (audited + risk-gated). ~~No free shell~~ is
  superseded — see `11-SHELL-AND-MULTIAGENT.md` Q1/Q2.
- Fixed native toolset (no dynamic loading); `shell_run` is the one free
  execution path, audited and gated.
- The agent may chain multiple tools, run shell commands, and spawn
  sub-agents (up to 10) for one user goal.
- Remaining hard limits: no spam/flooding, DoS/DDoS, credential stuffing
  or malware propagation (`10-ALLINONE-TOOLKIT.md` §0, `11` §0).
- All tool execution, network access and result storage run locally.

**Core stack:** Wails v2 (Go + WebView) · React + TypeScript · SQLite
(pure Go) · LLM via a configurable OpenAI-compatible API.

## Change conventions

- All major decisions are recorded in the relevant document under "Decisions".
- Large architecture changes → update the document + note the revision date here.
- Code identifiers, event names and tool names are always in **English**;
  documents are written in **English**.
