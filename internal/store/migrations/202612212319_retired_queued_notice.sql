-- A run held back from Kelos no longer gets a queued notice on its task
-- (post-notice whose value is queued), and the executor has no text for
-- one. No release queues them any more; one still unfinished is finished
-- as done, posting nothing, so an action queued after it (after_key)
-- runs as it would have. Finished rows, dead-lettered ones included,
-- keep what they recorded.
UPDATE actions SET state = 'done', finished_at = now(), last_error = '',
        lease_token = NULL, lease_owner = NULL, lease_until = NULL
    WHERE state IN ('pending', 'running', 'ambiguous')
      AND kind = 'post-notice' AND value = 'queued' AND target LIKE 'task/%';
