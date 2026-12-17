-- Points the triggers that write a task's thread or snooze at the
-- task_key columns, naming the task by its Gordon id (tasks.id).
--
-- 202612170633_key_tasks_by_id defined them to write the Gordon id into
-- vikunja_id; 202612170749_task_key_not_null, to write tasks.task_key
-- into task_key. A database applies those two in either order (a fresh
-- one by name, a deployed one in the order the releases reach it), so
-- this migration, keyed after both, gives every database the same
-- definitions: task_key holds the Gordon id, and tasks.task_key is read
-- nowhere, so its later drop breaks none of them. Each is otherwise
-- unchanged.
CREATE OR REPLACE FUNCTION transcript_subtask_event(child bigint, parent bigint, change text)
RETURNS void LANGUAGE sql AS $$
    SELECT transcript_lock(parent);
    INSERT INTO transcript_entries (task_key, source, kind, detail, ref, body)
    SELECT parent, 'gordon', 'subtask_event', change, child::text, c.title
    FROM tasks c WHERE c.id = child AND EXISTS (SELECT 1 FROM tasks p WHERE p.id = parent)
$$;

CREATE OR REPLACE FUNCTION task_snooze_activity() RETURNS trigger LANGUAGE plpgsql
SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    UPDATE tasks SET snoozed_until = NULL
    WHERE id = NEW.task_key AND snoozed_until IS NOT NULL;
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION transcript_description_edit() RETURNS trigger LANGUAGE plpgsql
SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    PERFORM transcript_lock(NEW.id);
    INSERT INTO transcript_entries (task_key, source, kind, author, detail, body)
    VALUES (NEW.id, 'gordon', 'command', coalesce(NEW.description_edited_by, ''), 'edit-description',
        coalesce(NEW.description, ''));
    RETURN NULL;
END $$;
