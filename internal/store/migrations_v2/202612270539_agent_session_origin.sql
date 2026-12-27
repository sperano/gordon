-- Ask conversations in the session store: a task's ask Session turns
-- upload the task's Claude Code session file too, so asks on one task
-- share a conversation (and the task's runs resume it) instead of every
-- ask of a project sharing the Session's one conversation.
--
-- origin tells who stored the row: 'run' (every existing row, keyed by
-- its Kelos Task's UID) or 'ask', the task's one ask row. An ask is no
-- Kelos Task, so its row is keyed by the task's session id itself (a
-- version 5 UUID: never a Kubernetes UID, which is version 4), which the
-- check holds. Old pods insert without the column and get 'run'.
--
-- The column's constant default adds it without a rewrite; its checks
-- are added NOT VALID, so this ACCESS EXCLUSIVE lock scans no row, and
-- 202612270558_validate_agent_session_origin validates them under a lock
-- that lets reads and writes go on.
ALTER TABLE agent_sessions
    ADD COLUMN origin text NOT NULL DEFAULT 'run',
    ADD CONSTRAINT agent_sessions_origin_check CHECK (origin IN ('run', 'ask')) NOT VALID,
    ADD CONSTRAINT agent_sessions_ask_key CHECK (origin = 'run' OR task_uid = session_id::text) NOT VALID;
