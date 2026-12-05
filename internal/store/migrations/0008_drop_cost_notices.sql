-- Completion cost notices are gone: Lucarne's run page shows a run's cost
-- at its end. The comments already posted stay on their tasks. A
-- publish-cost action still unfinished has no executor any more, so it
-- is finished as cancelled rather than deferred for ever. A worker of the
-- previous release still running during the rollout only fails its cost
-- hook and pass (each logged and retried, neither fatal) until it is
-- replaced.
UPDATE actions SET state = 'done', finished_at = now(),
    last_error = 'cancelled: completion cost notices retired',
    lease_token = NULL, lease_owner = NULL, lease_until = NULL
WHERE kind = 'publish-cost' AND state IN ('pending', 'running', 'ambiguous');
DROP TABLE IF EXISTS cost_notices;
