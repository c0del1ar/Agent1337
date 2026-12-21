-- 0017_runs: additive Agent Run projection contract (UX architecture Phase 0).
--
-- A Run is an additive projection/identity for an execution episode. It does
-- not introduce a new orchestration runtime: existing agent/task/message rows
-- remain authoritative and may link to a run through nullable run_id columns.
-- Legacy rows keep NULL/'' run_id and remain fully readable.
--
-- Statuses: planning | executing | waiting_approval | pausing | paused |
-- canceling | completed | capped | failed | canceled. There is deliberately
-- no `queued` Run status; queued chat messages stay in the chat queue.
CREATE TABLE runs (
    id                    TEXT PRIMARY KEY,  -- run_01HX…
    conversation_id       TEXT REFERENCES conversations(id) ON DELETE SET NULL,
    project_id            TEXT NOT NULL DEFAULT '',
    trigger               TEXT NOT NULL DEFAULT '', -- user_message | playbook | gate_resume | continuation | retry
    parent_run_id         TEXT,              -- resumed/continued/retried run link
    initiating_message_id TEXT,
    playbook_id           TEXT,
    resumed_task_id       TEXT,              -- late approval gate_resume link
    status                TEXT NOT NULL,     -- planning|executing|waiting_approval|pausing|paused|canceling|completed|capped|failed|canceled
    error_kind            TEXT NOT NULL DEFAULT '',
    outcome_json          TEXT NOT NULL DEFAULT '{}',
    created_at            INTEGER NOT NULL,
    started_at            INTEGER,
    finished_at           INTEGER
);

CREATE INDEX idx_runs_project ON runs(project_id, created_at DESC);
CREATE INDEX idx_runs_conv    ON runs(conversation_id, created_at DESC);
CREATE INDEX idx_runs_status  ON runs(status);
CREATE INDEX idx_runs_parent  ON runs(parent_run_id);

ALTER TABLE messages ADD COLUMN run_id TEXT;
ALTER TABLE tasks    ADD COLUMN run_id TEXT;
ALTER TABLE agents   ADD COLUMN run_id TEXT;

CREATE INDEX idx_messages_run ON messages(run_id);
CREATE INDEX idx_tasks_run    ON tasks(run_id);
CREATE INDEX idx_agents_run   ON agents(run_id);
