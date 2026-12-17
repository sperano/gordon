-- The task provider no longer writes a Vikunja card, so the kinds that
-- only wrote one have no executor: a bucket move (move-bucket), a status
-- projection (project-status), a reaction on a task comment (react on a
-- task/* target) and the unanswered notice of a Vikunja /gordon comment
-- (post-notice whose value is unanswered). No release queues them any
-- more; one still unfinished is finished as done, which is what the
-- executor that applied them without a write did, so an action queued
-- after it (after_key) runs as it would have. Finished rows, dead-lettered
-- ones included, keep what they recorded.
UPDATE actions SET state = 'done', finished_at = now(), last_error = '',
        lease_token = NULL, lease_owner = NULL, lease_until = NULL
    WHERE state IN ('pending', 'running', 'ambiguous')
      AND (kind IN ('move-bucket', 'project-status')
        OR kind = 'react' AND target LIKE 'task/%'
        OR kind = 'post-notice' AND value = 'unanswered' AND target LIKE 'task/%');
