-- Attachments Gordon holds without Vikunja (nextgen Gordon M5.2b-3): a
-- file the owner uploads in the web app (POST /api/uploads) is copied
-- into task_attachments as it is, for a new task by the worker and for
-- an existing one by the web mode, and never attached in Vikunja.
--
-- vikunja_id is the Vikunja attachment an imported row mirrors, NULL for
-- one only Gordon holds; upload_id is the upload such a row was copied
-- from (UNIQUE: an upload is copied once, which makes the copy
-- idempotent). A row has one or the other (an upload attached in Vikunja
-- before this migration has both). source_path is the Vikunja path a row
-- was read from, empty for one without a Vikunja attachment.
--
-- Additive for the readers: older pods scan vikunja_id as a non-null
-- integer, so a row without one fails their attachment reads until they
-- are replaced (the owner fixes forward).
ALTER TABLE task_attachments ALTER COLUMN vikunja_id DROP NOT NULL;

ALTER TABLE task_attachments ADD COLUMN upload_id bigint UNIQUE REFERENCES uploads (id);

ALTER TABLE task_attachments DROP CONSTRAINT task_attachments_source_path_check;

ALTER TABLE task_attachments ADD CONSTRAINT task_attachments_origin
    CHECK (vikunja_id IS NOT NULL OR upload_id IS NOT NULL);

ALTER TABLE task_attachments ADD CONSTRAINT task_attachments_source_path
    CHECK ((vikunja_id IS NULL) = (source_path = ''));

-- Who stored an upload (the web mode's owner), the author of the
-- attachment it becomes.
ALTER TABLE uploads ADD COLUMN author text NOT NULL DEFAULT '';
