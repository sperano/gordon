-- A task's middle priority is normal, no longer medium: the priorities
-- are low, normal, high and urgent. Existing medium rows become normal.
-- The column still accepts medium, which a pod older than this migration
-- writes during a rolling deployment; store.TaskView reads it as normal.
-- ALTER TABLE takes an ACCESS EXCLUSIVE lock on tasks: lock_timeout
-- bounds the stall behind a long transaction, past which this migration
-- fails and the pod retries it on its next start.
SET LOCAL lock_timeout = '500ms';
ALTER TABLE tasks DROP CONSTRAINT tasks_priority_check;
UPDATE tasks SET priority = 'normal' WHERE priority = 'medium';
ALTER TABLE tasks ADD CONSTRAINT tasks_priority_check
    CHECK (priority IN ('low', 'normal', 'high', 'urgent', 'medium'));
