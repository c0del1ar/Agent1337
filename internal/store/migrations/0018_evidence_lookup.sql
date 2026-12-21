-- 0018_evidence_lookup: index supporting project-scoped evidence lookup.
--
-- EvidenceResolve resolves attachment refs by joining conversations in the
-- project to messages' attachments JSON array. This index keeps that lookup
-- bounded to the project's conversations instead of scanning every project.
CREATE INDEX idx_conversations_workspace ON conversations(workspace_id, updated_at DESC);
