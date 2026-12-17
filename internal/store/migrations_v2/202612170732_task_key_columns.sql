-- Renames the vikunja_id column of every table naming a task by its key
-- (agent_sessions, ntfy_sends, post_merge_steps, pull_request_files,
-- run_deliveries, run_streams, task_pull_requests, transcript_entries)
-- to task_key, what it has held since tasks were keyed by their Gordon
-- id (tasks.task_key). A run stream of a build Task keeps 0: it belongs
-- to no task.
--
-- Additive: the previous release still reads and writes vikunja_id while
-- this one reads and writes task_key, so each table gets task_key beside
-- vikunja_id and a trigger keeps the two equal, whichever one an INSERT
-- or UPDATE sets. A later migration drops vikunja_id, its constraints and
-- indexes and the trigger once no pod of the previous release runs.
--
-- ADD COLUMN takes an ACCESS EXCLUSIVE lock on each table, held to the
-- commit, so the backfill and SET NOT NULL below hold no lock but those:
-- lock_timeout bounds the stall behind a long transaction, past which
-- this migration fails and the pod retries it on its next start.
SET LOCAL lock_timeout = '500ms';

-- task_key_sync copies the column an INSERT left NULL, or an UPDATE
-- changed, into the other one. It fires before every other BEFORE
-- trigger (they fire by name, and "_" sorts before letters), so those
-- read both columns filled whichever release wrote the row.
CREATE FUNCTION task_key_sync() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.vikunja_id IS DISTINCT FROM OLD.vikunja_id
        AND NEW.task_key IS NOT DISTINCT FROM OLD.task_key THEN
        NEW.task_key := NEW.vikunja_id;
    ELSE
        NEW.task_key := coalesce(NEW.task_key, NEW.vikunja_id);
        NEW.vikunja_id := NEW.task_key;
    END IF;
    RETURN NEW;
END $$;

ALTER TABLE agent_sessions ADD COLUMN task_key bigint CHECK (task_key > 0);
ALTER TABLE ntfy_sends ADD COLUMN task_key bigint CHECK (task_key > 0);
ALTER TABLE post_merge_steps ADD COLUMN task_key bigint CHECK (task_key > 0);
ALTER TABLE pull_request_files ADD COLUMN task_key bigint CHECK (task_key > 0);
ALTER TABLE run_deliveries ADD COLUMN task_key bigint CHECK (task_key > 0);
ALTER TABLE run_streams ADD COLUMN task_key bigint CHECK (task_key >= 0);
ALTER TABLE task_pull_requests ADD COLUMN task_key bigint CHECK (task_key > 0);
ALTER TABLE transcript_entries ADD COLUMN task_key bigint CHECK (task_key > 0);

-- None of these tables has an UPDATE trigger the backfill would fire.
UPDATE agent_sessions SET task_key = vikunja_id;
UPDATE ntfy_sends SET task_key = vikunja_id;
UPDATE post_merge_steps SET task_key = vikunja_id;
UPDATE pull_request_files SET task_key = vikunja_id;
UPDATE run_deliveries SET task_key = vikunja_id;
UPDATE run_streams SET task_key = vikunja_id;
UPDATE task_pull_requests SET task_key = vikunja_id;
UPDATE transcript_entries SET task_key = vikunja_id;

ALTER TABLE agent_sessions ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE ntfy_sends ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE post_merge_steps ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE pull_request_files ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE run_deliveries ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE run_streams ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE task_pull_requests ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE transcript_entries ALTER COLUMN task_key SET NOT NULL;

CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON agent_sessions
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON ntfy_sends
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON post_merge_steps
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON pull_request_files
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON run_deliveries
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON run_streams
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON task_pull_requests
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON transcript_entries
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();

-- The task_key twins of the vikunja_id indexes: this release's lookups
-- and conflict targets. The vikunja_id ones stay for the previous
-- release until the later migration drops them with their column.
CREATE INDEX agent_sessions_task_key ON agent_sessions (task_key, updated_at);
CREATE UNIQUE INDEX ntfy_sends_task_key ON ntfy_sends (task_key, head_sha, attempt);
CREATE UNIQUE INDEX post_merge_steps_declared_task_key ON post_merge_steps (task_key, position)
    WHERE merge_sha IS NULL;
CREATE UNIQUE INDEX post_merge_steps_bound_task_key ON post_merge_steps (task_key, merge_sha, position)
    WHERE merge_sha IS NOT NULL;
CREATE INDEX pull_request_files_task_key ON pull_request_files (task_key);
CREATE INDEX run_streams_task_key ON run_streams (task_key, created_at);
CREATE INDEX run_streams_build_task_key ON run_streams (run_name) WHERE task_key = 0;
CREATE INDEX transcript_entries_task_key ON transcript_entries (task_key, id);

