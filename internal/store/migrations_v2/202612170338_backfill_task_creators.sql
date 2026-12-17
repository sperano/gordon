-- Copies each imported task's creator from its import snapshot into
-- tasks.created_by, added by 202612170304_stop_reading_vikunja. Its own
-- migration, so the backfill holds row locks (ROW EXCLUSIVE on tasks)
-- rather than the previous migration's ACCESS EXCLUSIVE: reads and new
-- tasks go on while it runs. It sets no status, so no status trigger fires.
-- lock_timeout bounds its wait on a task row another transaction holds,
-- past which this migration fails and the pod retries it on its next start.
SET LOCAL lock_timeout = '500ms';
UPDATE tasks t SET created_by = nullif(i.snapshot->'created_by'->>'username', '')
FROM vikunja_imports i WHERE i.task_id = t.id;
