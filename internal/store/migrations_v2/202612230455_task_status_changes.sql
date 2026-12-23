-- Every change of a task's status, for the usage report's time per
-- status: a row's to_status lasted from its at to the at of the task's
-- next row. Triggers write it in the transaction that writes the status,
-- whichever statement does (a decision's status change, a close, a
-- creation), so no writer can forget it: a task's creation records its
-- first status at its creation time (from_status NULL), and each update
-- that changes the status records the old and new ones at the time it
-- writes the row (clock_timestamp(), not the transaction's start: a
-- transaction that waited on another's row lock writes after it, and
-- its change must sort after the other's). The tasks that existed before this migration have
-- no row for the status they are in: their current period's start is
-- unknown.
CREATE TABLE task_status_changes (
    id          bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    task_id     bigint      NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    from_status text,
    to_status   text        NOT NULL,
    at          timestamptz NOT NULL
);

CREATE INDEX task_status_changes_task ON task_status_changes (task_id, at, id);
CREATE INDEX task_status_changes_at ON task_status_changes (at);

-- SECURITY DEFINER: the runtime roles that write tasks need no right on
-- the table; the worker only reads it (store.workerReadTables).
CREATE FUNCTION task_status_change() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO task_status_changes (task_id, from_status, to_status, at)
        VALUES (NEW.id, NULL, NEW.status, NEW.created_at);
    ELSE
        INSERT INTO task_status_changes (task_id, from_status, to_status, at)
        VALUES (NEW.id, OLD.status, NEW.status, clock_timestamp());
    END IF;
    RETURN NULL;
END $$;

REVOKE ALL ON FUNCTION task_status_change() FROM PUBLIC;

CREATE TRIGGER task_status_created AFTER INSERT ON tasks
    FOR EACH ROW EXECUTE FUNCTION task_status_change();

CREATE TRIGGER task_status_changed AFTER UPDATE OF status ON tasks
    FOR EACH ROW WHEN (NEW.status IS DISTINCT FROM OLD.status) EXECUTE FUNCTION task_status_change();
