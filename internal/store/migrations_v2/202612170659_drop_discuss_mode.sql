-- The discuss (plan) task mode is gone: a task is ask, do or ops (the
-- retired aws-apply and ansible-apply stay allowed, as
-- 202612170634_task_ops_target.sql says), and its agent's subtasks are all
-- proposals in do. A discuss task, subtask or project default becomes do
-- (a run on a task used to be read-only in discuss; a do on a task not
-- started now starts it). The three mode checks still admit discuss, so
-- a pod of the previous release still running during the rollout writes
-- what it did; each worker start repeats this rewrite
-- (store.RetireDiscussRows), so a discuss row such a pod wrote after
-- this migration becomes do too. A later migration drops the value from
-- the checks once no pod of that release runs.
UPDATE tasks SET mode = 'do' WHERE mode = 'discuss';

-- A discuss subtask was approved at its creation, for a read-only run.
-- One not started yet (no task row, or its row in the backlog or
-- queued: a start still waiting, no run yet) would now start an
-- implementation run the owner never approved: it goes back to
-- proposed, for the owner's go as do. One started keeps its state: its
-- run is recorded and the parent's state shows it.
UPDATE agent_subtasks a SET mode = 'do',
    state = CASE WHEN u.unstarted THEN 'proposed' ELSE a.state END,
    decided_by = CASE WHEN u.unstarted THEN '' ELSE a.decided_by END,
    decided_at = CASE WHEN u.unstarted THEN NULL ELSE a.decided_at END
    FROM (SELECT id, state = 'approved' AND NOT EXISTS (SELECT 1 FROM tasks t
            WHERE t.task_key = s.subtask AND t.status NOT IN ('backlog', 'queued')) AS unstarted
        FROM agent_subtasks s WHERE mode = 'discuss') u
    WHERE a.id = u.id;

UPDATE project_settings SET default_mode = 'do' WHERE default_mode = 'discuss';
