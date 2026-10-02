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
| `spawn_agent(role, objective)` | create a worker + give it an initial objective |
| `send_message(agent_id, text)` | direct message (mailbox, async) |
| `ask_agent(agent_id, question)` | synchronous call: send a question, wait for the answer |
| `broadcast(text)` | to all active workers |
| `collect(agent_id)` | fetch a worker's final result |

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

1. **M-1: shell tool + audit + risk classification + confirmation gate.**
2. **M-2: agent runtime — basic spawn (1 worker) + mailbox + collect.**
3. **M-3: parallel orchestrator (up to 10) + tree view + cancel tree.**
4. **M-4: shell hardening (process-tree timeout, env allowlist) + reports
   include the shell trace.**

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
