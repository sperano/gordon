-- Drops tasks.task_key: since 202612170633_key_tasks_by_id every
-- reference to a task holds its Gordon id (tasks.id) and task_key only
-- equalled it for the release before. A pod of that release still
-- reads it in its alert pass during the rollout: that pass fails from
-- this drop until the pod is replaced, and retries on its next tick.
-- Its unique index (tasks_task_key) goes with it, and so does the
-- trigger filling it on insert (tasks_task_key_default) with its
-- function. The receiver's column grant on it goes with the column.
-- The DROP COLUMN takes an ACCESS EXCLUSIVE lock on tasks, held to the
-- commit, and rewrites no row: lock_timeout bounds the stall behind a
-- long transaction, past which this migration fails and the pod
-- retries it on its next start.
SET LOCAL lock_timeout = '500ms';

-- The last function reading the column: it matched the task by its key
-- (equal to its id since 202612170633_key_tasks_by_id), now by its id.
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
    WHERE t.id = NEW.task_key
    ORDER BY a.id
    LIMIT 1;
    IF spec->>'then' = 'ask'
       AND coalesce(spec->>'description', '') = ''
       AND NEW.body = spec->>'title' THEN
        NEW.ref := 'creation/title-only';
    END IF;
    RETURN NEW;
END $$;

DROP TRIGGER tasks_task_key_default ON tasks;
DROP FUNCTION tasks_task_key_default();
DROP INDEX tasks_task_key;
ALTER TABLE tasks DROP COLUMN task_key;
