-- 0014_findings_retest: riwayat verifikasi ulang temuan. Satu baris per
-- retest (bukan kolom terakhir saja) supaya flaky/drift terlihat.
CREATE TABLE finding_retests (
    id         TEXT PRIMARY KEY,             -- rt_01HX…
    finding_id TEXT NOT NULL,
    project_id TEXT NOT NULL,
    task_id    TEXT,
    tool       TEXT,
    result     TEXT NOT NULL,                -- verified|not_reproduced|inconclusive
    note       TEXT,
    at         INTEGER NOT NULL
);
CREATE INDEX idx_finding_retests ON finding_retests(finding_id, at DESC);
