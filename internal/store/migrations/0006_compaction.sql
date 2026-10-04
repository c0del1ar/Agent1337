-- 0006_compaction: ringkasan riwayat lama per conversation (PLAN/13 §5 #3).
--
-- Satu baris per conversation: teks ringkasan pesan-pesan yang sudah
-- keluar dari budget konteks, plus penanda sampai pesan mana ringkasan
-- itu berlaku (covered_until = ID pesan TERSIMPAN terakhir yang
-- diringkas). Penanda inilah yang membuat kompaksi inkremental: saat
-- budget memotong lagi, hanya pesan SESUDAH covered_until yang perlu
-- diringkas ulang, digabung dengan ringkasan lama.
--
-- Riwayat asli TIDAK pernah dihapus dari tabel messages — UI dan laporan
-- tetap melihat percakapan penuh; ringkasan hanya menggantikan bagian
-- lama di konteks model.
CREATE TABLE compaction (
    conversation_id TEXT PRIMARY KEY,
    summary         TEXT NOT NULL,
    covered_until   TEXT NOT NULL,
    message_count   INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL
);
