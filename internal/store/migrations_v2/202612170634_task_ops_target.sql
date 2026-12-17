-- A task of mode ops names its ops target: the backend its run may
-- change (cluster, aws or ansible), which the owner's web command sets
-- with the mode (create-task, set-mode). Any other mode has none. The
-- retired modes aws-apply and ansible-apply stay allowed in tasks.mode,
-- so a pod of the previous release still running during the rollout
-- writes what it did. When it starts, the worker moves the tasks a
-- retired label mode's label routed to ops and that mode's target, and
-- sets the other rows of a retired mode (and ops without a target) to do
-- (store.MoveLabelledOpsTasks). Adding a column without a
-- default rewrites no row; its CHECK holds every existing row (all
-- NULL). lock_timeout bounds the stall behind a long transaction, past
-- which this migration fails and the pod retries it on its next start.
SET LOCAL lock_timeout = '500ms';
ALTER TABLE tasks ADD COLUMN ops_target text
    CONSTRAINT tasks_ops_target CHECK (ops_target IS NULL OR (ops_target IN ('cluster', 'aws', 'ansible') AND mode = 'ops'));
