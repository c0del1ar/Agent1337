-- 0019_investigation_links: Phase 2 investigation contracts.
--
-- Additive persistence only:
-- - findings.confidence keeps confidence separate from severity (empty = unrated).
-- - asset_observations records where/when an asset was observed (source task,
--   conversation, and tool) so asset provenance is traceable without changing
--   the canonical asset identity row.
-- - finding_assets is the explicit, project-scoped many-to-many link between
--   findings and observed assets. The primary affected asset is linked here too
--   so queries never need loose hostname/value inference.
-- - indexes support project-scoped asset/finding/coverage lookups.
ALTER TABLE findings ADD COLUMN confidence TEXT NOT NULL DEFAULT '';

CREATE TABLE asset_observations (
    id              TEXT PRIMARY KEY,        -- ao_01HX…
    project_id      TEXT NOT NULL,
    asset_id        TEXT NOT NULL,
    task_id         TEXT,
    conversation_id TEXT,
    source_tool     TEXT NOT NULL DEFAULT '',
    observed_at     INTEGER NOT NULL,
    detail          TEXT
);
CREATE INDEX idx_asset_obs_project_asset ON asset_observations(project_id, asset_id, observed_at DESC);
CREATE INDEX idx_asset_obs_task ON asset_observations(task_id);

CREATE TABLE finding_assets (
    finding_id  TEXT NOT NULL REFERENCES findings(id) ON DELETE CASCADE,
    asset_id    TEXT NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
    project_id  TEXT NOT NULL,
    role        TEXT NOT NULL DEFAULT 'affected', -- primary | affected
    source      TEXT NOT NULL DEFAULT '',         -- finding | manual | legacy_migration
    created_at  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (finding_id, asset_id)
);
CREATE INDEX idx_finding_assets_project_asset ON finding_assets(project_id, asset_id);
CREATE INDEX idx_finding_assets_project_finding ON finding_assets(project_id, finding_id);

-- Backfill explicit links for historical findings without guessing by host:
-- first prefer a valid project-owned findings.asset_id, then exact value match.
INSERT OR IGNORE INTO finding_assets (finding_id, asset_id, project_id, role, source, created_at)
SELECT f.id, a.id, f.project_id, 'primary', 'legacy_migration', f.created_at
FROM findings f
JOIN assets a ON a.project_id = f.project_id AND a.id = f.asset_id
WHERE f.asset_id IS NOT NULL AND f.asset_id <> '';

INSERT OR IGNORE INTO finding_assets (finding_id, asset_id, project_id, role, source, created_at)
SELECT f.id, a.id, f.project_id, 'primary', 'legacy_migration', f.created_at
FROM findings f
JOIN assets a ON a.project_id = f.project_id AND lower(a.value) = lower(f.asset)
WHERE NOT EXISTS (
    SELECT 1 FROM finding_assets fa
    WHERE fa.finding_id = f.id AND fa.project_id = f.project_id AND fa.role = 'primary'
);

CREATE INDEX idx_findings_project_asset_id ON findings(project_id, asset_id);
CREATE INDEX idx_coverage_project_asset ON coverage_entries(project_id, asset);
