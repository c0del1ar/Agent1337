# 04 — Task Manager

> Draft v1.1 · 2026-10-01 · Updated 2026-10-02

## 1. Responsibilities

The task manager is the **sole owner of work execution**:

- Creates a task and task folder when a scanner tool is invoked through the gateway.
- Runs the tool's `Run()` in a worker pool with context cancellation.
- Persists progress, counters, logs and results to SQLite + the filesystem.
- Sends batched events to the UI (through the bridge).
- Handles cancel, timeout and recovery on app restart.
- Writes artifacts when a task finishes (independently of the conversation/LLM).

## 2. Task lifecycle

```
                    ┌────────────┐
                    │  queued    │ ← created; waiting for a worker slot
                    └─────┬──────┘
                          │ worker available
                          ▼
                    ┌────────────┐   cancel request
                    │  running   │───────────────┐
                    └─────┬──────┘                │
           pause request  │        │              ▼
              ┌───────────┤ finished            ┌────────────┐
              ▼           │        │            │   flush    │
        ┌──────────┐      │        │            └─────┬──────┘
        │  paused  │      ▼        ▼                  │
        │ goroutine │ ┌─────────┐ ┌────────┐ ┌────────┐
        │ sleeps at │ │completed│ │ failed │ │canceled│◄┘
        │ emitter   │ └─────────┘ └────────┘ └────────┘
        │ checkpoint│
        └─────┬────┘
   resume → running · cancel → canceling
```

### Transition rules

| Transition | Triggered by |
|---|---|
| `queued → running` | A worker slot becomes available |
| `running → paused` | The user presses Pause — the tool goroutine sleeps at the next emitter checkpoint (Log/Counter/Progress/Row), holding its state and its worker slot |
| `paused → running` | The user presses Resume — continues exactly at the pause point, no work is repeated |
| `paused → canceling` | The user presses Cancel while paused — the gate is opened so the goroutine can wake and observe the cancel |
| `running → completed` | `Run()` returns successfully (findings ≠ failure) |
| `running → completed_with_errors` | Success + `errors > 0` |
| `running → failed` | Fatal tool error (e.g. resolver down) |
| `running → canceling` | The user presses Cancel |
| `canceling → canceled` | The worker finishes cleanup within ≤ 2 s (or is forced) |
| `running/paused → failed(interrupted)` | App crash/restart; flagged by `recover.go` — a paused goroutine does not survive a new process |

**Important as product semantics:** a scan that finds vulnerabilities is still
`completed`. `failed` means execution failure, not "found nothing". "Failed
to check target X" is an `error` row in the results, not a task status.

## 3. Worker structure

```go
type Manager struct {
    mu       sync.Mutex
    tasks    map[string]*Task
    queue    chan *Task        // global; concurrency cap across tasks
    events   Emitter           // → bridge → Wails events
    store    *store.DB
    db       *sql.DB
}

type Task struct {
    ID        string        // ULID: t_01J…
    Tool      string
    Params    map[string]any // post-validation snapshot
    Status    Status
    Counters  *CounterSet   // atomic counters
    Progress  Progress       // done/total (when known)
    Cancel    context.CancelFunc
    Workdir   string        // …/Results/<date>/<task_id>/
    LogBuffer *RingBuffer   // last 10k lines in memory
}
```

### Concurrency architecture

```
Manager.queue (global cap: max(2, CPU/4) concurrent tasks)
  │
  ├── Task worker: one supervisor goroutine per task
  │     └── inner pool: one goroutine per work unit (host/port/URL)
  │           size = params.concurrency (1–1024, validated by the gateway)
  │           pattern: errgroup + semaphore
  │
  └── Aggregator goroutine: batch events every 200 ms
        progress batch: {done, total, counters}
        log batch: lines[]
```

- **One task = one supervisor** holding the `ctx` + `errgroup`. Work units
  (per host) are dispatched into the inner pool. Per-unit results → result
  channel → the aggregator writes DB batches + emits events.
- **Cancel:** `CancelFunc` → all unit goroutines observe `ctx.Done()` within
  ≤ 200 ms; the supervisor ensures files/DB are flushed, then sets `canceled`.

## 4. Log pipeline

