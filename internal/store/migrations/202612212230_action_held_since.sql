-- When a pending action's current limit hold began (a branch held by
-- another run, a full concurrency limit): set by the first deferral of
-- the hold and kept by the next ones, cleared by a retry. NULL for an
-- action never held, or held only for want of an executor. QueueStats
-- reports a held action apart from the backlog, aged from this time.
-- Nullable without a default, so an older pod's writes keep working.
ALTER TABLE actions ADD COLUMN held_since timestamptz;
