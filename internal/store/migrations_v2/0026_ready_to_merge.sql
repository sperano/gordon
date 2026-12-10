-- A task in review whose pull request's head the readiness gate found
-- ready to merge has its own status, ready_to_merge, apart from review.
-- Older pods write only the statuses the check already allowed, but they
-- cannot read a ready_to_merge row: during a rolling deployment, once a
-- new pod sets one, an older pod's web reads that include the task (the
-- inbox, the board, a list) fail until it is replaced.
-- Dropping and adding the check both take an ACCESS EXCLUSIVE lock on
-- tasks. While that request waits behind a long transaction holding any
-- lock on tasks, every later read and write of tasks queues behind it;
-- lock_timeout bounds that stall to half a second, after which this
-- migration fails and the pod retries it on its next start. The new
-- check is added NOT VALID, so adding it scans no row under that lock;
-- 0027 validates it under a lock that lets reads and writes go on.
SET LOCAL lock_timeout = '500ms';
ALTER TABLE tasks DROP CONSTRAINT tasks_status_check;
ALTER TABLE tasks ADD CONSTRAINT tasks_status_check CHECK (status IN
    ('backlog', 'queued', 'running', 'waiting_on_you', 'review', 'ready_to_merge', 'done', 'wont_do')) NOT VALID;
