# 11 — Shell Execution & Multi-Agent Runtime

> Draft v1.1 · 2026-10-02 · revises the "no free shell" non-goal (`00-OVERVIEW.md` §5)

## 0. Scope limits — still in force

`10-ALLINONE-TOOLKIT.md` §0 is **unchanged** and applies to shell too: this
is not designed or built for bulk spam, flooding/DoS, credential stuffing,
malware propagation, or C2 to non-consenting parties. Opening a shell
greatly expands legitimate capability, but does not change this boundary.
Shell also does not "remove" accountability: the audit records every
command, and the confirmation gate still applies to dangerous ones.

## 1. Execution-model change

| Aspect | Before | After |
|---|---|---|
| Execution | native registry only | native tools **+ shell tool** |
| Non-goal | "no free shell" | **revised**: shell available, audited, gated |
| Control | schema + audit | schema + audit + per-command risk classification + user confirmation |
| Determinism | full (Go tools) | native tools stay deterministic; shell does not — stated explicitly in reports |

Principles that **remain**: the prompt is not a security layer; boundaries
are enforced in Go; only the user can approve a risky action; the audit is
append-only.

## 2. Shell tool

### 2.1 Contract

```
shell_run        (scanner-like, async task)
  params:
    command     string   required — the full command
    shell       enum     optional (default: system) sh|bash|zsh|powershell|cmd
    cwd         string   optional (default: the task workspace)
    timeout_ms  int      optional (default 60000, max 600000)
    env         map      optional (allowlist: overriding PATH/HOME needs confirmation)
  output:
    exit_code, stdout_ref, stderr_ref, duration_ms
  artifacts:
    stdout.txt, stderr.txt, command.meta.json
```

**There is no sanitization/restriction of the command body** (per the product
decision: any shell). What exists is **classification + a gate**, not a
prohibition:

### 2.2 Risk classification

| Level | Examples | Handling |
|---|---|---|
| `low` | `ls`, `cat`, `grep`, read-only tools | runs automatically (audited) |
| `medium` | writing files, outbound `curl`, `chmod` | runs automatically + highlighted in the UI |
| `high` | `rm -rf`, `dd`, `mkfs`, `shutdown`, `sudo`, `curl \| sh`, fork bombs, bulk-exfil patterns | **requires user confirmation** in the UI before execution |

Classification is based on **static patterns** (heuristics, not a sandbox).
Honest caveat: classification can be evaded; it is a UX/audit layer, not a
guarantee.

### 2.3 Isolation & environment

- Commands run as the same user (no automatic elevation).
- `cwd` defaults to the task workspace; the absolute path is recorded.
- Timeout kills the whole process tree (child processes included).
- A clean env + allowlist; it does not inherit application-process secrets.
- **No sandbox guarantee** — documented: shell has the same access as the
  user running it in a terminal.

### 2.4 Audit (mandatory)

`audit/audit-YYYY-MM.jsonl` records: the full command, cwd, exit code,
duration, a hash of stdout, the risk classification, and the approver
identity (the user) when `high`.

## 2b. Layered resolution: native-first (decisions Q7–Q10)

The agent **must not** use `shell_run` for a task a native tool already
covers. The order is decided **in the gateway** (not the prompt — a prompt is
advice, not a guarantee).

```
tool call enters the gateway
   │
   ├─ 1. native tool available & args match? ──► run the native tool
   │
   ├─ 2. shell_run? command matches a native pattern? ─┬─ yes ──► REJECT + suggest native
   │                                                    └─ user override? ──► proceed (audited)
   │
   └─ 3. no native equivalent ──► shell_run runs (risk classification still applies)
```

**Mechanism (Q7): COMMAND-PATTERN matching, not just binary name.**
The gateway maps commands to known tasks, e.g.:

| Command pattern | Native equivalent | Action |
|---|---|---|
| `nmap`, `masscan`, `nc -z`, `nc -vz`, `hping` | `port_scan` / `discover_hosts` | reject + suggest native |
| `dirb`, `dirbuster`, `gobuster`, `feroxbuster`, `wfuzz` (dir mode), `ffuf` | `web_fuzz` | reject + suggest native |
| `dig axfr`, `host -l`, `nslookup` (zone transfer) | `dns_axfr` | reject + suggest native |
| plain `dig`/`nslookup`, `dnsrecon` | `dns_enum` | reject + suggest native |
| `curl -I` / `httpx` / `whatweb` (probe) | `http_probe` | reject + suggest native |
| `openssl s_client` (certificate) | `tls_inspect` | reject + suggest native |

