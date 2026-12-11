-- The owner's notifications in the web app: one row each time a task
-- enters a status that needs the owner (waiting_on_you, ready_to_merge),
-- the inbox's own sections. read_at is when the owner read it (the web
-- app's bell, or the task's page); NULL while unread.
--
-- Rows are written by a trigger on the task's status, not by the
-- router, for the reason the transcript's run and subtask events are:
-- every path that writes a status (Complete, the observer, the task
-- sync, old pods during a rollout) feeds it without remembering to. It
-- runs as the function's owner, so no writer role needs an INSERT here;
-- the web role reads the table and updates read_at
-- (store.MarkNotificationsRead).
--
-- Rows are kept, like the transcript's: a task gets one per change into
-- these two statuses (a handful in its life), so the table grows far
-- slower than transcript_entries. Deleting a task only sets deleted_at
-- and keeps its rows (the reads leave them out); ON DELETE CASCADE
-- removes them only if a task row is ever hard-deleted.
CREATE TABLE notifications (
    id      bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    task_id bigint      NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    kind    text        NOT NULL CHECK (kind IN ('waiting_on_you', 'ready_to_merge')),
    at      timestamptz NOT NULL DEFAULT now(),
    read_at timestamptz
);

-- The unread count and the per-task supersede below read only these.
CREATE INDEX notifications_unread ON notifications (task_id) WHERE read_at IS NULL;

-- A task's new notification supersedes its unread ones: the bell holds
-- at most one unread notification per task, its latest status.
CREATE FUNCTION task_status_notification() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    UPDATE notifications SET read_at = now() WHERE task_id = NEW.id AND read_at IS NULL;
    INSERT INTO notifications (task_id, kind) VALUES (NEW.id, NEW.status);
    RETURN NULL;
END $$;

-- Only a change of status notifies: a task the sync inserts already in
-- one of these statuses (an import, a first sync) does not.
-- CREATE TRIGGER takes a SHARE ROW EXCLUSIVE lock on tasks: lock_timeout
-- bounds the stall behind a long transaction, past which this migration
-- fails and the pod retries it on its next start.
SET LOCAL lock_timeout = '500ms';
CREATE TRIGGER task_status_notification AFTER UPDATE OF status ON tasks
    FOR EACH ROW WHEN (NEW.status IN ('waiting_on_you', 'ready_to_merge') AND OLD.status IS DISTINCT FROM NEW.status)
    EXECUTE FUNCTION task_status_notification();
