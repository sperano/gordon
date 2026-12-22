-- Index the label and project reads. task_labels_title serves the reads
-- of the tasks carrying one label (the alert triage's and the cluster
-- triage's), which then read only those tasks' descriptions; the primary
-- key (task_id, title) serves only a task's own labels. tasks_project
-- serves the reads of one project's tasks, the newest first
-- (PushRuleTasks, MarkedTasks), and TaskProjects' walk over the projects.
-- A plain CREATE INDEX (the migration runs in a transaction) holds off
-- writers while it builds, so it gives up rather than queue behind them;
-- the next start retries it.
SET LOCAL lock_timeout = '500ms';
CREATE INDEX IF NOT EXISTS task_labels_title ON task_labels (title, task_id);
CREATE INDEX IF NOT EXISTS tasks_project ON tasks (project, id DESC);