-- The functions and triggers that named a vikunja_id column name
-- task_key instead; each is otherwise unchanged. All but one:
-- mark_title_only_creation_ask is created by a stamped migration
-- (202612170013_title_only_creation_asks) that may still be applied
-- after this one, so it keeps reading NEW.vikunja_id, which
-- task_key_sync has filled, until the later migration dropping
-- vikunja_id redefines it.
CREATE OR REPLACE FUNCTION transcript_run_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    task bigint := (NEW.identity->>'task_id')::bigint;
    ev   text;
BEGIN
    IF task IS NULL OR task <= 0 THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'INSERT' OR OLD.inbox_id IS DISTINCT FROM NEW.inbox_id THEN
        ev := 'queued';
    ELSIF OLD.state = 'submitting' AND NEW.state = 'active' THEN
        ev := 'started';
    ELSIF OLD.state <> 'finished' AND NEW.state = 'finished' THEN
        ev := CASE NEW.phase WHEN 'Succeeded' THEN 'succeeded' WHEN 'Failed' THEN 'failed' ELSE 'stopped' END;
    ELSE
        RETURN NULL;
    END IF;
    PERFORM transcript_lock(task);
    INSERT INTO transcript_entries (task_key, source, kind, author, detail, ref, key)
    VALUES (task, 'gordon', 'run_event', coalesce(NEW.identity->>'variant', ''), ev, NEW.name,
        format('run/%s/%s/%s', NEW.name, NEW.inbox_id, ev))
    ON CONFLICT (key) DO NOTHING;
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION post_merge_steps_pending(bigint) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM post_merge_steps WHERE task_key = $1 AND merge_sha IS NULL)
        OR EXISTS (
            SELECT 1 FROM post_merge_steps s
            WHERE s.task_key = $1 AND s.merge_sha IS NOT NULL
                AND s.bound_at = (SELECT max(bound_at) FROM post_merge_steps WHERE task_key = $1)
                AND coalesce((post_merge_step_run($1, s.merge_sha, s.position)).phase, '') <> 'Succeeded')
$$;

CREATE OR REPLACE FUNCTION transcript_subtask_event(child bigint, parent bigint, change text)
RETURNS void LANGUAGE sql AS $$
    SELECT transcript_lock(p.task_key) FROM tasks p WHERE p.id = parent;
    INSERT INTO transcript_entries (task_key, source, kind, detail, ref, body)
    SELECT p.task_key, 'gordon', 'subtask_event', change, c.task_key::text, c.title
    FROM tasks c, tasks p WHERE c.id = child AND p.id = parent
$$;

CREATE OR REPLACE FUNCTION task_snooze_activity() RETURNS trigger LANGUAGE plpgsql
SECURITY DEFINER SET search_path = "$user", public AS $$
BEGIN
    UPDATE tasks SET snoozed_until = NULL
    WHERE task_key = NEW.task_key AND snoozed_until IS NOT NULL;
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION transcript_description_edit() RETURNS trigger LANGUAGE plpgsql
SECURITY DEFINER SET search_path = "$user", public AS $$
BEGIN
    PERFORM transcript_lock(NEW.task_key);
    INSERT INTO transcript_entries (task_key, source, kind, author, detail, body)
    VALUES (NEW.task_key, 'gordon', 'command', coalesce(NEW.description_edited_by, ''), 'edit-description',
        coalesce(NEW.description, ''));
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION global_chat_entry_copy() RETURNS trigger LANGUAGE plpgsql
SECURITY DEFINER SET search_path = "$user", public AS $$
DECLARE
    task bigint := global_chat_task_key();
BEGIN
    PERFORM transcript_lock(task);
    INSERT INTO transcript_entries (task_key, at, source, kind, author, detail, body, key)
    VALUES (task, NEW.at, 'gordon',
        CASE NEW.role WHEN 'owner' THEN 'owner_message' ELSE 'agent_reply' END, NEW.author, 'ask', NEW.body, NEW.key)
    ON CONFLICT (key) DO NOTHING;
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION global_chat_entry_mirror() RETURNS trigger LANGUAGE plpgsql
SECURITY DEFINER SET search_path = "$user", public AS $$
BEGIN
    IF NEW.task_key = global_chat_task_key() THEN
        INSERT INTO global_chat_entries (at, role, author, body, key)
        VALUES (NEW.at, CASE NEW.kind WHEN 'owner_message' THEN 'owner' ELSE 'assistant' END, NEW.author,
            NEW.body, NEW.key)
        ON CONFLICT (key) DO NOTHING;
    END IF;
    RETURN NULL;
END $$;
