-- A model-free command sent through the /v2/ API joins its task's
-- transcript as a 'command' entry. Widening the check is safe with older
-- pods, which write only the kinds it already allowed. The new check is
-- added NOT VALID, so adding it scans no row under the ACCESS EXCLUSIVE
-- lock; 0006 validates it under a lock that lets reads and writes go on.
ALTER TABLE transcript_entries DROP CONSTRAINT transcript_entries_kind_check;
ALTER TABLE transcript_entries ADD CONSTRAINT transcript_entries_kind_check CHECK (kind IN ('task_created',
    'owner_message', 'agent_reply', 'notice', 'comment', 'review_verdict', 'pr_event', 'run_event',
    'subtask_event', 'command')) NOT VALID;
