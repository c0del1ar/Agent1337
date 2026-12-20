-- 0015_private_sessions: penanda sesi Private/Ephemeral pada percakapan.
--
-- Percakapan ephemeral berperilaku normal selama sesi (tools, browser,
-- proxy, audit, approval tetap jalan), tetapi state-nya tidak boleh
-- bertahan setelah ditutup: aplikasi mem-purge baris pesan/task/artifact/
-- attachment/traffic/compaction/agent + file workdir/screenshot saat
-- percakapan dihapus atau saat startup berikutnya.
ALTER TABLE conversations ADD COLUMN ephemeral INTEGER NOT NULL DEFAULT 0;
