-- The wake-cancel trigger runs as the function's owner (the migrator),
-- not as the role updating tasks: a worker pod whose role has no grant on
-- subtask_wakes yet (an old pod during a rolling deployment, before the
-- grants are applied) still closes a task without permission denied.
-- search_path is pinned to the migration's, so the definer resolves the
-- same subtask_wakes whatever the caller's.
CREATE OR REPLACE FUNCTION subtask_wake_cancel() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    UPDATE subtask_wakes SET state = 'cancelled', updated_at = now()
    WHERE parent = NEW.vikunja_id AND state = 'pending';
    RETURN NULL;
END $$;
