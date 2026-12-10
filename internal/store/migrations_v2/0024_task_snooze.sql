-- Snoozes: the owner defers a task without a new status. snoozed_until is
-- a timed snooze (a number of days, or a chosen date): the task leaves the
-- inbox until then. snoozed_for_blockers is a snooze until every task
-- blocking it is settled (done or won't do). Neither touches the status,
-- the board or Vikunja: the inbox query reads them (store.TaskQuery's
-- Actionable), and the web role writes them (store.SnoozeTask).
ALTER TABLE tasks
    ADD COLUMN snoozed_until        timestamptz,
    ADD COLUMN snoozed_for_blockers boolean NOT NULL DEFAULT false;

-- A timed snooze ends early on new activity: an owner message, a run's
-- event, a pull request's event or review. Every such entry goes through
-- the transcript (the worker's decisions, the runs trigger), so one
-- trigger there sees them all, old application pods' writes included.
-- It runs as the function's owner, so no writer role needs an UPDATE on
-- tasks for it; search_path is pinned as in subtask_wake_cancel.
CREATE FUNCTION task_snooze_activity() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    UPDATE tasks SET snoozed_until = NULL
    WHERE vikunja_id = NEW.vikunja_id AND snoozed_until IS NOT NULL;
    RETURN NULL;
END $$;

CREATE TRIGGER task_snooze_activity AFTER INSERT ON transcript_entries
    FOR EACH ROW WHEN (NEW.kind IN ('owner_message', 'run_event', 'pr_event', 'review_verdict'))
    EXECUTE FUNCTION task_snooze_activity();

-- A snooze until the blockers settle ends when the last open one does:
-- it gets done or won't do, or its blocked-by relation is removed.
CREATE FUNCTION task_snooze_unblock(blocked bigint[]) RETURNS void LANGUAGE sql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
    UPDATE tasks t SET snoozed_for_blockers = false
    WHERE t.id = ANY(blocked) AND t.snoozed_for_blockers AND NOT EXISTS (
        SELECT 1 FROM task_relations r JOIN tasks b ON b.id = r.other_id
        WHERE r.task_id = t.id AND r.kind = 'blocked_by' AND b.status NOT IN ('done', 'wont_do'))
$$;

-- Only the triggers below call it (as its owner): no role may clear a
-- snooze through it.
REVOKE ALL ON FUNCTION task_snooze_unblock(bigint[]) FROM PUBLIC;

CREATE FUNCTION task_snooze_blocker_settled() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    PERFORM task_snooze_unblock(ARRAY(
        SELECT task_id FROM task_relations WHERE other_id = NEW.id AND kind = 'blocked_by'));
    RETURN NULL;
END $$;

CREATE TRIGGER task_snooze_blocker_settled AFTER UPDATE OF status ON tasks
    FOR EACH ROW WHEN (NEW.status IN ('done', 'wont_do') AND OLD.status NOT IN ('done', 'wont_do'))
    EXECUTE FUNCTION task_snooze_blocker_settled();

-- It locks the blocked task first: a snooze being written
-- (store.SnoozeTask, which locks it too) commits before the check reads
-- the flag, or reads the relation already gone and is refused.
CREATE FUNCTION task_snooze_blocker_removed() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    PERFORM 1 FROM tasks WHERE id = OLD.task_id FOR NO KEY UPDATE;
    PERFORM task_snooze_unblock(ARRAY[OLD.task_id]);
    RETURN NULL;
END $$;

CREATE TRIGGER task_snooze_blocker_removed AFTER DELETE ON task_relations
    FOR EACH ROW WHEN (OLD.kind = 'blocked_by') EXECUTE FUNCTION task_snooze_blocker_removed();
