# ARCHITECTURE — modules, dependency rules, contracts

## Module map

```
main.go            startup: workspace layout, DB, logging, wiring
app.go             App/Deps/NewApp core for the Wails bridge
app_lifecycle.go   Wails lifecycle (startup, beforeClose, shutdown, event sink)
*_binding.go       per-domain Wails bindings: settings, provider, tasks,
                   agents, conversations, chat, attachments, tools, reports,
                   artifacts, workspaces, findings, graph, mcp, mentions,
                   playbooks, programs, runs, scope, skills, traffic,
                   workbench, browser, desktop, custom provider
internal/agent     turn loop: BuildContext (system prompt + project
                   instructions + skill index + todo + ledger +
                   compaction), parallel tool calls, queueing,
                   multi-agent workers (orchestrator/worker via mailbox)
internal/gateway   THE choke point: validation, target expansion,
                   modes, deny list, gates, native-first, audit
internal/taskmgr   task lifecycle: submit/approve/deny/pause/cancel,
                   worker pool, emitter batching, recovery, playbooks runs
internal/programs  per-project bug bounty program scope (issue #21):
                   settings-JSON config, domain/wildcard/URL/CIDR matcher,
                   HackerOne structured-scopes sync, guard prompt block
internal/vrt       embedded Bugcrowd VRT corpus (Apache-2.0, verbatim) +
                   lookup/suggest for finding classification (issue #22)
internal/cvss      pure-Go CVSS 3.1 vector parser + base score (issue #22)
internal/registry  tool manifests + contracts (Input/Output/Emitter)
internal/tools     the compiled-in tool registry (count grows every wave — see the count test), one file each
internal/llm       OpenAI-compatible streaming client (SSE, retries,
                   vision content arrays)
internal/mcp       MCP client: stdio + streamable-HTTP + legacy SSE,
                   tools/resources/prompts, error taxonomy, preset
                   catalog (burp_suite/semgrep/playwright/shodan/censys_platform, dikompilasi
                   ke binary supaya risk overrides bisa direview)
internal/browser   browser session manager (ADR 0004/0005): ONE app-owned
                   browser with a persistent profile, sessions per
                   conversation with idle TTL, snapshot refs, platform
                   login windows — two drivers behind one seam:
                   chromium-family via go-rod/CDP, firefox-family via
                   WebDriver BiDi; browsers detected from installed
                   binaries, injected to tools as registry.BrowserManager
internal/proctree  process group/job isolation shared by shell_run,
                   MCP stdio servers, and the browser driver launcher
internal/store     SQLite DAOs + migrations (embedded SQL files)
internal/audit     append-only JSONL + DB mirror
internal/report    HTML renderers (task / conversation / project) +
                   export snapshots and report-to-report compare
internal/housekeeping  log pruning, orphaned-workdir sweep
frontend/          React 19: stores (chat/task/agent), components,
                   lib/wails.ts (typed bindings + onEvent)
```

## Dependency rules (do not break these)

- **agent → gateway → taskmgr/registry/tools.** The agent must never
  bypass the gateway.
- **gateway never imports agent or mcp.** Cross-package capabilities
  are declared as interfaces *in gateway* and implemented by the
  provider: `gateway.AgentOp` (agent runtime), `gateway.MCPProvider`
  (mcp.Manager), `gateway.MCPModelError` (typed MCP errors). Same
  pattern every time: consumer declares the interface, owner
  implements it, wiring happens in main.go.
- **tools never import store/taskmgr/gateway.** They see the world
  through `registry.Input`/`Emitter`; gateway injects context via
  `Input.Extra`.
- **frontend talks only through `lib/wails.ts`.** No component calls
  `window.go` directly. Events flow through `onEvent<T>(name, cb)`.

## Run loop (one turn)

```
Send → queue (turn lock) → compactIfNeeded → BuildContext → preflight LLM
  → runAgentLoop (unlimited tool-calling iterations; in-turn compaction
    summarizes older tool exchanges when the input budget is exceeded):
      StreamChat(messages, tools=r.turnToolsFiltered(ctx))
      → model returns tool_calls (≤4 parallel)
      → gateway.Execute per call (validation → deny → mode → gate)
      → scanner: taskmgr.Submit → wait summary (pending → parked)
      → utility/MCP: inline result
      → results appended as tool messages → next iteration
  → final answer persisted; partial response → "Continue" flow
Gate (PLAN/11 §2.2): call ber-gate diparkir pending_confirmation, lalu
  orchestrator MENUNGGU keputusan user di dalam giliran
  (awaitGateDecision — baris tool di timeline adalah "tanya"-nya,
  Allow/Deny inline). Approve → task jalan → hasil nyata balik sebagai
  tool result → model lanjut di iterasi yang sama; deny/timeout →
  result rejected + larangan retry. ResumeAfterGate hanya jaring
  pengelom untuk keputusan yang datang setelah giliran berakhir (turn
  di-Stop, restart) — notifikasi saat giliran hidup menunggu di-skip
  supaya tidak ada kelanjutan ganda.
```

## Chatflow (frontend)

Satu giliran = satu baris assistant di DB, berisi SEMUA tool call +
hasil + konten final. Teks narasi model di ANTARA tool call dipersist
sebagai `leadText` pada call pertama tiap iterasi (loop.go) — UI
merender timeline terjalin: teks → tool row → teks, bukan blok
"Steps" terpisah. Tampilan live (chatStore.turnSegments dari event
chat:delta/chat:tool) dan tampilan reload (dari DB) memakai bentuk
segmen yang sama.

Context assembly (`BuildContext`): system prompt (from registry
manifests) + mode instruction + task ledger (≤50 tasks with counters)
+ compacted-history summary (outside the budget) + budgeted history
(store-row atomic trim) + current user message (with image parts for
vision, attachment notes for files).

## Events contract

`<domain>:<action>` strings from backend to frontend:
`chat:delta|done`, `task:created|status|progress|counters|log|gate_decision`,
`agent:update`, `provider:status`, `workspace:recovered`,
`playbook:step`, `mcp:*` (none currently — MCP surfaces through task
events). Emitted via `wailsSink`; consumed via `onEvent` in the
frontend. Counter/progress events are coalesced to ≤5/s by the
taskmgr's batch loop.

## Data model (SQLite, migrations embedded in `internal/store/migrations`)

Core tables: `conversations` (+`workspace_id`), `messages` (incl. tool
call/result records and attachments), `tasks` (params snapshot,
gate fields, workdir), `task_results` (rows), `task_logs` (ring +
pruned), `artifacts`, `counters`, `agents`/`agent_messages` (multi-
agent mailbox), `audit`, `settings` (all key-value: modes, MCP config,
workspace registry, playbooks, provider key), `compaction`
(covered_until per conversation), `samples`, `reports` (per-project
export history + structured coverage snapshot for compare; newest 100
per project kept, rows deleted when a project is detached).

Workspaces: ONE main DB; projects are data roots —
`conversations.workspace_id` routes task Workdirs and attachments to
`<project>/Results|Attachments` (see `workspaces_binding.go`).
Evidence is isolated per project; DB rows and audit are central.

## Frontend shape

- `useChatStore` — conversations, messages, streaming, composer,
  attachments, pending project selection, queue chips.
- `useTaskStore` — task map (hydrated from `task:created` +
  `taskList()`), drawer state.
- `useAgentStore` — multi-agent tree.
- Layout: left Sidebar (New chat, Projects, Tasks, search, approvals
  inbox), center ChatArea+Composer, right TaskSidebar, modals
  (Settings with MCP/deny list and Library Playbooks, command palette,
  shortcuts).
