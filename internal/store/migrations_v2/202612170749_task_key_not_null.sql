-- Sets task_key NOT NULL on every table 202612170732_task_key_columns
-- added it to, and points the functions naming a vikunja_id column at
-- task_key. SET NOT NULL takes ACCESS EXCLUSIVE but scans no row: the
-- <table>_task_key_not_null check 202612170747_task_key_backfill
-- validated proves it, so it goes once NOT NULL holds, in a statement of
-- its own: within one ALTER TABLE, PostgreSQL drops constraints before
-- it sets NOT NULL, which would then scan the table to prove it.
SET LOCAL lock_timeout = '500ms';

ALTER TABLE agent_sessions ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE agent_sessions DROP CONSTRAINT agent_sessions_task_key_not_null;
ALTER TABLE ntfy_sends ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE ntfy_sends DROP CONSTRAINT ntfy_sends_task_key_not_null;
ALTER TABLE post_merge_steps ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE post_merge_steps DROP CONSTRAINT post_merge_steps_task_key_not_null;
ALTER TABLE pull_request_files ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE pull_request_files DROP CONSTRAINT pull_request_files_task_key_not_null;
ALTER TABLE run_deliveries ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE run_deliveries DROP CONSTRAINT run_deliveries_task_key_not_null;
ALTER TABLE run_streams ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE run_streams DROP CONSTRAINT run_streams_task_key_not_null;
ALTER TABLE task_pull_requests ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE task_pull_requests DROP CONSTRAINT task_pull_requests_task_key_not_null;
ALTER TABLE transcript_entries ALTER COLUMN task_key SET NOT NULL;
ALTER TABLE transcript_entries DROP CONSTRAINT transcript_entries_task_key_not_null;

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
SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    UPDATE tasks SET snoozed_until = NULL
    WHERE task_key = NEW.task_key AND snoozed_until IS NOT NULL;
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION transcript_description_edit() RETURNS trigger LANGUAGE plpgsql
SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    PERFORM transcript_lock(NEW.task_key);
    INSERT INTO transcript_entries (task_key, source, kind, author, detail, body)
    VALUES (NEW.task_key, 'gordon', 'command', coalesce(NEW.description_edited_by, ''), 'edit-description',
        coalesce(NEW.description, ''));
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION global_chat_entry_copy() RETURNS trigger LANGUAGE plpgsql
SECURITY DEFINER SET search_path FROM CURRENT AS $$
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
SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    IF NEW.task_key = global_chat_task_key() THEN
        INSERT INTO global_chat_entries (at, role, author, body, key)
        VALUES (NEW.at, CASE NEW.kind WHEN 'owner_message' THEN 'owner' ELSE 'assistant' END, NEW.author,
            NEW.body, NEW.key)
        ON CONFLICT (key) DO NOTHING;
    END IF;
    RETURN NULL;
END $$;
