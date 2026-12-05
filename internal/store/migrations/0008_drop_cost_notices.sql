-- Completion cost notices are gone: Lucarne's run page shows a run's cost
-- at its end. The comments already posted stay on their tasks. The table
-- is dropped first: the DROP waits out a previous release's publication
-- in flight (it locks cost_notices before it inserts its publish-cost
-- action), and once dropped no such worker can insert another. Then a
-- publish-cost action still unfinished, which has no executor any more,
-- is finished as cancelled rather than deferred for ever; read committed,
-- the UPDATE sees the actions those publications committed. The DROP does
-- not wait for an executor of the previous release that already read its
-- notice body (it holds no cost_notices lock while it posts), so that one
-- comment can still land after its action is cancelled. A worker of
-- the previous release still running during the rollout fails its cost
-- pass, and its observer pass stops at the first finished run (the cost
-- hook's insert fails), until it is replaced.
DROP TABLE IF EXISTS cost_notices;
UPDATE actions SET state = 'done', finished_at = now(),
    last_error = 'cancelled: completion cost notices retired',
    lease_token = NULL, lease_owner = NULL, lease_until = NULL
WHERE kind = 'publish-cost' AND state IN ('pending', 'running', 'ambiguous');
