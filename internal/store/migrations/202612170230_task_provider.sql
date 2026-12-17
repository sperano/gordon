-- The task provider's targets replace the vikunja/* ones: vikunja/task/<id>
-- becomes task/<id>, vikunja/project/<id> task/project/<id> and
-- vikunja/comment/<id> task/comment/<id>, so the provider (the target's
-- first segment) is task. An action's key is <kind>:<target>[:...], an
-- idempotency key, so every key that embeds a renamed target is renamed
-- with it, finished rows included, and a decision repeated after the
-- rename finds the action it already queued:
--
-- * actions: target, key and after_key (the key of an action of the same
--   decision);
-- * notice_posts: key (the notice action's) and target, the record an
--   ambiguous notice post is recovered by.
--
-- The transcript's notice entries, keyed by their action, follow in the
-- v2 migration 202612170230_task_provider_transcript.sql. decisions keeps
-- the JSON each decision recorded (an audit record no worker reads back),
-- and the inbox keeps the task updates requeued under an old action key.
--
-- A worker of the previous release still running during the rollout
-- writes the old form. The triggers below rename it as it is inserted;
-- the old worker defers a renamed action of the task lifecycle (task is
-- no provider it knows), and its cancel-run, retract-run,
-- set-fix-suggestions and set-resources writers, which parse the old
-- form alone, would dead-letter one: that update is refused, so the
-- action's lease expires and it is retried, until a new worker takes it.

-- task_provider_name renames a vikunja/* target, or the key that starts
-- with <kind>: and one, to the task provider's form; any other text is
-- returned as it is.
CREATE FUNCTION task_provider_name(name text) RETURNS text LANGUAGE sql IMMUTABLE AS $$
    SELECT regexp_replace(regexp_replace(name,
        '^([a-z-]+:)?vikunja/task/', '\1task/'),
        '^([a-z-]+:)?vikunja/(project|comment)/', '\1task/\2/')
$$;

CREATE FUNCTION actions_task_provider_name() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.target := task_provider_name(NEW.target);
    NEW.key := task_provider_name(NEW.key);
    NEW.after_key := task_provider_name(NEW.after_key);
    RETURN NEW;
END $$;

CREATE TRIGGER actions_task_provider_name BEFORE INSERT ON actions
    FOR EACH ROW WHEN (NEW.target ~ '^vikunja/(task|project|comment)/'
        OR NEW.after_key ~ '^[a-z-]+:vikunja/(task|project|comment)/')
    EXECUTE FUNCTION actions_task_provider_name();

CREATE FUNCTION notice_posts_task_provider_name() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.key := task_provider_name(NEW.key);
    NEW.target := task_provider_name(NEW.target);
    RETURN NEW;
END $$;

CREATE TRIGGER notice_posts_task_provider_name BEFORE INSERT ON notice_posts
    FOR EACH ROW WHEN (NEW.target ~ '^vikunja/(task|project|comment)/')
    EXECUTE FUNCTION notice_posts_task_provider_name();

-- The triggers exist before the rows are renamed: CREATE TRIGGER locks
-- the table against inserts until this migration commits, so a row the
-- previous release inserts is either committed before the UPDATE below,
-- which renames it, or inserted after the commit through the trigger.
UPDATE actions SET target = task_provider_name(target), key = task_provider_name(key),
    after_key = task_provider_name(after_key)
WHERE target ~ '^vikunja/(task|project|comment)/' OR after_key ~ '^[a-z-]+:vikunja/(task|project|comment)/';

UPDATE notice_posts SET key = task_provider_name(key), target = task_provider_name(target)
WHERE target ~ '^vikunja/(task|project|comment)/';

-- The previous release's writers refuse a task/<id> target with
-- "not a <what>: <kind> <target>[ <detail>]"; the current release words
-- its own refusals "malformed <what>: ...", so they are recorded.
CREATE FUNCTION actions_refuse_old_parse() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'action % (%) left to a worker that parses the task provider''s targets', NEW.id, NEW.key;
END $$;

CREATE TRIGGER actions_refuse_old_parse BEFORE UPDATE OF state ON actions
    FOR EACH ROW WHEN (OLD.state = 'running' AND NEW.state = 'failed'
        AND NEW.kind IN ('cancel-run', 'retract-run', 'set-fix-suggestions', 'set-resources')
        AND NEW.target ~ '^task/[0-9]+$'
        AND NEW.last_error LIKE 'permanent: not a %: ' || NEW.kind || ' ' || NEW.target || '%')
    EXECUTE FUNCTION actions_refuse_old_parse();
