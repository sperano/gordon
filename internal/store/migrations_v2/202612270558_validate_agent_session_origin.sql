-- Validates the checks 202612270539_agent_session_origin added NOT
-- VALID. VALIDATE CONSTRAINT takes a SHARE UPDATE EXCLUSIVE lock, so
-- sessions stay readable and writable while it scans the existing rows,
-- every one of which got origin 'run' and holds both checks.
ALTER TABLE agent_sessions VALIDATE CONSTRAINT agent_sessions_origin_check;
ALTER TABLE agent_sessions VALIDATE CONSTRAINT agent_sessions_ask_key;
