-- The global chat becomes one Gordon-only task (origin 'global-chat'):
-- its conversation is that task's transcript, so the thread, its stream
-- and its hold notices are a task's. The task lives in the reserved
-- project 'global', which routing refuses as a project name; the router
-- takes only an ask on it, and Gordon never writes its status. At most
-- one such task exists.
ALTER TABLE tasks DROP CONSTRAINT tasks_origin_check;
ALTER TABLE tasks ADD CONSTRAINT tasks_origin_check CHECK (origin IN ('cluster-triage', 'global-chat'));
CREATE UNIQUE INDEX tasks_global_chat ON tasks ((origin)) WHERE origin = 'global-chat';

INSERT INTO tasks (project, title, status, mode, origin, create_key)
VALUES ('global', 'Global chat', 'backlog', 'ask', 'global-chat', 'global-chat');

-- global_chat_task_key is the global chat task's task key.
CREATE FUNCTION global_chat_task_key() RETURNS bigint LANGUAGE sql STABLE AS $$
    SELECT task_key FROM tasks WHERE origin = 'global-chat'
$$;

-- The conversation so far, in order, under each entry's own key: an ask
-- the outbox still holds finds its reply recorded by that key. Owner
-- messages and replies are an ask's, as on a task (detail 'ask').
-- The lock holds an older pod's write until this commits, the trigger
-- below with it: an entry is either copied here or by the trigger.
-- lock_timeout bounds the stall behind a long transaction, past which
-- this migration fails and the pod retries it on its next start.
SET LOCAL lock_timeout = '500ms';
LOCK TABLE global_chat_entries IN SHARE ROW EXCLUSIVE MODE;
SELECT transcript_lock(global_chat_task_key());
INSERT INTO transcript_entries (vikunja_id, at, source, kind, author, detail, body, key)
SELECT global_chat_task_key(), at, 'gordon',
    CASE role WHEN 'owner' THEN 'owner_message' ELSE 'agent_reply' END, author, 'ask', body, key
FROM global_chat_entries ORDER BY id
ON CONFLICT (key) DO NOTHING;

-- Until every pod runs this version, an older one still records its
-- global chat entries in global_chat_entries: the task's transcript
-- gets each of them too. A later migration drops the table, and this.
CREATE FUNCTION global_chat_entry_copy() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
DECLARE
    task bigint := global_chat_task_key();
BEGIN
    PERFORM transcript_lock(task);
    INSERT INTO transcript_entries (vikunja_id, at, source, kind, author, detail, body, key)
    VALUES (task, NEW.at, 'gordon',
        CASE NEW.role WHEN 'owner' THEN 'owner_message' ELSE 'agent_reply' END, NEW.author, 'ask', NEW.body, NEW.key)
    ON CONFLICT (key) DO NOTHING;
    RETURN NULL;
END $$;

CREATE TRIGGER global_chat_entry_copy AFTER INSERT ON global_chat_entries
    FOR EACH ROW EXECUTE FUNCTION global_chat_entry_copy();

-- The other way too: an older pod's ask recovery and /v2/chat read
-- global_chat_entries, so an owner message or reply a newer pod records
-- under a chat's key gets a row there. A later migration drops this
-- with the table.
CREATE FUNCTION global_chat_entry_mirror() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    IF NEW.vikunja_id = global_chat_task_key() THEN
        INSERT INTO global_chat_entries (at, role, author, body, key)
        VALUES (NEW.at, CASE NEW.kind WHEN 'owner_message' THEN 'owner' ELSE 'assistant' END, NEW.author,
            NEW.body, NEW.key)
        ON CONFLICT (key) DO NOTHING;
    END IF;
    RETURN NULL;
END $$;

CREATE TRIGGER global_chat_entry_mirror AFTER INSERT ON transcript_entries
    FOR EACH ROW WHEN (NEW.key LIKE 'global-chat/%' AND NEW.kind IN ('owner_message', 'agent_reply') AND NEW.body <> '')
    EXECUTE FUNCTION global_chat_entry_mirror();
