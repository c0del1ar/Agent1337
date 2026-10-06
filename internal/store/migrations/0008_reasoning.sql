-- 0008_reasoning: thinking model (DESIGN/UI.md — render "thoughts").
--
-- Reasoning model (GLM z.ai, DeepSeek, OpenRouter reasoning) mengirim
-- fragmen pikiran terpisah dari jawaban (delta reasoning_content/reasoning).
-- Fragmen itu diakumulasi runtime dan dipersist di kolom sendiri supaya UI
-- bisa menampilkannya kembali sebagai blok "Thoughts" yang bisa dibuka —
-- TIDAK dicampur ke content: content tetap markdown jawaban murni.
ALTER TABLE messages ADD COLUMN reasoning TEXT NOT NULL DEFAULT '';
