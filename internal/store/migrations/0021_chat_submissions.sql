ALTER TABLE messages ADD COLUMN submission_id TEXT;
ALTER TABLE messages ADD COLUMN submission_state TEXT NOT NULL DEFAULT '';
ALTER TABLE messages ADD COLUMN inputs_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE messages ADD COLUMN response_state TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX messages_submission ON messages(conversation_id, submission_id)
WHERE submission_id IS NOT NULL;
