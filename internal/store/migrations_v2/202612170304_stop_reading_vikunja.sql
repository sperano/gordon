-- Gordon stops reading what it kept of Vikunja. This release no longer
-- reads a task's Vikunja id (tasks.vikunja_id), the import's snapshots
-- (vikunja_imports) nor an attachment's Vikunja id and path
-- (task_attachments.vikunja_id, source_path); the previous release still
-- reads them, so a later migration drops them once no pod of it runs.
-- What no release reads any more goes now.

-- A task's key (what every table naming a task by key holds) was its
-- Vikunja id when it had one, its Gordon id otherwise. It is now a plain
-- column: each existing task keeps its key, and a new task's is its
-- Gordon id, as before. The previous release never writes it; a row it
-- inserts with a Vikunja id (a status change's seed) still takes that id
-- as its key until the later migration drops the column.
-- The locks below (ACCESS EXCLUSIVE on tasks, held to the commit) stop
-- every pod's task traffic, so this migration is DDL only: SET NOT NULL's
-- scan is its one pass over tasks, and the creators' backfill is the
-- next migration (202612170338_backfill_task_creators), under row locks.
-- lock_timeout bounds the stall behind a long transaction, past which
-- this migration fails and the pod retries it on its next start.
SET LOCAL lock_timeout = '500ms';
ALTER TABLE tasks ALTER COLUMN task_key DROP EXPRESSION;
ALTER TABLE tasks ALTER COLUMN task_key SET NOT NULL;

CREATE FUNCTION tasks_task_key_default() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.task_key := coalesce(NEW.task_key, NEW.vikunja_id, NEW.id);
    RETURN NEW;
END $$;

CREATE TRIGGER tasks_task_key_default BEFORE INSERT ON tasks
    FOR EACH ROW EXECUTE FUNCTION tasks_task_key_default();

-- created_by: who created a task imported from Vikunja (the owner checks
-- of the router read it), filled by the next migration; NULL for a task
-- Gordon created (its create_key says so).
ALTER TABLE tasks ADD COLUMN created_by text CHECK (created_by <> '');

-- An attachment's Vikunja path is no longer written: an upload's copy
-- leaves it to its default.
ALTER TABLE task_attachments ALTER COLUMN source_path SET DEFAULT '';

-- Read by no release.
DROP TABLE vikunja_project_imports;
ALTER TABLE tasks DROP COLUMN vikunja_run_names;
ALTER TABLE transcript_entries DROP COLUMN source_updated_at;

-- The subtask events no longer skip the retired import's transactions
-- (gordon.import): nothing sets it any more.
CREATE OR REPLACE FUNCTION transcript_subtask_link() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM transcript_subtask_event(NEW.task_id, NEW.other_id, 'added');
    ELSE
        PERFORM transcript_subtask_event(OLD.task_id, OLD.other_id, 'removed');
    END IF;
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION transcript_subtask_status() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM transcript_subtask_event(NEW.id, r.other_id, NEW.status)
    FROM task_relations r WHERE r.task_id = NEW.id AND r.kind = 'parent';
    RETURN NULL;
END $$;
