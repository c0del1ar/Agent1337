-- 0011_findings_lifecycle: state machine temuan (issue #23).
--
-- draft → submitted → triaged → resolved | duplicate | not_applicable,
-- plus informative dari submitted/triaged. Terminal TANPA reopen di v1
-- (shortcut: salah state = hapus+buat ulang, upgrade saat ada kebutuhan
-- nyata). finding_events menyimpan riwayat transisi (siapa-kapan tidak
-- disimpan — perubahan state selalu dari UI user, dan audit central
-- sudah mencatat aktor konteksnya lewat event finding.state).
ALTER TABLE findings ADD COLUMN state TEXT NOT NULL DEFAULT 'draft';
ALTER TABLE findings ADD COLUMN submitted_at INTEGER;
ALTER TABLE findings ADD COLUMN platform_report_url TEXT;
ALTER TABLE findings ADD COLUMN platform_report_id TEXT;
-- shortcut: bounty INTEGER satuan mata uang (bounty platform hampir
-- selalu bulat); desimal butuh cents — upgrade saat ada program nyata.
ALTER TABLE findings ADD COLUMN bounty_amount INTEGER;
ALTER TABLE findings ADD COLUMN currency TEXT;
ALTER TABLE findings ADD COLUMN resolved_at INTEGER;

CREATE TABLE finding_events (
    finding_id TEXT NOT NULL,
    project_id TEXT NOT NULL,
    from_state TEXT NOT NULL,
    to_state   TEXT NOT NULL,
    at         INTEGER NOT NULL
);
CREATE INDEX idx_finding_events ON finding_events(finding_id, at);
