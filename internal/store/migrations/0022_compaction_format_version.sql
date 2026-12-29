-- Existing summaries already use the version 1 format.
ALTER TABLE compaction ADD COLUMN format_version INTEGER NOT NULL DEFAULT 1 CHECK (format_version > 0);
