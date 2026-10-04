# 06 — Data Model & Storage

> Draft v1.1 · 2026-10-01 · Updated 2026-10-02

## 1. Principles

- **SQLite** for structured data the UI queries (conversations, messages,
  tasks, results, artifacts, agents, audit).
- **Filesystem** for large content (scan artifacts, task logs, attachments).
- All paths live under **one workspace root** the user can move.
- Schema is versioned via migrations; a single `app.db`.

## 2. Workspace layout

```
~/Agent1337/                        ← workspace root (configurable)
├── app.db                          ← main SQLite DB
├── app.db.bak                      ← pre-migration backup
├── audit/
│   └── audit-2026-10.jsonl         ← append-only, per month
├── Attachments/
│   └── 2026-10/
│       └── a_01HX…/targets.txt     ← copy of the user file (immutable)
└── Results/
    └── 2026-10-01/
        ├── t_01HX…/                ← one folder per task
        │   ├── summary.json
        │   ├── open-ports.txt
        │   ├── open-ports.jsonl
        │   └── task.log
        └── t_01HX….tmp/            ← in-progress (renamed on completion)
```

- The task folder name = task ID (ULID) → sortable + unique + filesystem-safe.
- `.txt` artifacts are human-readable, `.jsonl` are machine-readable — both
  are always written so output stays compatible with the old CLI workflow.
- Attachments are copied into the workspace (not referenced in place) so
  results stay reproducible if the user deletes the source file.
- Shell tasks (`shell_run`) write `stdout.txt`, `stderr.txt`,
  `command.meta.json` into the same per-task folder (`11-SHELL-AND-MULTIAGENT.md`).

## 3. SQLite schema

```sql
-- ============ conversations & messages ============
CREATE TABLE conversations (
    id          TEXT PRIMARY KEY,          -- c_01HX…
    title       TEXT NOT NULL,            -- auto from the first message
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);

CREATE TABLE messages (
    id              TEXT PRIMARY KEY,      -- m_01HX…
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    role            TEXT NOT NULL,         -- user | assistant | system_error
    content         TEXT NOT NULL,         -- markdown
    tool_calls      TEXT,                  -- JSON: [{id,name,args}] (assistant)
    tool_results    TEXT,                  -- JSON: [{id,status,summary,…}]
    attachments     TEXT,                  -- JSON: [attachment_id]
    created_at      INTEGER NOT NULL
);
CREATE INDEX idx_messages_conv ON messages(conversation_id, created_at);

-- ============ attachments ============
CREATE TABLE attachments (
    id          TEXT PRIMARY KEY,          -- a_01HX…
    filename    TEXT NOT NULL,
    path        TEXT NOT NULL,             -- absolute, in the workspace
    sha256      TEXT NOT NULL,
    size_bytes  INTEGER NOT NULL,
    line_count  INTEGER,
    created_at  INTEGER NOT NULL
);

-- ============ tasks ============
CREATE TABLE tasks (
    id              TEXT PRIMARY KEY,      -- t_01HX…
    conversation_id TEXT REFERENCES conversations(id) ON DELETE SET NULL,
    tool            TEXT NOT NULL,         -- port_scan | shell_run | …
    tool_version    TEXT NOT NULL,
    status          TEXT NOT NULL,         -- queued|running|canceling|
                                           -- completed|completed_with_errors|
                                           -- failed|canceled
    fail_reason     TEXT,                  -- interrupted|disk|tool|timeout
    params          TEXT NOT NULL,         -- JSON snapshot, post-validation
    workdir         TEXT NOT NULL,
    created_at      INTEGER NOT NULL,
    started_at      INTEGER,
    finished_at     INTEGER,
    detection       TEXT NOT NULL DEFAULT '',   -- ''|detected|not_detected|unknown
    detection_note  TEXT NOT NULL DEFAULT '',
    detection_rule  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_tasks_conv ON tasks(conversation_id);
CREATE INDEX idx_tasks_status ON tasks(status);

CREATE TABLE task_counters (
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    key     TEXT NOT NULL,                 -- targets|open|errors|…
    value   INTEGER NOT NULL,
    PRIMARY KEY (task_id, key)
);

-- per-row scanner results (used by the UI Results table)
CREATE TABLE task_results (
    task_id     TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    seq         INTEGER NOT NULL,
    target      TEXT NOT NULL,             -- ip / host / url
    port        INTEGER,
    state       TEXT NOT NULL,             -- open|closed|live|error|…
    detail      TEXT,                      -- service / primary finding
    extra       TEXT,                      -- JSON, tool-specific columns
    dur_ms      INTEGER,
    PRIMARY KEY (task_id, seq)
);
CREATE INDEX idx_results_task_state ON task_results(task_id, state);

CREATE TABLE task_logs (
    task_id  TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    seq      INTEGER NOT NULL,
    ts       INTEGER NOT NULL,
    level    TEXT NOT NULL,                -- debug|info|warn|error
    msg      TEXT NOT NULL
);
CREATE INDEX idx_logs_task ON task_logs(task_id, seq);
-- note: old log rows are pruned (see §5)

CREATE TABLE artifacts (
    id          TEXT PRIMARY KEY,          -- f_01HX…
    task_id     TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,             -- open-ports.txt
    path        TEXT NOT NULL,             -- absolute
    kind        TEXT NOT NULL,             -- text|jsonl|log|summary|image|binary
    size_bytes  INTEGER NOT NULL,
    entries     INTEGER,                   -- number of entry rows
    created_at  INTEGER NOT NULL
);
CREATE INDEX idx_artifacts_task ON artifacts(task_id);

-- ============ multi-agent (PLAN/11) ============
CREATE TABLE agents (
    id              TEXT PRIMARY KEY,      -- ag_01HX…
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    parent_id       TEXT REFERENCES agents(id),   -- tree
    role            TEXT NOT NULL,         -- orchestrator|worker
    objective       TEXT NOT NULL,
    status          TEXT NOT NULL,         -- idle|running|waiting|done|failed|canceled
    created_at      INTEGER NOT NULL,
    finished_at     INTEGER
);
CREATE INDEX idx_agents_conv ON agents(conversation_id, created_at);

CREATE TABLE agent_messages (
    id          TEXT PRIMARY KEY,
    from_agent  TEXT NOT NULL REFERENCES agents(id),
    to_agent    TEXT NOT NULL REFERENCES agents(id),
    kind        TEXT NOT NULL,             -- message|question|answer|result
    content     TEXT NOT NULL,
    created_at  INTEGER NOT NULL
);
CREATE INDEX idx_agent_msgs ON agent_messages(to_agent, created_at);

-- ============ settings ============
CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL                    -- JSON; never for secrets beyond
                                           -- the documented local provider key
);

-- ============ audit ============
CREATE TABLE audit (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    ts      INTEGER NOT NULL,
    event   TEXT NOT NULL,                 -- tool.invoke|tool.reject|shell.run|…
    tool    TEXT,
    task_id TEXT,
    detail  TEXT NOT NULL,                 -- JSON: args, decision, etc.
    outcome TEXT NOT NULL                  -- ok|rejected|error
);
CREATE INDEX idx_audit_ts ON audit(ts);
```

