-- 0013_graph: graf aset persisten + graf eksplorasi + ledger coverage
-- per proyek. Aset unik per (project, kind, value) supaya recon berulang
-- memperbarui baris yang sama (last_seen), bukan menumpuk duplikat.
CREATE TABLE assets (
    id         TEXT PRIMARY KEY,             -- as_01HX…
    project_id TEXT NOT NULL,
    kind       TEXT NOT NULL,                -- host|ip|url|domain|service|tech|other
    value      TEXT NOT NULL,                -- nilai ternormalisasi
    host       TEXT,
    ip         TEXT,
    service    TEXT,
    tech       TEXT,                         -- JSON array string
    first_seen INTEGER NOT NULL,
    last_seen  INTEGER NOT NULL,
    meta_json  TEXT,
    UNIQUE(project_id, kind, value)
);
CREATE INDEX idx_assets_project ON assets(project_id, last_seen DESC);

CREATE TABLE asset_edges (
    project_id TEXT NOT NULL,
    from_asset TEXT NOT NULL,
    to_asset   TEXT NOT NULL,
    relation   TEXT NOT NULL,                -- resolves_to|serves|cname|other
    created_at INTEGER NOT NULL,
    PRIMARY KEY (project_id, from_asset, to_asset, relation)
);

CREATE TABLE exploration_nodes (
    id              TEXT PRIMARY KEY,        -- ex_01HX…
    project_id      TEXT NOT NULL,
    conversation_id TEXT,
    kind            TEXT NOT NULL,           -- target|host|service|endpoint|other
    label           TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'open', -- open|covered|skipped
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    UNIQUE(project_id, kind, label)
);

CREATE TABLE coverage_entries (
    id          TEXT PRIMARY KEY,            -- cv_01HX…
    project_id  TEXT NOT NULL,
    asset       TEXT NOT NULL,
    technique   TEXT NOT NULL,               -- apa yang diuji (tool/kategori)
    status      TEXT NOT NULL,               -- tested|finding|skipped|planned
    note        TEXT,
    source_tool TEXT,
    task_id     TEXT,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    UNIQUE(project_id, asset, technique)
);

ALTER TABLE findings ADD COLUMN asset_id TEXT;
