-- Gordon's names replace the vikunja-* ones (the families, the task
-- update source). The ledger is renamed in place rather than read under
-- both names:
--
-- * A family stored as vikunja-<name> becomes task-<name> wherever the
--   worker reads it back: runs (the column and the identity's family),
--   actions and run_completions, finished rows included, so a task's run
--   history answers under one name. The task families were renamed
--   before and read under both names until now; the lifecycle families
--   (vikunja-done-cleanup, -chain, -failure, -queued, -subtasks) and the
--   retired ones (vikunja-blocker-wait, vikunja-projection and any other)
--   follow the same rule. A run's name is unchanged: it was computed
--   when the run was stored. Actions are executed by kind and target, never by family, so
--   an action in flight runs as it would have.
-- * A task update still waiting in the inbox (any state but done), source
--   vikunja and kind vikunja/task.updated, moves to the task source with
--   the keys the router now gives it (task/updated/..., task/<id>,
--   task/project/<id>), so the new worker parses and limits it as the one
--   it queues itself. Its body is unchanged: the task update body is the
--   same. A finished row keeps what it recorded, as do Vikunja's own
--   webhook rows, which no release receives any more.
-- * decisions keeps the JSON each decision recorded: an audit record no
--   worker reads back.
--
-- A worker of the previous release still running during the rollout
-- writes the lifecycle families' actions under their old names, which
-- nothing reads by family, and its task updates under the vikunja
-- source, which the worker insert policy no longer admits once the
-- grants are applied: its decision fails and is retried by the new
-- worker, until it is replaced. It cannot parse a task-source row (a
-- moved one or one the new worker queued) either, and would ignore it
-- as an unsupported event; the trigger below refuses that decision, so
-- the row is retried until a new worker decides it. The new worker
-- never decides one of its own task updates so: it queues only updates
-- it parses.
UPDATE runs SET family = 'task-' || substr(family, length('vikunja-') + 1)
WHERE family LIKE 'vikunja-%';

UPDATE runs SET identity = jsonb_set(identity, '{family}',
        to_jsonb('task-' || substr(identity->>'family', length('vikunja-') + 1)))
WHERE identity->>'family' LIKE 'vikunja-%';

UPDATE actions SET family = 'task-' || substr(family, length('vikunja-') + 1)
WHERE family LIKE 'vikunja-%';

UPDATE run_completions SET family = 'task-' || substr(family, length('vikunja-') + 1)
WHERE family LIKE 'vikunja-%';

UPDATE inbox SET source = 'task', kind = 'task/updated',
    delivery_key = 'task/updated/' || substr(delivery_key, length('vikunja/task.updated/') + 1),
    request_key = CASE WHEN request_key LIKE 'vikunja/task/%'
        THEN 'task/' || substr(request_key, length('vikunja/task/') + 1) ELSE request_key END,
    scope = CASE WHEN scope LIKE 'vikunja/project/%'
        THEN 'task/project/' || substr(scope, length('vikunja/project/') + 1) ELSE scope END
WHERE source = 'vikunja' AND kind = 'vikunja/task.updated' AND state <> 'done'
    AND delivery_key LIKE 'vikunja/task.updated/%';

CREATE FUNCTION decisions_refuse_unparsed_task_update() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM inbox WHERE id = NEW.inbox_id AND source = 'task') THEN
        RAISE EXCEPTION 'task update % ignored as unsupported: left to a worker that parses the task source',
            NEW.inbox_id;
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER decisions_refuse_unparsed_task_update BEFORE INSERT ON decisions
    FOR EACH ROW WHEN (NEW.outcome = 'ignore' AND NEW.reason = 'unsupported-event')
    EXECUTE FUNCTION decisions_refuse_unparsed_task_update();