Outside those patterns → `shell_run` runs normally (risk classification §2.2
still applies).

**Prerequisite: the `web_fuzz` row must be backed by a real native tool.**
It is (`03-TOOLS.md` §3.1d/S9). Every other row above points at a tool that
already exists, so this gate is safe to enforce. Had `web_fuzz` been left
for later, that row would have rejected `ffuf` and pointed the model at a
tool the gateway rejects as unknown — a loop, not a gate.

**Override (Q8): allowed, audited.** The user can force shell with an
explicit chat request ("use nmap directly") or a "force shell" UI toggle.
Overrides are recorded in the audit as a user decision.

**Legitimate `shell_run` use** (no native equivalent): ad-hoc commands the
user asks for, tooling we do not implement, system operations, pipelines, etc.

**External tools (Q9): ONLY through `shell_run` as plain commands.** No
structured adapter/parser; the "external tool wrapper" non-goal is not
revived. Accepted consequence: external tool output lands as a **text
artifact** and does **not** feed `task_results`, so it does **not** appear in
the HTML report or the ATT&CK matrix. For structured results, use a native
tool (e.g. `web_fuzz`).

## 3. Multi-agent runtime

### 3.1 Role model

```
                    ┌──────────────────┐
                    │   Orchestrator   │  (main agent, 1)
                    │  splits work,    │
                    │  picks workers,  │
                    │  merges results  │
                    └───────┬──────────┘
             spawn/assign   │   ▲ results
        ┌───────────┬────────┼────────┬───────────┐
        ▼           ▼        ▼        ▼           ▼
   ┌────────┐ ┌────────┐ ┌────────┐ … (up to 10 parallel workers)
   │Worker 1│ │Worker 2│ │Worker 3│        │   │
   │own ctx │ │own ctx │ │own ctx │        │   │
   └───┬────┘ └───┬────┘ └───┬────┘        │   │
       └──────────┴──────────┴─────────────┘   │
              mailbox between agents (send messages)
```

- **Orchestrator** = the existing main agent; it gains `spawn_agent`,
  `assign_task`, `collect`, `ask_agent` capabilities.
- **Worker** = an autonomous agent with its **own context & history**, the
  same toolset (registry), that runs a subtask and reports back.
- **Maximum 10 active workers** per turn; the rest queue.

### 3.2 Inter-agent communication

| Mechanism | Description |
|---|---|
| `agent_spawn(role, objective)` | create a worker + give it an initial objective |
| `agent_send(agent_id, text)` | direct message (mailbox, async) |
| `agent_ask(agent_id, question)` | synchronous call: send a question, wait for the answer (shipped name; the draft said `ask_agent`) |
| `broadcast(text)` | to all active workers |
| `agent_collect(agent_id)` | fetch a worker's final result |

The mailbox persists in the DB (`agent_messages`) so it survives restart;
every message is audited. The orchestrator can delegate sub-orchestration
(a worker may have its own workers) with a **total depth cap of 3** and a
total of 10 active agents.

### 3.3 Parallel execution & limits

- Workers run **concurrently** (one goroutine per agent); each agent loop has
  its own iteration cap.
- Hard caps: 10 active, depth 3, total tokens/turn accounted by the
  orchestrator, a per-worker timeout.
- Cancelling the orchestrator → cancels the whole tree (context propagation).
- If the provider limits concurrency, the runtime adapts (not a bug).

### 3.4 Data schema (new)

```sql
CREATE TABLE agents (
    id              TEXT PRIMARY KEY,   -- ag_01HX…
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    parent_id       TEXT REFERENCES agents(id),   -- tree
    role            TEXT NOT NULL,      -- orchestrator|worker
    objective       TEXT NOT NULL,
    status          TEXT NOT NULL,      -- idle|running|waiting|done|failed|canceled
    created_at      INTEGER NOT NULL,
    finished_at     INTEGER
);

CREATE TABLE agent_messages (
    id          TEXT PRIMARY KEY,
    from_agent  TEXT NOT NULL REFERENCES agents(id),
    to_agent    TEXT NOT NULL REFERENCES agents(id),
    kind        TEXT NOT NULL,          -- message|question|answer|result
    content     TEXT NOT NULL,
    created_at  INTEGER NOT NULL
);
```