```
tool (per work unit) ─┐
tool (lifecycle)     ─┼─► logCh (buffered 4096)
                      │      │
                      ▼      ▼
               Aggregator (tick 200 ms)
                      │
       ┌──────────────┼──────────────┐
       ▼              ▼              ▼
  RingBuffer     SQLite rows     Wails event
  (memory 10k)   (t_log batch)   (task:log)
```

**Log line format:**

```json
{"ts":"2026-10-01T14:32:02Z","lvl":"info","msg":"check completed",
 "target":"host-b.internal","dur_ms":820}
```

Levels: `debug | info | warn | error`. A single line is at most 2 KB — large
payloads (long banners) are truncated + reference an artifact.

## 5. Progress & counters

- **`total` known** (e.g. 256 IPs): progress `done/total` + percentage.
- **`total` unknown**: emit a stage (`"discovering…"`) + a growing counter;
  **the UI shows no fake percentage or ETA**.
- Aggregate counters always present:
  `targets`, `live`/`open`/`found`, `no_response`/`closed`, `errors`.
- Emit **at most 5 events/s per task** after batching.

## 6. Artifact writing

When a task finishes (any terminal status):

1. Write `summary.json` (SummarySpec) — the single reference for the LLM & UI.
2. Rename the folder `Results/<date>/<task_id>.tmp/` → final (atomic-ish).
3. Write artifact references to SQLite (the `artifact` table).
4. Emit a terminal `task:status` → the UI updates the card and the agent
   runtime can build the summary.

If the disk is full / the write fails → status `failed(disk)`, partial
artifacts are still recorded, and the task log records the cause.

## 7. Crash recovery

On startup (`recover.go`):

1. Query all tasks with status `running`/`queued`/`canceling` in the DB —
   they are definitely dead (new process).
2. Set them all to `failed` with `reason=interrupted`; finalize any `.tmp`
   folders (leave the files, note it in the log).
3. Emit an event so the UI shows a banner: "2 tasks interrupted, click for detail".

**No resume across process restarts.** Restarting a task = create a new one
via chat ("rescan what I did earlier") — the agent reads the ledger for
parameters. Within a session, pause/resume now exists (see the lifecycle
above and the M4 decision note).

## 8. Cancel UX contract

| User action | Behaviour |
|---|---|
| Click Cancel on a card | `task:status=canceling` → worker drains → `canceled`; the button becomes disabled with a small spinner |
| Cancel while `queued` | Immediately `canceled`, never runs |
| Chat "stop the scan" | The agent can call the internal cancel path — cancellation is a low-latency UI binding, not an LLM tool; the model only learns the outcome from events/the ledger |

> `task_cancel` is not in the LLM registry. Cancellation is a direct UI
> operation.

## 9. Ring buffer & memory budget

| Resource | Limit |
|---|---|
| Log ring buffer per task | 10,000 lines (≈4 MB) |
| Rows in-flight per task | 50,000, then forced flush |
| DB batch insert | 500 rows / commit |
| Total unit goroutines | global cap 4,096 |

If a task exceeds the in-flight row limit → the tool keeps running; only DB
inserts are paused until it drains (backpressure); progress still updates.

## 10. Shell tasks (see PLAN/11)

`shell_run` uses the same lifecycle as scanner tools (one task per command),
so shell output gets a task card, log, artifacts and audit for free. Its
risk gate runs in the gateway before the task is created.

## 11. Decisions

| # | Decision | Reason |
|---|---|---|
| M1 | `.tmp` folder + rename to final | Prevents "half-written results read as done" |
| M2 | `canceling` as an explicit status | Honest UI; draining workers takes time |
| M3 | 200 ms log batching + 10k ring buffer | A WebView can't handle an event flood |
| M4 | ~~No task resume~~ → superseded in-session (2026-10-04): cooperative pause/resume shipped (`running ⇄ paused` via emitter checkpoints; the goroutine sleeps holding its state, so resume repeats no work). Restart via chat remains the answer across process restarts — a paused goroutine cannot survive one | Complexity was contained by blocking at emitter checkpoints instead of snapshotting tool state |
| M5 | Cancel button ≠ chat | Latency + reliability; the LLM is not on the critical path |
| M6 | Findings ≠ failed | Security-tool semantics: findings are the product |
