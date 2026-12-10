-- A task in review whose pull request's head the readiness gate found
-- ready to merge has its own status, ready_to_merge, apart from review.
-- Widening the check is safe with older pods, which write only the
-- statuses it already allowed. The new check is added NOT VALID, so
-- adding it scans no row under the ACCESS EXCLUSIVE lock; 0026 validates
-- it under a lock that lets reads and writes go on.
ALTER TABLE tasks DROP CONSTRAINT tasks_status_check;
ALTER TABLE tasks ADD CONSTRAINT tasks_status_check CHECK (status IN
    ('backlog', 'queued', 'running', 'waiting_on_you', 'review', 'ready_to_merge', 'done', 'wont_do')) NOT VALID;
