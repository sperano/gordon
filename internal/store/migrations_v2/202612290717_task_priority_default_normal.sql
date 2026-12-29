-- Every task has a priority: normal unless the owner sets another. The
-- column defaults to normal, so a row inserted without one (the task
-- sync, the alert pass) gets it, and the tasks without one become
-- normal. The column stays nullable: a pod older than this migration
-- still writes NULL for a task created without a priority during a
-- rolling deployment, and store.storedPriority reads NULL as normal.
-- The ALTER TABLE takes an ACCESS EXCLUSIVE lock on tasks: lock_timeout
-- bounds the stall behind a long transaction, past which this migration
-- fails and the pod retries it on its next start.
SET LOCAL lock_timeout = '500ms';
ALTER TABLE tasks ALTER COLUMN priority SET DEFAULT 'normal';
UPDATE tasks SET priority = 'normal' WHERE priority IS NULL;
