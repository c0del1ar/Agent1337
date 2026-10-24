-- 0010_findings: temuan terstruktur per proyek (issue #22).
--
-- Satu temuan = kandidat laporan bug bounty: judul, severity, CVSS
-- vector, kategori VRT, aset, body markdown (deskripsi + langkah
-- reproduksi + impact), remediasi, dan referensi bukti (task/att/seq).
-- Sumber bisa tool agent (source_tool + task_seq) atau manual dari UI.
--
-- project_id menunjuk registri proyek di settings (pola tabel reports);
-- lifecycle pengajuran (submitted/triaged/bounty) menyusul di #23 —
-- kolom state belum ada SENGAJA supaya transisinya tervalidasi saat
-- schema-nya ditambahkan, bukan default kosong di sini.
CREATE TABLE findings (
    id            TEXT PRIMARY KEY,          -- f_01HX…
    project_id    TEXT NOT NULL,             -- ws_01HX…
    conversation_id TEXT,                    -- percakapan asal (opsional)
    task_seq      INTEGER,                   -- task penghasil (opsional)
    title         TEXT NOT NULL,
    severity      TEXT NOT NULL,             -- critical|high|medium|low|info
    cvss_vector   TEXT,                      -- "CVSS:3.1/AV:N/..." (divalidasi)
    vrt_id        TEXT,                      -- id VRT bertitik (divalidasi korpus)
    cwe           TEXT,
    asset         TEXT NOT NULL,             -- target/URL/param yang terdampak
    platform      TEXT,                      -- hackerone|bugcrowd|other
    body_md       TEXT NOT NULL,             -- deskripsi + steps + impact (markdown)
    remediation_md TEXT,
    evidence      TEXT NOT NULL DEFAULT '[]',-- JSON array referensi (task:<id>, att:<id>, seq)
    source_tool   TEXT,
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL
);
CREATE INDEX idx_findings_project ON findings(project_id, updated_at DESC);
