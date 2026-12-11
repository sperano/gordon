-- Task descriptions held by Gordon (nextgen Gordon M5.2b-2): the row's
-- description (0013) is what the web app, the agent MCP server's get_task
-- and run prompts read, no longer Vikunja's.
--
-- description_format: 'html' for a description from Vikunja (the task
-- sync fills it while it is unset, the import refreshes it, a create-task
-- stamps the HTML it sent), 'markdown' for one edited in Gordon, which
-- neither the sync nor the import overwrites. description_edited_at and
-- description_edited_by: the last edit in Gordon and who made it (NULL
-- before one).
--
-- Additive: older pods never read the new columns. Their description
-- writes (the import's) leave description_format as it is, so while they
-- run, an import can overwrite a description edited in Gordon with
-- Vikunja's HTML and leave it marked 'markdown'; the import of this
-- version keeps an edited one.
ALTER TABLE tasks ADD COLUMN description_format text NOT NULL DEFAULT 'html'
    CHECK (description_format IN ('html', 'markdown'));
ALTER TABLE tasks ADD COLUMN description_edited_at timestamptz;
ALTER TABLE tasks ADD COLUMN description_edited_by text;

-- An edit in Gordon joins the task's transcript as a command entry
-- (detail 'edit-description', body the new Markdown), written as the
-- function's owner: the web role, which makes the edit, inserts no
-- transcript entry itself. A task without a Vikunja id has no transcript
-- to write to yet (transcript_entries is keyed by it). search_path is
-- pinned to the migration's, as 0015's definer does.
CREATE FUNCTION transcript_description_edit() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    IF NEW.vikunja_id IS NULL THEN
        RETURN NULL;
    END IF;
    PERFORM transcript_lock(NEW.vikunja_id);
    INSERT INTO transcript_entries (vikunja_id, source, kind, author, detail, body)
    VALUES (NEW.vikunja_id, 'gordon', 'command', coalesce(NEW.description_edited_by, ''), 'edit-description',
        coalesce(NEW.description, ''));
    RETURN NULL;
END $$;

CREATE TRIGGER transcript_description_edit AFTER UPDATE OF description_edited_at ON tasks
    FOR EACH ROW WHEN (NEW.description_edited_at IS DISTINCT FROM OLD.description_edited_at)
    EXECUTE FUNCTION transcript_description_edit();
