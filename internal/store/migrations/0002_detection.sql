-- 0002_detection: kolom purple-team pada tasks (PLAN/07 S12, PLAN/03).
ALTER TABLE tasks ADD COLUMN detection TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN detection_note TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN detection_rule TEXT NOT NULL DEFAULT '';
