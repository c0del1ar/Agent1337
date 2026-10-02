-- 0004_agents: multi-agent runtime — pohon agent + mailbox (PLAN/11 §3.4, M-2).
--
-- `agents` menyimpan SATU baris per agen; `parent_id` membentuk pohon
-- (orchestrator → worker). Baris orchestrator dibuat per giliran percakapan
-- sehingga "siapa yang men-delegate ke siapa" bisa direkonstruksi даже setelah
-- worker selesai; menyimpannya hanya di memori akan menghapus jejaknya begitu
-- aplikasi ditutup.
--
-- `agent_messages` adalah mailbox: pesan antar-agen yang bertahan melewati
-- restart. Tabel ini juga menjadi jejak audit kedua (yang pertama di audit log).
--
-- CATATAN desain: tabel ini TIDAK menyimpan histori percakapan worker.
-- Sejarah itu hidup di `messages` lewat conversation anak milik worker,
-- sehingga `BuildContext` bisa dipakai tanpa diubah. Task yang dijalankan
-- worker sengaja menunjuk conversation induk (lihat internal/agent/worker.go)
-- supaya hasil worker tetap masuk ke report dan matriks ATT&CK milik user.
CREATE TABLE agents (
    id              TEXT PRIMARY KEY,   -- ag_01HX…
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    parent_id       TEXT REFERENCES agents(id) ON DELETE CASCADE,
    role            TEXT NOT NULL,      -- orchestrator|worker
    objective       TEXT NOT NULL,
    status          TEXT NOT NULL,      -- idle|running|waiting|done|failed|canceled
    created_at      INTEGER NOT NULL,
    finished_at     INTEGER
);

CREATE INDEX idx_agents_conv    ON agents(conversation_id);
CREATE INDEX idx_agents_parent  ON agents(parent_id);
-- Pohon dibaca saat recovery untuk mengematikan worker yang tersisa.
CREATE INDEX idx_agents_status  ON agents(status);

CREATE TABLE agent_messages (
    id          TEXT PRIMARY KEY,
    from_agent  TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    to_agent    TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL,          -- message|question|answer|result
    content     TEXT NOT NULL,
    created_at  INTEGER NOT NULL
);

-- Mailbox dibaca per penerima, dan urutan kronologis itu bagian dari
-- maknanya (pertanyaan kedua bergantung pada jawaban pertama).
CREATE INDEX idx_agent_messages_to ON agent_messages(to_agent, created_at);