There is no user/target-credential table. The removed `scope` table
(`07-SECURITY.md` S9) no longer exists; migrations 0001/0002/0003 are the
current chain.

## 4. Key relations

```
conversations 1───n messages
conversations 1───n tasks
conversations 1───n agents
agents        1───n agents            (parent/child tree)
agents        1───n agent_messages    (mailbox)
tasks         1───n task_results / task_logs / artifacts / task_counters
attachments   n───n messages          (via messages.attachments JSON)
audit         (standalone, append-only)
```

Deleting a conversation → cascades messages; tasks keep their rows
(`conversation_id` is SET NULL) and **artifact files stay on disk**. True
orphans — task workdirs with no row at all (crash before the row was
written, rebuilt DB) — are removed by the housekeeping sweep (§5), which
never touches a folder whose task row still exists.

## 5. Retention & housekeeping

| Data | Retention |
|---|---|
| `task_logs` in DB | Prune > 7 days (the `task.log` file stays complete) |
| In-memory ring buffer | 10k lines (see `04-TASK-MANAGER.md` §9) |
| Audit JSONL | Forever (small) — the user can export it |
| `task_results` | Forever (until the conversation is deleted) |
| `.tmp` folders | Removed on the next startup |
| `app.db.bak` | Overwritten on each migration |

Housekeeping runs while idle (app start + every 24 hours). Shipped
(2026-10-04, `internal/housekeeping`): task_logs prune + Results orphan
sweep (workdir without a task row), launched from `app.startup`.

## 5b. JSON shapes (internal contract)

```jsonc
// messages.tool_calls
[{"id":"call_1","name":"port_scan","args":{"targets":"att:a_01…","ports":"top1000"}}]

// messages.tool_results
[{"id":"call_1","status":"ok","task_id":"t_01…","summary":{"counters":{"hosts":38,"open_ports":87}},"artifacts":[{"name":"open-ports.txt","entries":87}]}]

// tasks.params (post-validation snapshot)
{"targets":["10.10.0.1","…"],"ports":"top1000","concurrency":64}

// artifacts kind="jsonl" → task_results.extra
{"banner":"OpenSSH 8.9","service":"ssh"}

// agent_messages.kind="question"
{"from_agent":"ag_orch","to_agent":"ag_w1","kind":"question","content":"did the scan reach the DB host?"}
```

## 6. Result storage flow

```
Tool Run() finishes
  → task_results: batch insert 500 (from the aggregator)
  → task_counters: final upsert
  → artifact files: write .txt + .jsonl into the workdir
  → artifacts table: insert refs
  → summary.json: write the final SummarySpec
  → tasks.status: terminal + finished_at
  → event task:status
```

This ordering keeps **artifacts and results always consistent** if a crash
happens midway: a `.tmp` folder + a non-terminal DB status is the
recoverable-failure signal for `recover.go`.

## 7. Migrations

- The `internal/store/migrations/` folder holds `0001_init.sql`, `0002_…sql`, …
- Runner: the `user_version` pragma; each migration is a single transaction.
- **Pre-migration: copy `app.db` → `app.db.bak`** automatically.
- Migrations must not delete data; only add columns/tables (SQLite
  `ALTER TABLE ADD COLUMN`), or create a new table + copy.

## 8. Decisions

| # | Decision | Reason |
|---|---|---|
| D1 | SQLite + artifacts on the filesystem | Fast UI queries; large files stay flexible |
| D2 | Dual `.txt` + `.jsonl` artifacts | Compatible with old CLI habits + machine-readable |
| D3 | Attachments copied into the workspace | Reproducibility; independent of the source file |
| D4 | ULID for all IDs | Sortable, unique, filesystem-safe |
| D5 | DB logs pruned, log files complete | Slim DB; investigation still possible from files |
| D6 | No target credentials stored | Reduces risk surface & MVP complexity |
| D7 | Agents + mailbox persisted in SQLite | Survives restart; every message is auditable (PLAN/11) |
