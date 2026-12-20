-- 0012_traffic: rekaman lalu lintas HTTP(S) hasil proxy capture per
-- proyek + tautan temuan → flow (evidence refs traffic:<flow_id>).
--
-- Body disimpan terpotong (batas capture di internal/proxy); sha256
-- selalu dihitung dari body penuh supaya replay/dedup bisa dicocokkan
-- tanpa menyimpan payload raksasa.
CREATE TABLE traffic_flows (
    id               TEXT PRIMARY KEY,       -- tf_01HX…
    project_id       TEXT NOT NULL,          -- ws_01HX…
    conversation_id  TEXT,
    source           TEXT NOT NULL DEFAULT 'proxy', -- proxy|replay
    method           TEXT NOT NULL,
    url              TEXT NOT NULL,
    host             TEXT NOT NULL,
    scheme           TEXT,
    req_headers      TEXT,                   -- JSON object
    req_body         TEXT,
    req_body_sha256  TEXT,
    resp_status      INTEGER,
    resp_headers     TEXT,                   -- JSON object
    resp_body        TEXT,
    resp_body_sha256 TEXT,
    duration_ms      INTEGER,
    started_at       INTEGER NOT NULL
);
CREATE INDEX idx_traffic_flows_project ON traffic_flows(project_id, started_at DESC);

CREATE TABLE finding_traffic (
    finding_id TEXT NOT NULL,
    flow_id    TEXT NOT NULL,
    project_id TEXT NOT NULL,
    PRIMARY KEY (finding_id, flow_id)
);
CREATE INDEX idx_finding_traffic_flow ON finding_traffic(flow_id);
