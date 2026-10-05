-- 0007_workspaces: proyek multi-workspace (PLAN/08 post-MVP).
--
-- Percakapan boleh diasosiasikan dengan SATU workspace proyek (folder
-- data terpisah untuk Results/Attachments). Kolom kosong = percakapan
-- umum ("Tasks") yang tidak terikat proyek apa pun.
--
-- Registri workspace itu sendiri (nama → path folder) disimpan di
-- settings DB utama, bukan tabel: satu-satunya DB yang selalu terbuka,
-- dan daftarnya harus selamat walau folder proyek dipindah/dihapus.
ALTER TABLE conversations ADD COLUMN workspace_id TEXT NOT NULL DEFAULT '';
