-- 0020_run_runtime: Phase 3 Run lifecycle runtime persistence.
--
-- Additive to the Phase 0 Run projection contract (0017). A Run remains an
-- execution-attempt identity linked to the existing runtime/tasks/agents;
-- these columns and the event table store only runtime metadata needed to
-- observe and recover executions. No raw tool params, traffic bodies, or
-- evidence content belong here.
ALTER TABLE runs ADD COLUMN pending_gate_count INTEGER NOT NULL DEFAULT 0;

CREATE TABLE run_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    run_id      TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL,
    label       TEXT NOT NULL,
    task_id     TEXT NOT NULL DEFAULT '',
    agent_id    TEXT NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    detail_json TEXT NOT NULL DEFAULT '{}'
);

CREATE INDEX idx_run_events_run ON run_events(run_id, id);
CREATE INDEX idx_runs_trigger ON runs(trigger);
CREATE INDEX idx_runs_parent_lookup ON runs(parent_run_id, created_at DESC);
