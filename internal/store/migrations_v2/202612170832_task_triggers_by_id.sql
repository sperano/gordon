-- Points the triggers that write a task's thread or snooze at the
-- task_key columns, naming the task by its Gordon id (tasks.id).
--
-- 202612170749_task_key_not_null defined them to write tasks.task_key
-- into task_key; 202612170633_key_tasks_by_id leaves them as it finds
-- them, as a database applies those two in either order (a fresh one by
-- name, a deployed one in the order the releases reach it, past
-- 202612192226_drop_task_key_vikunja_id), so this migration, keyed
-- after both, gives every database the same
-- definitions: task_key holds the Gordon id, and none of them reads
-- tasks.task_key, so its later drop breaks none of them. Each is
-- otherwise unchanged.
--
-- One trigger still reads tasks.task_key: mark_title_only_creation_ask
-- matches it to NEW.vikunja_id (correct while every task_key equals its
-- id). Its stamped migration (202612170013_title_only_creation_asks)
-- creates it without OR REPLACE and may still be applied after this
-- one, so the migration dropping tasks.task_key and the vikunja_id
-- columns redefines it, to match tasks.id to NEW.task_key.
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