### 3.5 Tool contract for multi-agent

Two internal operations (kind `utility`, but running in the runtime, not as a
task):

- `agentops` (stable names `agent_spawn`/`agent_send`/`agent_ask`/`agent_collect`)
  — manifested to the LLM as function calls, so the model decides when to
  parallelise and when to go synchronous.
- Clear separation: **agent orchestration is not task management**. A worker
  may call `port_scan` (a task), but spawning an agent is a runtime operation
  (no artifact of its own, except the final result).

## 4. UI impact

- **Agent tree view**: a panel of indented task cards per agent
  (orchestrator → worker), live status for each agent.
- **Shell task card**: command, exit code, stdout/stderr tail, an "Open
  terminal log" button; a risk badge (`high` in warning colour).
- **High-risk confirmation**: a modal — "This command is risky: `<cmd>` —
  run?" with deny/allow (the approver and time are recorded).
- **Inter-agent message thread** openable for audit.

## 5. Implementation order

0. **`web_fuzz` native tool** — done, and deliberately first: the §2b table
   below cannot be enforced while that row points at a missing tool.
1. **M-1: shell tool + audit + risk classification + confirmation gate.**
   Process-tree kill lands here, not in M-4 (§5 note). **Done.**
2. **M-1b: native-first redirection (§2b).** **Done** — see §5b.
3. **M-2: agent runtime — basic spawn (1 worker) + mailbox + collect.**
   **Done** — see §5c.
4. **M-3: parallel orchestrator (up to 10) + tree view + cancel tree.**
   **Done** — see §5d.
