-- Re-keys every stored reference to a task by its Gordon id (tasks.id).
-- Until now they held the task's key (tasks.task_key): its Gordon id for
-- a task Gordon created, its former Vikunja id for an imported one. The
-- imported tasks' Gordon ids were drawn from 1 up, so they share
-- Vikunja's range: a former Vikunja id may be another task's Gordon id,
-- and a table cannot be re-keyed by mapping its values in place one row
-- at a time. Each column is re-keyed in two passes instead: every value
-- that is not already the Gordon id of the task it names moves past
-- rekey_offset() (where no Gordon id is), then each moved value of a
-- task comes back as that task's Gordon id. A value naming no task stays
-- moved, out of every task's way: whatever it held (a run, a thread
-- entry of a task never imported) stays unread, as it was.
--
-- The previous release reads tasks.task_key wherever it reads these
-- tables; the last step sets it to the Gordon id, so a pod of it still
-- running finds what this migration moved. The column goes in a later
-- migration, once no pod of that release runs.
--
-- The tables written below are locked first (EXCLUSIVE: reads go on,
-- writes wait), so no write of a running pod lands between two passes.
-- lock_timeout bounds the wait behind a long transaction, past which
-- this migration fails and the pod retries it on its next start.
SET LOCAL lock_timeout = '500ms';
LOCK TABLE tasks, inbox, transcript_entries, task_pull_requests, pull_request_files, subtask_wakes, agent_subtasks,
    post_merge_steps, ntfy_sends, run_deliveries, run_streams, agent_sessions, runs, actions IN EXCLUSIVE MODE;

-- Where a moved value lives: above every Gordon id (2^52, far above the
-- sequence) and still a positive bigint, so each column's CHECK holds.
CREATE FUNCTION pg_temp.rekey_offset() RETURNS bigint LANGUAGE sql IMMUTABLE AS 'SELECT 4503599627370496::bigint';

-- rekey_moved is whether a stored key must move: it is positive and not
-- the Gordon id of the task it names (a task whose key is its id).
CREATE FUNCTION pg_temp.rekey_moved(k bigint) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT k > 0 AND NOT EXISTS (SELECT 1 FROM tasks WHERE task_key = k AND id = k)
$$;

-- rekey_target is a moved key's Gordon id: that of the task whose key it
-- was, or the moved key itself for a key naming no task.
CREATE FUNCTION pg_temp.rekey_target(moved bigint) RETURNS bigint LANGUAGE sql STABLE AS $$
    SELECT coalesce((SELECT id FROM tasks WHERE task_key = moved - pg_temp.rekey_offset()), moved)
$$;

