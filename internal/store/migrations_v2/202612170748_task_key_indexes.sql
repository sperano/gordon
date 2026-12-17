-- Builds the task_key indexes, once 202612170747_task_key_backfill has
-- filled the column. CREATE INDEX takes SHARE: every pod keeps reading
-- these tables while an index builds, and a write waits for its commit.
SET LOCAL lock_timeout = '500ms';

-- The task_key twins of the vikunja_id indexes: this release's lookups
-- and conflict targets. The vikunja_id ones stay for the previous
-- release until the later migration drops them with their column.
CREATE INDEX agent_sessions_task_key ON agent_sessions (task_key, updated_at);
CREATE UNIQUE INDEX ntfy_sends_task_key ON ntfy_sends (task_key, head_sha, attempt);
CREATE UNIQUE INDEX post_merge_steps_declared_task_key ON post_merge_steps (task_key, position)
    WHERE merge_sha IS NULL;
CREATE UNIQUE INDEX post_merge_steps_bound_task_key ON post_merge_steps (task_key, merge_sha, position)
    WHERE merge_sha IS NOT NULL;
CREATE INDEX pull_request_files_task_key ON pull_request_files (task_key);
CREATE INDEX run_streams_task_key ON run_streams (task_key, created_at);
CREATE INDEX run_streams_build_task_key ON run_streams (run_name) WHERE task_key = 0;
CREATE INDEX transcript_entries_task_key ON transcript_entries (task_key, id);
