-- Fills task_key on the rows written before 202612170732_task_key_columns
-- (every later row has it from the sync trigger) and validates the
-- checks that migration added NOT VALID. The UPDATEs take ROW EXCLUSIVE
-- and VALIDATE CONSTRAINT SHARE UPDATE EXCLUSIVE: every pod keeps
-- reading and writing these tables meanwhile, waiting only to update a
-- row the backfill has rewritten until it commits.
SET LOCAL lock_timeout = '500ms';

-- The sync trigger is these tables' only UPDATE trigger; it keeps the
-- task_key the backfill sets.
UPDATE agent_sessions SET task_key = vikunja_id WHERE task_key IS NULL;
UPDATE ntfy_sends SET task_key = vikunja_id WHERE task_key IS NULL;
UPDATE post_merge_steps SET task_key = vikunja_id WHERE task_key IS NULL;
UPDATE pull_request_files SET task_key = vikunja_id WHERE task_key IS NULL;
UPDATE run_deliveries SET task_key = vikunja_id WHERE task_key IS NULL;
UPDATE run_streams SET task_key = vikunja_id WHERE task_key IS NULL;
UPDATE task_pull_requests SET task_key = vikunja_id WHERE task_key IS NULL;
UPDATE transcript_entries SET task_key = vikunja_id WHERE task_key IS NULL;

ALTER TABLE agent_sessions VALIDATE CONSTRAINT agent_sessions_task_key_check,
    VALIDATE CONSTRAINT agent_sessions_task_key_not_null;
ALTER TABLE ntfy_sends VALIDATE CONSTRAINT ntfy_sends_task_key_check,
    VALIDATE CONSTRAINT ntfy_sends_task_key_not_null;
ALTER TABLE post_merge_steps VALIDATE CONSTRAINT post_merge_steps_task_key_check,
    VALIDATE CONSTRAINT post_merge_steps_task_key_not_null;
ALTER TABLE pull_request_files VALIDATE CONSTRAINT pull_request_files_task_key_check,
    VALIDATE CONSTRAINT pull_request_files_task_key_not_null;
ALTER TABLE run_deliveries VALIDATE CONSTRAINT run_deliveries_task_key_check,
    VALIDATE CONSTRAINT run_deliveries_task_key_not_null;
ALTER TABLE run_streams VALIDATE CONSTRAINT run_streams_task_key_check,
    VALIDATE CONSTRAINT run_streams_task_key_not_null;
ALTER TABLE task_pull_requests VALIDATE CONSTRAINT task_pull_requests_task_key_check,
    VALIDATE CONSTRAINT task_pull_requests_task_key_not_null;
ALTER TABLE transcript_entries VALIDATE CONSTRAINT transcript_entries_task_key_check,
    VALIDATE CONSTRAINT transcript_entries_task_key_not_null;
