-- 0016_message_error_kind: simpan klasifikasi error backend pada baris
-- system_error supaya judul kartu riwayat tidak ditebak dari potongan
-- teks (dan tidak salah memilih "Provider API Error" untuk timeout).
ALTER TABLE messages ADD COLUMN error_kind TEXT NOT NULL DEFAULT '';
