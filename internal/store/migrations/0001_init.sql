-- 0001_init: skema awal Agent1337 (PLAN 06-DATA-MODEL.md §3).

-- ============ percakapan & pesan ============
CREATE TABLE conversations (
    id          TEXT PRIMARY KEY,          -- c_01HX…
    title       TEXT NOT NULL,             -- auto dari pesan pertama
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

-- ============ attachment ============
CREATE TABLE attachments (
    id          TEXT PRIMARY KEY,          -- a_01HX…
    filename    TEXT NOT NULL,
    path        TEXT NOT NULL,             -- absolut di workspace
    sha256      TEXT NOT NULL,
    size_bytes  INTEGER NOT NULL,
    line_count  INTEGER,
    created_at  INTEGER NOT NULL
);

-- ============ task ============
CREATE TABLE tasks (
    id              TEXT PRIMARY KEY,      -- t_01HX…
    conversation_id TEXT REFERENCES conversations(id) ON DELETE SET NULL,
    tool            TEXT NOT NULL,         -- port_scan
    tool_version    TEXT NOT NULL,
    status          TEXT NOT NULL,         -- queued|running|canceling|
                                           -- completed|completed_with_errors|
                                           -- failed|canceled
    fail_reason     TEXT,                  -- interrupted|disk|tool|timeout
    params          TEXT NOT NULL,         -- JSON snapshot pasca-validasi
    workdir         TEXT NOT NULL,
    created_at      INTEGER NOT NULL,
    started_at      INTEGER,
    finished_at     INTEGER
);
CREATE INDEX idx_tasks_conv ON tasks(conversation_id);
CREATE INDEX idx_tasks_status ON tasks(status);

CREATE TABLE task_counters (
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    key     TEXT NOT NULL,                 -- targets|open|errors|…
    value   INTEGER NOT NULL,
    PRIMARY KEY (task_id, key)
);

-- hasil per-baris scanner (dipakai tabel Results UI)
CREATE TABLE task_results (
    task_id     TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    seq         INTEGER NOT NULL,
    target      TEXT NOT NULL,             -- ip / host / url
    port        INTEGER,
    state       TEXT NOT NULL,             -- open|closed|live|error|…
    detail      TEXT,                      -- service / finding utama
    extra       TEXT,                      -- JSON kolom tool-specific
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

CREATE TABLE artifacts (
    id          TEXT PRIMARY KEY,          -- f_01HX…
    task_id     TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,             -- open-ports.txt
    path        TEXT NOT NULL,             -- absolut
    kind        TEXT NOT NULL,             -- text|jsonl|log|summary
    size_bytes  INTEGER NOT NULL,
    entries     INTEGER,                   -- jumlah baris entri
    created_at  INTEGER NOT NULL
);
CREATE INDEX idx_artifacts_task ON artifacts(task_id);

-- ============ scope & settings ============
CREATE TABLE scope (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    cidr        TEXT NOT NULL UNIQUE,
    added_at    INTEGER NOT NULL
);

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL                    -- JSON; tidak untuk rahasia
);

-- ============ audit ============
CREATE TABLE audit (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    ts      INTEGER NOT NULL,
    event   TEXT NOT NULL,                 -- tool.invoke|tool.reject|…
    tool    TEXT,
    task_id TEXT,
    detail  TEXT NOT NULL,                 -- JSON: args, decision, dst.
    outcome TEXT NOT NULL                  -- ok|rejected|error
);
CREATE INDEX idx_audit_ts ON audit(ts);
