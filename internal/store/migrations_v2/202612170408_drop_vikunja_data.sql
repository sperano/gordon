-- Drops what Gordon kept of Vikunja and stopped reading in
-- 202612170304_stop_reading_vikunja: a task's Vikunja id
-- (tasks.vikunja_id), the import's snapshots (vikunja_imports) and an
-- attachment's Vikunja id and path (task_attachments.vikunja_id,
-- source_path). No release still running reads or writes them.
-- The drops take ACCESS EXCLUSIVE locks on tasks and task_attachments,
-- held to the commit: lock_timeout bounds the stall behind a long
-- transaction, past which this migration fails and the pod retries it on
-- its next start. Dropping a column rewrites no row.
SET LOCAL lock_timeout = '500ms';

-- A new task's key is its Gordon id unless it names one; each existing
-- task keeps its key, a Vikunja id included.
CREATE OR REPLACE FUNCTION tasks_task_key_default() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.task_key := coalesce(NEW.task_key, NEW.id);
    RETURN NEW;
END $$;

-- The CHECK keeping a task without a Vikunja id clear of Vikunja's ids
-- goes with the column, as its unique and positive constraints do.
ALTER TABLE tasks DROP CONSTRAINT tasks_gordon_only_id_floor;
ALTER TABLE tasks DROP COLUMN vikunja_id;

DROP TABLE vikunja_imports;

-- task_attachments_origin (a Vikunja id or an upload) goes with the
-- column: a new attachment is an upload's copy, so it must name its
-- upload. NOT VALID: an attachment imported from Vikunja has none.
ALTER TABLE task_attachments DROP CONSTRAINT task_attachments_source_path;
ALTER TABLE task_attachments DROP CONSTRAINT task_attachments_origin;
ALTER TABLE task_attachments DROP COLUMN vikunja_id;
ALTER TABLE task_attachments DROP COLUMN source_path;
ALTER TABLE task_attachments ADD CONSTRAINT task_attachments_origin
    CHECK (upload_id IS NOT NULL) NOT VALID;