-- rekey re-keys column col of table tbl in the two passes.
CREATE FUNCTION pg_temp.rekey(tbl text, col text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    EXECUTE format('UPDATE %1$I SET %2$I = %2$I + pg_temp.rekey_offset() WHERE pg_temp.rekey_moved(%2$I)',
        tbl, col);
    EXECUTE format('UPDATE %1$I SET %2$I = pg_temp.rekey_target(%2$I) WHERE %2$I > pg_temp.rekey_offset()',
        tbl, col);
END $$;

-- rekey_value is a key's Gordon id, in one pass: what the two passes
-- make of it, for a value no unique index holds.
CREATE FUNCTION pg_temp.rekey_value(k bigint) RETURNS bigint LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN pg_temp.rekey_moved(k)
        THEN coalesce((SELECT id FROM tasks WHERE task_key = k), k + pg_temp.rekey_offset()) ELSE k END
$$;

-- rekey_at is b with the task key at path, when it holds a number,
-- re-keyed.
CREATE FUNCTION pg_temp.rekey_at(b jsonb, path text[]) RETURNS jsonb LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN jsonb_typeof(b #> path) = 'number'
        THEN jsonb_set(b, path, to_jsonb(pg_temp.rekey_value((b #>> path)::bigint))) ELSE b END
$$;

-- rekey_command is a command's body with every task it names re-keyed:
-- its task, its chain, its relation's other task and its new task's
-- related tasks.
CREATE FUNCTION pg_temp.rekey_command(b jsonb) RETURNS jsonb LANGUAGE plpgsql STABLE AS $$
DECLARE
    i integer;
BEGIN
    b := pg_temp.rekey_at(pg_temp.rekey_at(pg_temp.rekey_at(b, '{task}'), '{chain}'), '{relation,other_task}');
    IF jsonb_typeof(b #> '{new_task,relations}') = 'array' THEN
        FOR i IN 0 .. jsonb_array_length(b #> '{new_task,relations}') - 1 LOOP
            b := pg_temp.rekey_at(b, ARRAY['new_task', 'relations', i::text, 'other_task']);
        END LOOP;
    END IF;
    RETURN b;
END $$;

-- A delivery not yet decided names its task by key: a command (its
-- body's task, chain and related tasks) and Gordon's own task update
-- (data.task.id). Its delivery and request keys stay as they were: they
-- name the delivery, not the task.
UPDATE inbox SET body = convert_to(pg_temp.rekey_command(convert_from(body, 'UTF8')::jsonb)::text, 'UTF8')
WHERE state = 'pending' AND source = 'command' AND body IS NOT NULL;

UPDATE inbox SET body = convert_to(pg_temp.rekey_at(convert_from(body, 'UTF8')::jsonb, '{data,task,id}')::text, 'UTF8')
WHERE state = 'pending' AND source = 'task' AND body IS NOT NULL;

SELECT pg_temp.rekey('transcript_entries', 'vikunja_id');
SELECT pg_temp.rekey('task_pull_requests', 'vikunja_id');
SELECT pg_temp.rekey('pull_request_files', 'vikunja_id');
SELECT pg_temp.rekey('subtask_wakes', 'parent');
SELECT pg_temp.rekey('agent_subtasks', 'parent');
SELECT pg_temp.rekey('agent_subtasks', 'subtask');
SELECT pg_temp.rekey('post_merge_steps', 'vikunja_id');
SELECT pg_temp.rekey('ntfy_sends', 'vikunja_id');
SELECT pg_temp.rekey('run_deliveries', 'vikunja_id');
SELECT pg_temp.rekey('run_streams', 'vikunja_id');
SELECT pg_temp.rekey('agent_sessions', 'vikunja_id');

-- A subtask event's ref is the subtask's key (transcript_subtask_event).
-- The thread's own key moved above; no unique index holds the ref, so
-- one pass maps it.
UPDATE transcript_entries e SET ref = t.id::text
FROM tasks t
WHERE e.kind = 'subtask_event' AND e.ref ~ '^[1-9][0-9]{0,17}$' AND t.task_key = e.ref::bigint AND t.task_key <> t.id;

-- A run's identity names its task by key (task_id); runs has no index on
-- it, so one pass maps it.
UPDATE runs SET identity = pg_temp.rekey_at(identity, '{task_id}')
WHERE jsonb_typeof(identity->'task_id') = 'number' AND pg_temp.rekey_moved((identity->>'task_id')::bigint);

-- A run not yet submitted carries its rendered Task, which names its
-- task's MCP token Secret (gordon-mcp-task-<key>) and labels it with the
-- key, under the task.spe.quebec/ or the legacy vikunja.spe.quebec/
-- prefix: the submitter mints the token of the Secret's task, so the
-- Secret must name the Gordon id, or the run's agent would act on the
-- task whose Gordon id its old key is; cancel and readiness select the
-- Task by that label, so it must name the Gordon id too.
UPDATE runs r SET task = replace(replace(replace(r.task::text,
        format('"gordon-mcp-task-%s"', t.task_key), format('"gordon-mcp-task-%s"', t.id)),
        format('"task.spe.quebec/task": "%s"', t.task_key), format('"task.spe.quebec/task": "%s"', t.id)),
        format('"vikunja.spe.quebec/task": "%s"', t.task_key), format('"vikunja.spe.quebec/task": "%s"', t.id))::jsonb
FROM tasks t
WHERE r.state = 'submitting' AND r.task IS NOT NULL AND t.task_key <> t.id
    AND (r.identity->>'task_id') = t.id::text;

-- An action not yet done names its task by key: its target
-- (task/<key>), a set-relation's other task (Value <kind>:<key>), an
-- ask's task (Value <key>/<command key>, and Detail's task, from which
-- the ask's token is minted) and a merge's task (Detail).
UPDATE actions a SET target = 'task/' || t.id
FROM tasks t
WHERE a.state IN ('pending', 'running', 'ambiguous') AND a.target = 'task/' || t.task_key AND t.task_key <> t.id;

UPDATE actions a SET value = split_part(a.value, ':', 1) || ':' || t.id
FROM tasks t
WHERE a.state IN ('pending', 'running', 'ambiguous') AND a.kind = 'set-relation'
    AND split_part(a.value, ':', 2) = t.task_key::text AND t.task_key <> t.id;

UPDATE actions a SET value = t.id || substr(a.value, length(t.task_key::text) + 1),
    detail = jsonb_set(a.detail::jsonb, '{task}', to_jsonb(t.id))::text
FROM tasks t
WHERE a.state IN ('pending', 'running', 'ambiguous') AND a.kind = 'ask-session'
    AND a.value LIKE t.task_key || '/%' AND t.task_key <> t.id;

UPDATE actions a SET detail = t.id::text
FROM tasks t
WHERE a.state IN ('pending', 'running', 'ambiguous') AND a.kind = 'merge-pull-request'
    AND a.detail = t.task_key::text AND t.task_key <> t.id;

-- A subtask's create key names its parent by key
-- (subtask:<parent key>/<command key>): a create-subtask retried after
-- the deploy looks its task up by the parent's Gordon id.
UPDATE tasks c SET create_key = 'subtask:' || p.id || substr(c.create_key, length('subtask:' || p.task_key) + 1)
FROM tasks p
WHERE c.create_key LIKE 'subtask:' || p.task_key || '/%' AND p.task_key <> p.id;

-- The global chat's thread is its task's.
CREATE OR REPLACE FUNCTION global_chat_task_key() RETURNS bigint LANGUAGE sql STABLE AS $$
    SELECT id FROM tasks WHERE origin = 'global-chat'
$$;

-- What the triggers write for a task is its Gordon id.
CREATE OR REPLACE FUNCTION subtask_wake_cancel() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = "$user", public AS $$
BEGIN
    UPDATE subtask_wakes SET state = 'cancelled', updated_at = now()
    WHERE parent = NEW.id AND state = 'pending';
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION task_snooze_activity() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = "$user", public AS $$
BEGIN
    UPDATE tasks SET snoozed_until = NULL
    WHERE id = NEW.vikunja_id AND snoozed_until IS NOT NULL;
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION transcript_description_edit() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = "$user", public AS $$
BEGIN
    PERFORM transcript_lock(NEW.id);
    INSERT INTO transcript_entries (vikunja_id, source, kind, author, detail, body)
    VALUES (NEW.id, 'gordon', 'command', coalesce(NEW.description_edited_by, ''), 'edit-description',
        coalesce(NEW.description, ''));
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION transcript_subtask_event(child bigint, parent bigint, change text) RETURNS void
    LANGUAGE sql AS $$
    SELECT transcript_lock(parent);
    INSERT INTO transcript_entries (vikunja_id, source, kind, detail, ref, body)
    SELECT parent, 'gordon', 'subtask_event', change, child::text, c.title
    FROM tasks c WHERE c.id = child AND EXISTS (SELECT 1 FROM tasks p WHERE p.id = parent)
$$;

-- Last, every task's key is its Gordon id, for the previous release's
-- pods; a task one of them inserts takes its id (tasks_task_key_default)
-- unless the pod names a key, which it reads from a row, so an id.
UPDATE tasks SET task_key = id + pg_temp.rekey_offset() WHERE task_key <> id;
UPDATE tasks SET task_key = id WHERE task_key <> id;
