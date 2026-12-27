-- An ask's answer notifies the owner even when it leaves its task's
-- status as it was (a do task in the backlog, queued, waiting on the
-- owner already, in review or ready to merge: a status a move would
-- break or not change), so every answer reaches the bell.
--
-- notify_task is the notification the status trigger of
-- 202612170228_web_push writes, as a function of the task and the kind:
-- it supersedes the task's unread notifications, adds the new one and
-- queues its web-push action while a browser is subscribed. The
-- trigger now calls it, unchanged in effect; the worker calls it for
-- an answer through ask_answer_notification (its EXECUTE is granted by
-- Grant), which notifies with kind waiting_on_you: the owner has an
-- answer to read.
CREATE FUNCTION notify_task(task bigint, project text, kind text) RETURNS void LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
DECLARE
    note bigint;
BEGIN
    UPDATE notifications SET read_at = now() WHERE task_id = notify_task.task AND read_at IS NULL;
    INSERT INTO notifications (task_id, kind) VALUES (notify_task.task, notify_task.kind) RETURNING id INTO note;
    IF EXISTS (SELECT 1 FROM push_subscriptions) THEN
        INSERT INTO actions (inbox_id, key, kind, target, family, project)
        SELECT i.id, 'web-push:gordon/notification/' || note, 'web-push', 'gordon/notification/' || note,
               'web-push', notify_task.project
        FROM inbox i WHERE i.delivery_key = 'gordon/web-push'
        ON CONFLICT (inbox_id, key) DO NOTHING;
    END IF;
END $$;

REVOKE ALL ON FUNCTION notify_task(bigint, text, text) FROM PUBLIC;

CREATE OR REPLACE FUNCTION task_status_notification() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    PERFORM notify_task(NEW.id, NEW.project, NEW.status);
    RETURN NULL;
END $$;

-- ask_answer_notification notifies the owner of an answer on task, a
-- task row (the caller picks it: store.RecordAskReply); a task without
-- a row notifies nothing.
CREATE FUNCTION ask_answer_notification(task bigint) RETURNS void LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    PERFORM notify_task(t.id, t.project, 'waiting_on_you') FROM tasks t WHERE t.id = ask_answer_notification.task;
END $$;

REVOKE ALL ON FUNCTION ask_answer_notification(bigint) FROM PUBLIC;
