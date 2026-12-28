-- A planning request handed to a plan run (run.TaskPlan): the ask lane
-- found the project Session busy, and the project runs its plans in
-- their own Kelos Task.
--
--   handed    the request was handed off: it is never posted to the
--             Session, and the task's other asks wait while it is
--             pending (store.PlanRunActive);
--   run_name  the plan run a decision dispatched for it ('' before),
--             whose Task gone before it finished fails the request
--             (store.ObserveRun).
--
-- Additive: older pods never read the new columns, and a row they write
-- keeps the defaults (a request on its Session).
ALTER TABLE task_planning ADD COLUMN handed boolean NOT NULL DEFAULT false;
ALTER TABLE task_planning ADD COLUMN run_name text NOT NULL DEFAULT '';

CREATE INDEX task_planning_run_name ON task_planning (run_name) WHERE run_name <> '';
