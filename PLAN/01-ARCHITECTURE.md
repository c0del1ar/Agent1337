# 01 — System Architecture

> Draft v1.1 · 2026-10-01 · Updated 2026-10-02

## 1. Big picture

One Wails process (a Go binary) contains the entire backend. The React
frontend runs in the system WebView; it talks to Go through Wails bindings
and an event bus.

```
┌─────────────────────────────────────────────────────────────────────────┐
│ Wails Desktop Process (single binary)                                   │
│                                                                          │
│  ┌─────────────────────────── WebView ───────────────────────────────┐  │
│  │  React + TypeScript                                                │  │
│  │  Chat view · Task cards · Task detail · Settings · Reports         │  │
│  └───────────────▲───────────────────────────────▲───────────────────┘  │
│                  │ Events.Wails (push)          │ Bindings (call)       │
│  ┌───────────────┴───────────────────────────────┴───────────────────┐  │
│  │ Bridge Layer (app package)                                        │  │
│  │  Conversations · Attachments · Tasks · Settings · Reports          │  │
│  └───────┬──────────────┬───────────────┬───────────────┬───────────┘  │
│          │              │               │               │              │
│  ┌───────▼─────┐ ┌──────▼──────┐ ┌───────▼───────┐ ┌─────▼──────────┐   │
│  │ Agent       │ │ Task        │ │ Tool          │ │ Result         │   │
│  │ Runtime     │ │ Manager     │ │ Gateway       │ │ Store          │   │
│  │ (LLM loop,  │ │ (workers,   │ │ (schema,      │ │ (SQLite,       │   │
│  │  tools,     │ │  lifecycle) │ │  shape,       │ │  artifacts)    │   │
│  │  sub-agents)│ │             │ │  audit, gate) │ │                │   │
│  └───────┬─────┘ └──────┬──────┘ └───────▲───────┘ └─────▲──────────┘   │
│          │               │               │               │              │
│          │        ┌──────▼───────────────┴───────────────▼──────┐      │
│          │        │ Tool Registry — native compiled-in + shell   │      │
│          │        │ discover_hosts · port_scan · http_probe · …  │      │
│          │        │ shell_run (audited, risk-gated)              │      │
│          │        └──────────────────────────────────────────────┘      │
│          │                                                                 │
│  ┌───────▼──────────────────────────────────────────────────────────┐   │
│  │ Event Bus (Wails Events) — task.progress, task.log, chat.delta   │   │
│  └──────────────────────────────────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────────────────┘
                    │
                    ▼  HTTPS (the only network egress besides scan/shell)
            Provider LLM (OpenAI-compatible API)
```

## 2. Process model

- **Single main process.** All backend services run as goroutine groups in
  the application process. No extra daemon/IPC.
- **Worker pool per task.** Each scanner task gets its own worker pool
  (default: CPU count, overridable per task). Cancel = context cancellation
  + `errgroup` → cleanup (close HTTP client, flush logs).
- **WebView = pure renderer.** No business logic in the frontend. The
  frontend only calls Go bindings and reacts to events.
- **No privilege escalation in the MVP.** Tools that would need a raw socket
  (ping) fall back to a pure-Go implementation (TCP/UDP ping) so no admin
  rights are required.

## 3. Repository layout

