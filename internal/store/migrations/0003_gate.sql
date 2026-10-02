-- 0003_gate: status + keputusan persetujuan untuk task ber-gate
-- (PLAN/11 §2.2 confirmation gate, M-1).
--
-- Kolom ini menyimpan apa yang harus ditampilkan user di modal
-- persetujuan, dan keputusan yang diambil. `decision` kosong selama
-- status = pending_confirmation.
ALTER TABLE tasks ADD COLUMN gate_level TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN gate_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN gate_subject TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN gate_decision TEXT NOT NULL DEFAULT '';   -- approved | denied
ALTER TABLE tasks ADD COLUMN gate_decided_at INTEGER;