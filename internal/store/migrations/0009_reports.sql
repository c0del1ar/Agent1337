-- 0009_reports: riwayat laporan proyek (report history + compare).
--
-- Setiap export report proyek mencatat satu baris di sini: path file HTML,
-- waktu, jumlah task, dan snapshot terstruktur (coverage_json) yang dihitung
-- SAAT export dari data task — bukan hasil parse ulang HTML. Snapshot inilah
-- yang dipakai untuk membandingkan dua report (teknik baru/hilang, transisi
-- deteksi, perubahan state hasil per tool).
--
-- project_id menunjuk ke registri proyek di settings (bukan tabel): proyek
-- yang dilepas dari daftar tidak menghapus riwayat ini — folder Reports/
-- tetap ada di disk dan barisnya tetap bisa dibaca bila proyek didaftarkan
-- kembali dengan ID yang sama (ID tidak berubah selama folder tidak dihapus
-- dari DB).
CREATE TABLE reports (
    id            TEXT PRIMARY KEY,          -- r_01HX…
    project_id    TEXT NOT NULL,             -- ws_01HX…
    path          TEXT NOT NULL,             -- <folder proyek>/Reports/*.html
    kind          TEXT NOT NULL DEFAULT 'project',
    created_at    INTEGER NOT NULL,
    task_count    INTEGER NOT NULL DEFAULT 0,
    coverage_json TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_reports_project ON reports(project_id, created_at DESC);
