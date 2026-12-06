-- The transcript (nextgen Gordon M1.3): one ordered projection of the
-- inbox per task. The worker appends the messages of each delivery it
-- decides (owner messages, agent replies, Gordon's notices, other
-- comments, review verdicts, the task's creation, its pull request's
-- opening and closing) in the decision's transaction; the triggers below
-- append the run events (from runs) and the subtask events (from tasks
-- and task_relations), so every path that writes those rows feeds it,
-- old application pods included.
--
-- An entry is keyed by the Vikunja task id (runs.identity's task_id),
-- not the Gordon id: a comment can arrive before the task sync creates
-- the task's row. Bodies are kept as written (Vikunja's HTML, GitHub's
-- Markdown); inbox body retention does not reach them.

-- The agent pull requests seen so far and their task (the
-- kelos/vikunja-<task> head branch), so a pull request comment, whose
-- delivery carries no head branch, finds its task.
CREATE TABLE task_pull_requests (
    repository text   NOT NULL CHECK (repository <> ''),
    number     integer NOT NULL CHECK (number > 0),
    vikunja_id bigint NOT NULL CHECK (vikunja_id > 0),
    PRIMARY KEY (repository, number)
);

CREATE TABLE transcript_entries (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    vikunja_id bigint      NOT NULL CHECK (vikunja_id > 0),
    -- When the delivery was received, or the event was recorded.
    at         timestamptz NOT NULL DEFAULT now(),
    source     text        NOT NULL CHECK (source IN ('vikunja', 'github', 'gordon')),
    kind       text        NOT NULL CHECK (kind IN ('task_created', 'owner_message', 'agent_reply',
        'notice', 'comment', 'review_verdict', 'pr_event', 'run_event', 'subtask_event')),
    -- Who wrote it (a Vikunja user, a GitHub login, a run's variant).
    author     text        NOT NULL DEFAULT '',
    -- The kind's qualifier: a verdict, a pull request or run event, a
    -- subtask's change, a created task's title.
    detail     text        NOT NULL DEFAULT '',
    -- Where it lives: a URL, a run name, a subtask's Vikunja id.
    ref        text        NOT NULL DEFAULT '',
    body       text        NOT NULL DEFAULT '',
    -- What deduplicates a redelivery or a reconciler resend (the
    -- request key of a comment, a run generation's event); NULL for an
    -- event that happens once per write (a subtask's change).
    key        text        UNIQUE
);

CREATE INDEX transcript_entries_task ON transcript_entries (vikunja_id, id);

-- Every writer takes its task's transcript lock before inserting an entry
-- and holds it to its commit, so a task's ids follow the commit order and
-- a reader's id cursor never skips an entry committed late. The two-key
-- form keeps it apart from Gordon's single-key advisory locks.
CREATE FUNCTION transcript_lock(task bigint) RETURNS void LANGUAGE sql AS $$
    SELECT pg_advisory_xact_lock(hashtext('gordon/transcript'), hashint8(task))
$$;

-- A run of a task: queued when a generation is recorded, started once its
-- Task is created, then succeeded, failed or stopped (finished with no
-- final phase: cancelled, or its Task gone).
CREATE FUNCTION transcript_run_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    task bigint := (NEW.identity->>'task_id')::bigint;
    ev   text;
BEGIN
    IF task IS NULL OR task <= 0 THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'INSERT' OR OLD.inbox_id IS DISTINCT FROM NEW.inbox_id THEN
        ev := 'queued';
    ELSIF OLD.state = 'submitting' AND NEW.state = 'active' THEN
        ev := 'started';
    ELSIF OLD.state <> 'finished' AND NEW.state = 'finished' THEN
        ev := CASE NEW.phase WHEN 'Succeeded' THEN 'succeeded' WHEN 'Failed' THEN 'failed' ELSE 'stopped' END;
    ELSE
        RETURN NULL;
    END IF;
    PERFORM transcript_lock(task);
    INSERT INTO transcript_entries (vikunja_id, source, kind, author, detail, ref, key)
    VALUES (task, 'gordon', 'run_event', coalesce(NEW.identity->>'variant', ''), ev, NEW.name,
        format('run/%s/%s/%s', NEW.name, NEW.inbox_id, ev))
    ON CONFLICT (key) DO NOTHING;
    RETURN NULL;
END $$;

CREATE TRIGGER transcript_run_event AFTER INSERT OR UPDATE OF state, inbox_id ON runs
    FOR EACH ROW EXECUTE FUNCTION transcript_run_event();

-- A subtask's change, on each of its parents' transcripts: its new status,
-- or added / removed as a subtask.
CREATE FUNCTION transcript_subtask_event(child bigint, parent bigint, change text) RETURNS void
LANGUAGE sql AS $$
    SELECT transcript_lock(p.vikunja_id) FROM tasks p WHERE p.id = parent;
    INSERT INTO transcript_entries (vikunja_id, source, kind, detail, ref, body)
    SELECT p.vikunja_id, 'gordon', 'subtask_event', change, c.vikunja_id::text, c.title
    FROM tasks c, tasks p WHERE c.id = child AND p.id = parent
$$;

CREATE FUNCTION transcript_subtask_status() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM transcript_subtask_event(NEW.id, r.other_id, NEW.status)
    FROM task_relations r WHERE r.task_id = NEW.id AND r.kind = 'parent';
    RETURN NULL;
END $$;

CREATE TRIGGER transcript_subtask_status AFTER UPDATE OF status ON tasks
    FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status)
    EXECUTE FUNCTION transcript_subtask_status();

CREATE FUNCTION transcript_subtask_link() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM transcript_subtask_event(NEW.task_id, NEW.other_id, 'added');
    ELSE
        PERFORM transcript_subtask_event(OLD.task_id, OLD.other_id, 'removed');
    END IF;
    RETURN NULL;
END $$;

CREATE TRIGGER transcript_subtask_added AFTER INSERT ON task_relations
    FOR EACH ROW WHEN (NEW.kind = 'parent') EXECUTE FUNCTION transcript_subtask_link();
CREATE TRIGGER transcript_subtask_removed AFTER DELETE ON task_relations
    FOR EACH ROW WHEN (OLD.kind = 'parent') EXECUTE FUNCTION transcript_subtask_link();
