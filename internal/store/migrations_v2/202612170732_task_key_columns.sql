-- Renames the vikunja_id column of every table naming a task by its key
-- (agent_sessions, ntfy_sends, post_merge_steps, pull_request_files,
-- run_deliveries, run_streams, task_pull_requests, transcript_entries)
-- to task_key, what it has held since tasks were keyed by their Gordon
-- id (tasks.task_key). A run stream of a build Task keeps 0: it belongs
-- to no task.
--
-- Additive: the previous release still reads and writes vikunja_id while
-- this one reads and writes task_key, so each table gets task_key beside
-- vikunja_id and a trigger keeps the two equal, whichever one an INSERT
-- or UPDATE sets. A later migration drops vikunja_id, its constraints and
-- indexes and the trigger once no pod of the previous release runs.
--
-- The rename takes four migrations, so no table stays ACCESS EXCLUSIVE
-- locked while its rows are rewritten or scanned (each migration holds
-- its locks to its commit):
--   1. this one adds the column, its checks NOT VALID and the sync
--      trigger: catalog changes only, no scan;
--   2. 202612170747_task_key_backfill fills the existing rows and
--      validates the checks, under locks that let every pod read and
--      write the tables;
--   3. 202612170748_task_key_indexes builds the task_key indexes, under
--      locks that let every pod read them;
--   4. 202612170749_task_key_not_null sets NOT NULL, proved by the
--      validated check without a scan, and points the functions naming
--      the column at task_key.
-- lock_timeout bounds each one's wait behind a long transaction, past
-- which it fails and the pod retries it on its next start.
SET LOCAL lock_timeout = '500ms';

-- task_key_sync copies the column an INSERT left NULL, or an UPDATE
-- changed, into the other one. It fires before every other BEFORE
-- trigger (they fire by name, and "_" sorts before letters), so those
-- read both columns filled whichever release wrote the row.
CREATE FUNCTION task_key_sync() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.vikunja_id IS DISTINCT FROM OLD.vikunja_id
        AND NEW.task_key IS NOT DISTINCT FROM OLD.task_key THEN
        NEW.task_key := NEW.vikunja_id;
    ELSE
        NEW.task_key := coalesce(NEW.task_key, NEW.vikunja_id);
        NEW.vikunja_id := NEW.task_key;
    END IF;
    RETURN NEW;
END $$;

-- <table>_task_key_not_null stands in for NOT NULL until the backfill:
-- NOT VALID, it holds every new row (the sync fills both columns) but
-- skips the existing ones; 202612170749_task_key_not_null drops it.
ALTER TABLE agent_sessions ADD COLUMN task_key bigint,
    ADD CONSTRAINT agent_sessions_task_key_check CHECK (task_key > 0) NOT VALID,
    ADD CONSTRAINT agent_sessions_task_key_not_null CHECK (task_key IS NOT NULL) NOT VALID;
ALTER TABLE ntfy_sends ADD COLUMN task_key bigint,
    ADD CONSTRAINT ntfy_sends_task_key_check CHECK (task_key > 0) NOT VALID,
    ADD CONSTRAINT ntfy_sends_task_key_not_null CHECK (task_key IS NOT NULL) NOT VALID;
ALTER TABLE post_merge_steps ADD COLUMN task_key bigint,
    ADD CONSTRAINT post_merge_steps_task_key_check CHECK (task_key > 0) NOT VALID,
    ADD CONSTRAINT post_merge_steps_task_key_not_null CHECK (task_key IS NOT NULL) NOT VALID;
ALTER TABLE pull_request_files ADD COLUMN task_key bigint,
    ADD CONSTRAINT pull_request_files_task_key_check CHECK (task_key > 0) NOT VALID,
    ADD CONSTRAINT pull_request_files_task_key_not_null CHECK (task_key IS NOT NULL) NOT VALID;
ALTER TABLE run_deliveries ADD COLUMN task_key bigint,
    ADD CONSTRAINT run_deliveries_task_key_check CHECK (task_key > 0) NOT VALID,
    ADD CONSTRAINT run_deliveries_task_key_not_null CHECK (task_key IS NOT NULL) NOT VALID;
ALTER TABLE run_streams ADD COLUMN task_key bigint,
    ADD CONSTRAINT run_streams_task_key_check CHECK (task_key >= 0) NOT VALID,
    ADD CONSTRAINT run_streams_task_key_not_null CHECK (task_key IS NOT NULL) NOT VALID;
ALTER TABLE task_pull_requests ADD COLUMN task_key bigint,
    ADD CONSTRAINT task_pull_requests_task_key_check CHECK (task_key > 0) NOT VALID,
    ADD CONSTRAINT task_pull_requests_task_key_not_null CHECK (task_key IS NOT NULL) NOT VALID;
ALTER TABLE transcript_entries ADD COLUMN task_key bigint,
    ADD CONSTRAINT transcript_entries_task_key_check CHECK (task_key > 0) NOT VALID,
    ADD CONSTRAINT transcript_entries_task_key_not_null CHECK (task_key IS NOT NULL) NOT VALID;

CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON agent_sessions
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON ntfy_sends
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON post_merge_steps
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON pull_request_files
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON run_deliveries
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON run_streams
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON task_pull_requests
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
CREATE TRIGGER _task_key_sync BEFORE INSERT OR UPDATE ON transcript_entries
    FOR EACH ROW EXECUTE FUNCTION task_key_sync();
