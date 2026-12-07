-- Agent sessions (nextgen Gordon M2.3): the Claude Code session file
-- (its JSONL transcript) a run leaves at pod exit, so the task's next
-- run can resume the conversation instead of re-reading it. Stored here,
-- never on a branch: it holds everything the model saw.
--
-- A session is keyed by the Kelos Task's UID (a retry or a new
-- generation of the same run name is another Task, another session) and
-- names its Vikunja task: the run's own task, checked against runs when
-- the agent uploads it. session_id is the id Gordon chose for the task's
-- conversation (the file is <session_id>.jsonl). The file is kept as
-- uploaded (bytea, compressed by TOAST); sha256 is its digest. A session
-- is deleted once its last write is older than the retention.
CREATE TABLE agent_sessions (
    task_uid   text        PRIMARY KEY CHECK (task_uid ~ '^[0-9a-f-]+$'),
    vikunja_id bigint      NOT NULL CHECK (vikunja_id > 0),
    run_name   text        NOT NULL CHECK (run_name <> ''),
    session_id uuid        NOT NULL,
    body       bytea       NOT NULL,
    bytes      bigint      NOT NULL CHECK (bytes >= 0),
    sha256     bytea       NOT NULL CHECK (length(sha256) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX agent_sessions_task ON agent_sessions (vikunja_id, updated_at);
CREATE INDEX agent_sessions_updated ON agent_sessions (updated_at);
