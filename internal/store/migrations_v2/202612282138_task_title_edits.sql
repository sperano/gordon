-- The owner's title edit in the web app (store.EditTaskTitle).
-- title_edited_at and title_edited_by: the last such edit and who made
-- it (NULL before one).
--
-- Additive: older pods never read the new columns, and no write of
-- theirs sets them.
ALTER TABLE tasks ADD COLUMN title_edited_at timestamptz;
ALTER TABLE tasks ADD COLUMN title_edited_by text;

-- An edit joins the task's transcript as a command entry (detail
-- 'edit-title', body the new title), written as the function's owner:
-- the web role, which makes the edit, inserts no transcript entry
-- itself, as transcript_description_edit does for a description.
CREATE FUNCTION transcript_title_edit() RETURNS trigger LANGUAGE plpgsql
SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    PERFORM transcript_lock(NEW.id);
    INSERT INTO transcript_entries (task_key, source, kind, author, detail, body)
    VALUES (NEW.id, 'gordon', 'command', coalesce(NEW.title_edited_by, ''), 'edit-title', NEW.title);
    RETURN NULL;
END $$;

CREATE TRIGGER transcript_title_edit AFTER UPDATE OF title_edited_at ON tasks
    FOR EACH ROW WHEN (NEW.title_edited_at IS DISTINCT FROM OLD.title_edited_at)
    EXECUTE FUNCTION transcript_title_edit();