5. **M-4: shell env allowlist + reports include the shell trace.**
   **Done** — the env allowlist landed early with M-1 (shipping a shell
   that inherits the app's API keys is not shippable); the report wiring
   is §5e.

Process-tree timeout is **not** in M-4: by the time M-3 runs 10 concurrent
workers, a shell tool that leaves child processes behind on cancel is a
denial-of-service against the user's own machine. `Setpgid` +
`Kill(-pgid)` ships with the first `exec` in M-1.

## 5a. M-1 as built

Decisions taken while implementing, recorded so M-2 does not re-litigate them:

| Decision | Why |
|---|---|
| Unknown commands classify as `medium`, **not** `low` | §2.2 defines `low` as "read-only tools". Defaulting unknown to `low` hides commands from the UI highlight and leaves `high` as the only boundary. `medium` still auto-runs, so there is no usability cost. |
| Credential-store reads are `high` (`/etc/shadow`, private keys, `.aws/credentials`, `.kube/config`, `.netrc`, `.pgpass`, `.env`) | Account takeover is the primary abuse path; reading these is not a read-only utility use. |
| `rm -rf` outside the workspace is `high`; the gate cannot check paths | The classifier is static. Path-sensitive judgement belongs to the user who reads the command in the modal, not to a regex. |
| Env `PATH=`/`HOME=`/`USERPROFILE=` override forces `high` even for a benign command | Overriding `PATH` is the standard way to get an unreviewed binary to execute under the guise of a known command. |
| Gate lives on `registry.Tool.Gate`, evaluated in the gateway | One place, so no code path can execute a high-risk tool without approval. Verified by a mutation test. |
| A pending task does **not** block the agent turn | `TaskSummary` waits for a terminal task; waiting would freeze the turn for the 5-minute approval timeout. The turn returns immediately and tells the model to explain the gate to the user. |
| Approval auto-denies after 5 minutes | "No decision" must mean "no", not "run later". |
| Log lines capped at 500/stream, artifacts uncapped | A command spewing output must not be able to exhaust app RAM. Full output still lands in `stdout.txt`. |
| Output streamed via `io.MultiWriter`, assigned **before** `Start` | `os/exec` snapshots `Stdout` at `Start`; assigning afterwards silently discards all child output to `/dev/null`. `cmd.Wait` waits for the internal copy goroutine, so no extra synchronisation is needed. |

## 5b. M-1b as built

`internal/nativefirst` holds the §2b table as data; `registry.Tool.NativeFirst`
exposes it; the gateway applies it.

| Decision | Reason |
|---|---|
| Matching lives in the tool, not the gateway (`Tool.NativeFirst` hook) | Same rule as `Gate`: the gateway must not know what a dangerous command is, and must not own the command→tool table either |
| Only the **first command** and only **argv[0]** (basename) are inspected | `echo nmap` is not nmap; `find / -name ffuf` is not ffuf. Prevents the obvious false positives |
| Compound commands (`\|`, `&&`, `\|\|`, `;`, `<`, `>`, `$(`, backtick, `&`, newline) always fall through | `curl -I x \| grep nginx` is legitimate shell work that no single native tool expresses. Being strict here would push users to disable the gate, so this layer is loose and §2.2 risk classification stays strict |
| Rules are ordered, most specific first (`dig axfr` before `dig`) | Both rules match `dig axfr`; without ordering `dns_axfr` would be dead code |
| `nc` needs `-z` (any cluster: `-z`, `-vz`, `-zw`); `curl` needs `-I`/`--head` and no body/output flags | Those exact commands are the ones a native tool replaces. `nc host 9000` opens a connection and `curl -X POST` is a request, not a probe — neither becomes a better native call |
| `openssl s_client` requires `-showcerts`/`-servername`/`-brief` | `-connect` alone is a TLS handshake, not certificate inspection |
| Override is a **user-only** setting `shell.force_native_bypass`, audited as `shell.native_override` | No tool can write it, so the model cannot disable the gate itself. Default **off**: without an explicit setting, redirection applies |
| Override bypasses only redirection, never §2.2 risk classification | `sudo -n true` with the override on is still `pending_confirmation` |
| Native-first runs **before** the confirmation gate | Asking the user to approve a command that should never run is a wasted consent prompt |
| Settings values are JSON-encoded (`"true"` with quotes) and must be JSON-parsed | `saveSettings()` sends `JSON.stringify`; a naive raw comparison would store the toggle and never honour it |
| `TargetTools()` derives the expected tool list from the rules themselves | A hardcoded list in the test drifts; a typo'd tool name would send the model to a tool the gateway rejects as unknown — the loop §2b warns about |

Test coverage: `internal/nativefirst` (table, false positives, ordering,
basename, case), `internal/tools` (hook wiring, gate independence,
`TargetTools` ⊆ registry), `internal/gateway` (reject+suggest, override
end-to-end via the JSON form the UI actually writes, default-off, fallthrough).

Mutation-verified — each of these fails the suite if reintroduced:
disabling the hook, making the override always-on, removing the compound
exemption, and removing JSON parsing of the setting.

## 5c. M-2 as built

Basic spawn: one worker, persisted mailbox, `collect`. Parallel orchestrator,
tree view, `ask_agent`/`broadcast`, and cancel-tree stay in M-3.

`agent_spawn` / `agent_send` / `agent_collect` are dynamic manifests resolved
through `gateway.AgentOp`, not `tools.RegisterAll()`. They create no task:
§3.5 orkestrasi is not task management.

| Decision | Reason |
|---|---|
| Worker gets its **own** conversation, but its tools run against the **parent** conversation | The worker needs its own LLM history so a 12-step subtask does not flood the user's context. But its findings must land in the user's report and ATT&CK matrix. Verified by mutation: pointing tool execution at the worker's own conversation makes worker results disappear from the report while the worker still "succeeds" |
| Tool-result `ListChildAgents` also counts children | The M-3 tree view needs `ListAgentsByConversation`; adding it for the tree rather than for the test avoids a test-only store API |
| Mailbox drained at worker **iteration start** | A message must be part of the LLM context for the step that reacts to it. Draining after the model call would let it sit unread for a whole iteration |
| Messages are read once, no repeat, own result skipped | Re-reading context each iteration makes the model loop on stale instructions; a worker reading its own result tries to collect itself |
| Active cap counts *all* unfinished agents (orchestrators included) and subtracts one | The running orchestrator is itself an agent row. Forgetting that makes `MaxConcurrentWorkers = 1` reject the very first spawn |
| Recovery cancels **every** unfinished agent, orchestrators included | A crashed orchestrator never reaches `endTurn`, so its row stays `running` forever. Because the active cap counts it, one orphan permanently exhausts that conversation's worker budget — the user cannot spawn again until the chat is deleted. Restart is idempotent: terminal agents are untouched |
| `finishWorker` writes the result **before** marking the worker terminal | The reverse order leaves a window where the worker is `done` but its mailbox is empty; `collect` in that window reports "worker finished without writing a result", a false failure. Order the writes so terminal ⇒ result already visible |
| If the result cannot be persisted, the worker is marked **failed** | Reporting `done` when the report was lost hides a real failure from the parent |
| `runWorker` treats a loop error as **failed**, not `done` | A worker whose stream dies mid-way would otherwise be reported `done` with the error string as its report; the parent would collect that and conclude the work succeeded |
| Partial LLM output survives a mid-stream failure | Text already shown to the user must not vanish from history. `readSSE` now returns the partial result alongside its error instead of discarding it |
| Only the **last** retry's partial is kept | Retry replays the stream from the beginning, so accumulating partials across attempts duplicates the text — a longer report with repeated findings, which the parent may then miscount |
| `agent.result` audited explicitly | The gateway only audits tool calls, and a worker result is written from a background goroutine that never passes through it. Without the hook the trail shows "spawn" but not what the worker found. Report bodies are stored as count + sha256 + preview, per PLAN/07 §5 |
| `gateway.record` tolerates a nil recorder | `New` accepts nil and many tests pass nil. A nil-deref panic in the audit path contradicts "audit failure never stops a scan" |
| `*agent.Runtime` satisfies `gateway.AgentOp` directly | The gateway takes the interface rather than importing `agent` (that would be a cycle). The bridge in `main.go` only added a layer; `var _ gateway.AgentOp = (*Runtime)(nil)` pins the signature |

**Known gap, deliberately not "fixed":** a polling test for the
terminal-before-result ordering was written and **deleted**. It passed against
the buggy ordering (the SQLite window is microseconds), so it guarded nothing
while appearing to. The invariant is documented at `finishWorker` and covered
deterministically by `TestTerminalStatusNeverPrecedesResult`, which checks the
boundary state rather than racing for the window.

**Still M-3, not claimed here:** worker calls would parent to the turn's
orchestrator, not to the calling worker — there is no per-worker turn context
yet. With the active cap at 1 no nested spawn can happen anyway. Depth is
therefore enforced and tested at `checkCaps`, but sub-orchestration does not
function yet.

Test coverage: `internal/store` (CRUD, status-fill-once, active count, depth,
depth cycle, child order, mailbox order/limit/isolation, `WorkerResult`
direction, cascade delete), `internal/agent` (spawn tree shape, parent-report
invariance, worker tool loop, manifest exposure, mailbox read/no-repeat/own-
result/persistence, active cap, `checkCaps` naming the right limit, worker
failure freeing the budget, terminal-before-result, running-worker collect,
recovery + budget release, every message audited), `internal/llm` (partial on
truncated stream, no duplication across retry, deltas still delivered).

Mutation-verified — each of these fails the suite if reintroduced: worker task
pointing at its own conversation, `RecordAgentEvent` no-op, `runWorker` not
handling `out.err`, partial results accumulating across retries, partial
discarded on truncation, recovery skipping orchestrators, terminal status
preceding the result.

## 5d. M-3 as built

Parallel orchestrator: `MaxConcurrentWorkers` 1 → 10, per-worker turn
context, `agent_ask`/`broadcast`, cancel-tree, tree UI.

| Decision | Reason |
|---|---|
| Caller identity travels in **ctx**, not a global (`internal/agent/caller.go`) | M-2 read the caller from `r.curOrchID` — a single global. With 10 workers calling ops concurrently, two simultaneous spawns would overwrite each other's parent. Identity is request-scoped data; `context.Value` is the Go-shaped answer. Tool params are validated by the gateway (unknown names rejected), so it cannot leak as a tool parameter either. |
| Loop wraps its exec ctx ONCE with the caller identity (`loopSpec.agentID`) | Every tool call in a loop belongs to the same agent; wrapping per-`Execute` would re-derive it per step for no benefit. |
| Cap check + insert made atomic by `spawnMu` | Two spawns reading "active = 9" at the same microsecond both pass and the cap becomes 11. A cap that a race can break is not a cap. Spawn frequency is negligible next to LLM latency, so the mutex is never a bottleneck. |
| Worker lifecycle by **parent row's role**: orchestrator caller → `WithoutCancel`, worker caller → inherit ctx | Worker-outlives-turn is a real requirement (the model may forget to `collect` and answer; the user asks later — the mailbox is persistent), but a *sub*-tree must die with its parent or cancel-tree is defeated. The discriminator cannot be "has caller identity" (orchestrators have one since M-3), and it cannot be a flag threaded through the loop — the DB row is the source of truth. |
| Invariant: **a worker's subtree never outlives the worker's loop** | The `defer cancel()` in `runWorker` kills still-running children when the parent's loop ends — by finishing, cancel, timeout, or panic. A parent's report cannot contain results it never collected, so children running past it burn tokens nobody will ever read: the runaway case §6 guards against. The worker system prompt warns the model to collect children before finishing. Verified by `TestWorkerFinishCancelsRunningChildren`. |
| `agent_ask` = question row + poll the mailbox for a later message from the target | No new state table: the mailbox is the transport, ask is a read pattern over it. Stops early when the target goes terminal without answering (waiting 90 s for a dead agent is an expensive polite fiction), and honors ctx cancellation so Stop/cancel-tree unblocks it (§6: "the mailbox never blocks totally"). |
| `broadcast` skips terminal agents and the sender | A terminal agent's mailbox is never read again — rows delivered there are dead weight. Self-delivery would make a worker read its own instruction back. |
| Orchestrator drains its mailbox too | Results arriving while the turn is still open enter the model's context without one `agent_collect` per worker, and worker questions via `agent_ask` actually get seen. Same cursor mechanism as workers. |
| Stop = `turnCancel` **plus** explicit cancel of every live worker in the conversation (`StopTurn`) | The turn→worker chain is deliberately cut (`WithoutCancel`), so context propagation alone cannot stop orchestrator-level workers. Stop is the one operation that must reach them all. |
| `persistPartial`/`failTurn` run under `WithoutCancel` | The most common cause of a stopped loop is Stop itself; writing history with a canceled ctx discards the partial content exactly when the user asked to stop. Found by `TestStopTurnCancelsWorkers`. |
| Result messages are no longer skipped wholesale by the drain — only **own** results | A sub-orchestrator's mailbox legitimately holds its children's `result` rows; skipping all results hid sub-reports from the parent worker. Own results are still skipped (a worker reading its own report is a useless loop). |
| Gateway `isAgentOp` stays a hardcoded list, guarded by `TestAgentOpNamesAreRecognised` | The gateway cannot import `agent` (cycle). The test pins the list against `AgentOpTools()` so a new op without a gateway entry fails CI instead of surfacing as "unknown tool" at runtime — the multi-agent flavor of the §2b loop. |
| Tree UI reads `ListAgentsByConversation`, updates via `agent:update` events (full row per transition) | Frequency is one event per status transition — low; sending the full row keeps the UI free of join logic. Events for other conversations are ignored by the store, so two windows don't bleed into each other. |

Not done in M-3, deliberate: an inter-agent message-thread viewer (§4 last
bullet) — the data is in `agent_messages` and the tree UI already exposes
agent state; the thread view is a read-only surface that can follow in a
polish pass without schema changes.

Test coverage: `internal/agent/m3_test.go` (drift test gateway↔manifests,
nested spawn parenting, parallel spawn with a barrier proving true
concurrency, 20-way concurrent spawn respecting the cap exactly, cancel-tree
including terminal-reject, Stop-turn with partial-history preservation,
`agent_ask` round-trip + terminal-target + self-ask, broadcast reach +
self/terminal skip, `resolveCaller` precedence, gateway dispatch), updated
M-2 cap tests to the new constant.

Mutation-verified — each of these fails the suite if reintroduced: caller
identity falling back to `turnCtx` (nested spawn mis-parents), worker-path
`WithoutCancel` (subtree survives cancel; both cancel tests fail), removed
`spawnMu` (20-way spawn exceeds the cap deterministically under `-count`),
`isAgentOp` missing `agent_ask`/`broadcast` (drift + dispatch tests fail).

## 5e. M-4 as built

Shell trace in reports. (The env allowlist half of M-4 was already §5a's
clean-env work; nothing more was needed there.)

| Decision | Reason |
|---|---|
| Trace sources: `command.meta.json` + `stdout.txt`/`stderr.txt` read from disk, counters only as fallback | The report package is self-contained by design (screenshots are already embedded from disk — same pattern). `meta.json` carries risk/cwd/killed that never reach `tasks` counters; a report that dropped a shell task because its meta is missing would hide the trace exactly when something went wrong, so the fallback chain is meta → gate level (`high` only) → `unknown`. |
| Tails embed the LAST 2048 bytes, and the truncation is disclosed ("last N of M bytes") | Errors land at the end of output; heads are boilerplate. Silent truncation in a report is a lie of omission — the label names both the embedded and the full size. |
| Tail size comes from `os.Stat`, not the `stdout_bytes` counter | The counter is written at task time and can go stale relative to the file; the label must describe the bytes actually embedded. |
| The §1 non-determinism note is rendered verbatim in both the per-task section and the conversation summary table | "Native tools stay deterministic; shell does not — stated explicitly in reports" was a promise, not a footnote; a reader must not treat a shell command as a reproducible procedure. |
| Gate decision (`approved`/`denied`/`pending`) shown next to the command | §2.4 records the approver; the report is where that record becomes visible. A denied command is also part of the trace — rejected commands explain why nothing ran. |
| Command and tails are HTML-escaped | The command comes from the model; without escaping, an exported HTML report becomes a second injection vector (`<script>` in a command must render as text). |
| Aggregate table only when shell tasks exist; native tools get no trace section | An empty section is noise that trains readers to skip sections — the section must mean "shell ran here". |

Test coverage: `internal/report/report_test.go` — per-task trace rendering
(command, exit, risk+reason, gate decision, resolved binary, tails),
tail truncation at the byte level with disclosure, conversation-level
aggregate (position before the first task section, shell-only rows),
absence for native tools / shell-less reports, HTML escaping of
model-controlled commands, and the meta-missing fallback chain.

Mutation-verified — neutering either renderer fails four tests at once.

## 6. Risks & mitigations



| Risk | Impact | Mitigation |
|---|---|---|
| Shell violates the §0 limits | High | Limits stay in force; audit; high-risk gate; documentation |
| App becomes a generic shell agent with no differentiator | Medium | Keep the strengths: reporting, ATT&CK mapping, detection rating, native tools |
| Runaway multi-agent (cost/latency) | High | Cap 10 active, depth 3, token budget, cancel tree |
| Risk classification evaded | Medium | Accepted as a UX boundary, not a control; the audit is the guarantee |
| Workers deadlocking on each other | Medium | `ask_agent` with a timeout; the mailbox never blocks totally |

## 7. Decisions

| # | Decision | Reason |
|---|---|---|
| Q1 | Any shell allowed, audited + risk-gated | Product requirement (shell agent) |
| Q2 | The "no free shell" non-goal is revised | Follows Q1 |
| Q3 | No sandbox claim; isolation = the invoking user | Honest about the security boundary |
| Q4 | Orchestrator + up to 10 workers, depth 3 | Cost & latency control |
| Q5 | Mailbox persisted in the DB; every message audited | Survives restart, auditable |
| Q6 | `10-ALLINONE-TOOLKIT.md` §0 limits remain | Legal & ethical |
| Q7 | Native-first enforced in the gateway, matching COMMAND PATTERNS | A prompt is not a guarantee; deterministic & audited |
| Q8 | User override allowed, audited | Flexibility without a silent loophole |
| Q9 | External tools only via `shell_run` (no adapters) | Does not revive the "external tool wrapper" non-goal; results do not enter the report (accepted) |
| Q10 | `web_fuzz` becomes a native tool (`10` M-C) | The common directory-fuzzing case must have structured results |
