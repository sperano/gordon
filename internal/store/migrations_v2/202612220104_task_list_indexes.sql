-- Index the task pages' and the board's reads. task_pull_requests_task
-- serves TaskPullRequests and PullRequestsOf (by task, the highest
-- number first); tasks_lane_order serves Tasks' per-lane reads, each
-- status's tasks not deleted, the most recently changed (then the highest
-- id) first. A plain CREATE INDEX (the migration runs in a transaction)
-- holds off writers while it builds, so it gives up rather than queue
-- behind them; the next start retries it.
SET LOCAL lock_timeout = '500ms';
CREATE INDEX IF NOT EXISTS task_pull_requests_task ON task_pull_requests (task_key, number DESC);
CREATE INDEX IF NOT EXISTS tasks_lane_order ON tasks (status, updated_at DESC, id DESC) WHERE deleted_at IS NULL;
