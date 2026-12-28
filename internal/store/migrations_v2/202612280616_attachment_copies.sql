-- An attachment copied from another task's attachment (an agent's
-- create_task or create_subtasks with copy_attachments): copied_from is
-- the attachment (its id) the row was copied from, NULL for any other
-- row. No foreign key: deleting the source (its task's cascade) leaves
-- the copy, which holds its own content. UNIQUE per task: one source is
-- copied into a task once, which makes the worker's copy idempotent.
--
-- task_attachments_origin now takes either origin. NOT VALID, as it was:
-- an attachment imported from Vikunja has neither. Additive for older
-- pods: they never write copied_from, and every row they insert names
-- its upload.
ALTER TABLE task_attachments ADD COLUMN copied_from bigint CHECK (copied_from > 0);

ALTER TABLE task_attachments ADD CONSTRAINT task_attachments_copy UNIQUE (task_id, copied_from);

ALTER TABLE task_attachments DROP CONSTRAINT task_attachments_origin;
ALTER TABLE task_attachments ADD CONSTRAINT task_attachments_origin
    CHECK (upload_id IS NOT NULL OR copied_from IS NOT NULL) NOT VALID;
