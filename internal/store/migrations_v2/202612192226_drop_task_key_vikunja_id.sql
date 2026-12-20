-- Drops the vikunja_id column 202612170732_task_key_columns kept beside
-- task_key (agent_sessions, ntfy_sends, post_merge_steps,
-- pull_request_files, run_deliveries, run_streams, task_pull_requests,
-- transcript_entries) for the release before it, with the trigger that
-- kept the two equal. No release still running reads or writes it.
-- The drops take ACCESS EXCLUSIVE locks on the eight tables, held to the
-- commit: lock_timeout bounds the stall behind a long transaction, past
-- which this migration fails and the pod retries it on its next start.
-- Dropping a column rewrites no row; renaming an index or making a
-- unique index the primary key scans none.
SET LOCAL lock_timeout = '500ms';

DROP TRIGGER _task_key_sync ON agent_sessions;
DROP TRIGGER _task_key_sync ON ntfy_sends;
DROP TRIGGER _task_key_sync ON post_merge_steps;
DROP TRIGGER _task_key_sync ON pull_request_files;
DROP TRIGGER _task_key_sync ON run_deliveries;
DROP TRIGGER _task_key_sync ON run_streams;
DROP TRIGGER _task_key_sync ON task_pull_requests;
DROP TRIGGER _task_key_sync ON transcript_entries;
DROP FUNCTION task_key_sync();

-- The last function naming the column: 202612170749_task_key_not_null
-- left it reading NEW.vikunja_id, which task_key_sync filled.
CREATE OR REPLACE FUNCTION mark_title_only_creation_ask() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
DECLARE
    spec jsonb;
BEGIN
    SELECT a.detail::jsonb INTO spec
    FROM tasks t
    JOIN actions a
      ON a.kind = 'create-task'
     AND t.create_key = 'task:' || split_part(a.target, '/', 3) || '/' || a.value
    WHERE t.task_key = NEW.task_key
    ORDER BY a.id
    LIMIT 1;
    IF spec->>'then' = 'ask'
       AND coalesce(spec->>'description', '') = ''
       AND NEW.body = spec->>'title' THEN
        NEW.ref := 'creation/title-only';
    END IF;
    RETURN NEW;
END $$;

-- Each column's check (<table>_vikunja_id_check) and the indexes on it
-- (agent_sessions_task, ntfy_sends_pkey, post_merge_steps_declared and
-- _bound, pull_request_files_task, run_streams_task and _build,
-- transcript_entries_task) go with it; their task_key twins remain.
ALTER TABLE agent_sessions DROP COLUMN vikunja_id;
ALTER TABLE ntfy_sends DROP COLUMN vikunja_id;
ALTER TABLE post_merge_steps DROP COLUMN vikunja_id;
ALTER TABLE pull_request_files DROP COLUMN vikunja_id;
ALTER TABLE run_deliveries DROP COLUMN vikunja_id;
ALTER TABLE run_streams DROP COLUMN vikunja_id;
ALTER TABLE task_pull_requests DROP COLUMN vikunja_id;
ALTER TABLE transcript_entries DROP COLUMN vikunja_id;

-- ntfy_sends' unique twin becomes its primary key, under the old name.
ALTER TABLE ntfy_sends ADD CONSTRAINT ntfy_sends_pkey PRIMARY KEY USING INDEX ntfy_sends_task_key;

-- The other twins take the names of the indexes they replaced.
ALTER INDEX agent_sessions_task_key RENAME TO agent_sessions_task;
ALTER INDEX post_merge_steps_declared_task_key RENAME TO post_merge_steps_declared;
ALTER INDEX post_merge_steps_bound_task_key RENAME TO post_merge_steps_bound;
ALTER INDEX pull_request_files_task_key RENAME TO pull_request_files_task;
ALTER INDEX run_streams_task_key RENAME TO run_streams_task;
ALTER INDEX run_streams_build_task_key RENAME TO run_streams_build;
ALTER INDEX transcript_entries_task_key RENAME TO transcript_entries_task;
