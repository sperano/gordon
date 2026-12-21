-- A task's middle priority is normal, no longer medium: the priorities
-- are low, normal, high and urgent. The column takes normal and still
-- accepts medium. Existing medium rows are left as they are, so a pod
-- older than this migration, which knows no normal, still reads them
-- during a rolling deployment; store.TaskView reads medium as normal.
-- ALTER TABLE takes an ACCESS EXCLUSIVE lock on tasks: lock_timeout
-- bounds the stall behind a long transaction, past which this migration
-- fails and the pod retries it on its next start.
SET LOCAL lock_timeout = '500ms';
ALTER TABLE tasks DROP CONSTRAINT tasks_priority_check;
ALTER TABLE tasks ADD CONSTRAINT tasks_priority_check
    CHECK (priority IN ('low', 'normal', 'high', 'urgent', 'medium'));