```
Agent1337/
├── PLAN/                      # these documents
├── build/                     # per-OS build assets (icons, manifests)
├── docs/                      # BUILDING.md and related guides
├── frontend/                  # React + TS + Vite
│   ├── src/
│   │   ├── app/               # routes, providers, layout shell
│   │   ├── components/        # TaskCard, ChatMessage, LogView, Table…
│   │   ├── features/          # chat/, tasks/, settings/, dev/
│   │   ├── lib/wails.ts       # typed wrapper for EventsOn/Bindings
│   │   ├── stores/            # zustand: chat, tasks, settings
│   │   └── design/            # tokens.css, theme.css, fonts
│   └── wailsjs/               # Wails-generated binding code
├── internal/
│   ├── agent/                 # LLM runtime: loop, context builder, streaming
│   │   ├── runtime.go
│   │   ├── context.go         # task ledger + system prompt assembly
│   │   ├── stream.go          # SSE parsing, delta → event
│   │   └── errors.go
│   ├── gateway/               # tool-call validation: schema, shape, limits, audit
│   │   ├── gateway.go
│   │   ├── schema.go
│   │   ├── scope.go           # hostlist/url expansion + task:<id> chaining
│   │   └── audit.go
│   ├── registry/              # fixed native tool registry + manifest
│   │   ├── registry.go
│   │   └── manifest.go
│   ├── taskmgr/               # task lifecycle, workers, queue
│   │   ├── manager.go
│   │   ├── task.go
│   │   ├── pool.go
│   │   └── recover.go         # startup: mark interrupted tasks
│   ├── store/                 # SQLite: conversations, messages, tasks, agents
│   │   ├── db.go
│   │   ├── conversations.go
│   │   ├── messages.go
│   │   ├── attachments.go
│   │   ├── tasks.go
│   │   └── migrations/
│   ├── tools/                 # native scanner implementations
│   │   ├── discover_hosts.go
│   │   ├── port_scan.go
│   │   ├── http_probe.go
│   │   ├── tls_inspect.go
│   │   ├── dns_enum.go
│   │   ├── dns_axfr.go
│   │   ├── service_banner.go
│   │   ├── web_crawl.go
│   │   ├── shell_run.go       # (M-1) any OS command, audited
│   │   └── util/              # netx, resolver, hostlist, report
│   ├── report/                # HTML report renderer (task + conversation)
│   └── llm/                   # OpenAI-compatible provider client
│       ├── client.go
│       ├── types.go
│       └── stream.go
├── app.go                     # Wails bindings: App struct + lifecycle
├── main.go
└── wails.json
```

### Dependency rules

```
app/bridge  →  agent → gateway → registry → tools
                    ↘ taskmgr ↗          ↘ store
llm → (HTTP provider only; knows nothing about gateway/tools)
```

- `tools/` **must not** import `agent/` or `taskmgr/`. A tool receives a
  `context.Context`, structured input, and emits events through an interface.
- `agent/` calls tools only through `gateway`. (Revised by PLAN/11: the
  registry now also contains `shell_run`; it still goes through the gateway.)
  Honest note: **the "no bypass" claim no longer holds** — a shell command can
  do almost anything. The gateway's role is now **audit + risk gate**, not
  capability restriction.
- `llm/` knows nothing about tools — it only parses tool-call JSON.

## 4. Core services

### 4.1 Bridge layer (`app.go`)

The set of methods bound to Wails and callable from the frontend:

| Method | Function |
|---|---|
| `ConversationCreate/List/Get/Delete` | Conversation CRUD |
| `ChatSend(conversationID, text, attachmentIDs)` | Send a message → run the agent loop |
| `ChatStream(conversationID)` | Re-attach to an active conversation stream |
| `AttachmentPick(kind)` | Open a file dialog; kind: `targets` \| `sample` \| `any` |
| `AttachmentPreview(id)` | First 200 lines of an attachment |
| `TaskList(filter)` / `TaskGet(id)` | Query tasks + results |
| `TaskCancel(id)` | Request cancellation |
| `TaskArtifact(id)` | List artifacts + absolute paths |
| `TaskSetDetection(id, …)` | Purple: rate detection for a task |
| `TaskExportReport(id)` / `ConversationExportReport(id)` | HTML report export |
| `SettingsGet/Save` | Provider, model, theme, default concurrency |
| `ProviderGet/Save/Test` | LLM provider configuration |
| `ToolList()` | Public manifest for UI form rendering |
| `DevRunTool(name, args)` | Direct mode (dev only) |
| `WorkspaceOpen(path)` | Open a file/folder in the OS file manager |

The frontend never calls a tool directly. Every execution path goes through
`ChatSend` → agent → gateway.

### 4.2 Agent runtime (`internal/agent`)

See `02-AGENT-RUNTIME.md` for the loop, budget and guardrails. Hosts the
orchestrator and sub-agent runtime (`11-SHELL-AND-MULTIAGENT.md`).

### 4.3 Task manager (`internal/taskmgr`)

See `04-TASK-MANAGER.md` for lifecycle, workers and recovery.

### 4.4 Tool gateway (`internal/gateway`)

The mandatory layer between the agent and tools:

```
gateway.Execute(ctx, toolName, args) → result | error
  1. Is the tool in the registry?   (native set + shell_run)
  2. Do the args match the JSON schema?
  3. Is the hostlist/URL shape valid? (native-first: a shell command that
     matches an implemented task is redirected — see PLAN/11 §2b)
  4. Are numerics within limits? (threads, timeout, ports ≤ cap)
  5. Risk gate: is this a high-risk shell command needing user confirmation?
  6. Record the invocation in the audit log
  7. Execute → return a structured output
```

### 4.5 Result store (`internal/store` + filesystem)

- **SQLite** for structured data: conversations, messages, tasks, artifact
  metadata, agents/agent messages, settings (non-secret), audit.
- **Filesystem** for artifacts: one folder per task. See `06-DATA-MODEL.md`.

## 5. Event bus

All backend→frontend pushes go through Wails Events. Naming: `<domain>:<action>`.

| Event | Payload | When |
|---|---|---|
| `chat:delta` | `{convId, msgId, delta}` | Streaming model text |
| `chat:tool` | `{convId, msgId, tool, args}` | Agent calls a tool |
| `chat:done` | `{convId, msgId, reason}` | Turn finished |
| `task:created` | `{task}` | A new task was created |
| `task:progress` | `{taskId, done, total, counters}` | Per batch (~200ms) |
| `task:log` | `{taskId, lines[]}` | Per batch (~200ms) |
| `task:counters` | `{taskId, counters}` | live / no-response / errors |
| `task:status` | `{taskId, status}` | Status changed |
| `agent:status` | `{agentId, status, parentId}` | Sub-agent lifecycle (PLAN/11) |
| `provider:status` | `{ok, latency, error}` | LLM API heartbeat |

**Batching contract:** progress/log events are batched ~200 ms so the UI is
not flooded when thousands of targets are processed per second. See §7.

## 6. Frontend binding contract

`frontend/src/lib/wails.ts` is the only Wails import point in the UI:

```ts
// Every event is explicitly typed — no `any` payloads.
export type TaskProgress = { taskId: string; done: number; total: number; ... }

export const onTaskProgress = (cb: (p: TaskProgress) => void) =>
  EventsOn('task:progress', cb)
```

- `EventsOff` is required when a component unmounts (Wails v2 does not
  auto-cleanup).
- Every event has a TS type in one file, kept in sync with the Go structs.

## 7. Backpressure & high volume

Scanning easily produces tens of thousands of events/second. Controls:

1. **All progress/log events are batched** in the bridge (debounce 150–250 ms).
2. **Log view is virtualized** (`@tanstack/react-virtual`) — only visible
   rows + overscan are rendered.
3. **Result table is paginated** — queried from SQLite, not an in-memory array.
4. **Ring buffer** for task logs in memory: the last 10,000 lines; the rest
   only in `task.log` (openable in the Files tab).
5. **Progress is computed in the worker**, not the UI: the worker sends
   `done++` via a channel; the aggregator emits a batch.

## 8. Architectural error handling

| Failure | Behaviour |
|---|---|
| LLM API drops mid-turn | A running tool still finishes; the UI shows an error on the bubble; the user can retry the turn |
| WebView crash / app restart while a task runs | `recover.go` marks the task `failed(interrupted)`; artifacts kept; the task can be restarted via chat or button |
| Corrupt DB | Automatic `app.db.bak` on each migration; clear error to the UI |
| Invalid target shape | Tool call rejected with a clear reason; the model relays it to the user |
| Disk full while writing artifacts | Task → `failed(disk)`, clear message, partial artifacts still recorded |

## 9. Decisions

| # | Decision | Reason |
|---|---|---|
| A1 | Wails v2, single process | No external daemon; mature cross-platform |
| A2 | Pure-Go SQLite | Simple CGO-off build for 3 OS |
| A3 | Native registry compiled-in; `shell_run` as a fixed tool | Closed source, no dynamic loading; shell allowed but audited (PLAN/11) |
| A4 | Batched event push | A WebView can't handle thousands of events/sec |
| A5 | LLM only through the gateway | Single choke point for validation + audit |
| A6 | Pure-Go ping fallback | The app runs without admin rights in the MVP |
