-- The transcript's notice entries are keyed by their notice action
-- (<kind>:<target>[:...]): their keys follow the v1 migration
-- 202612170230_task_provider.sql, which renames the vikunja/* targets to
-- the task provider's (task_provider_name), so a notice posted before
-- the rename is still found recorded and never posted twice. Every other
-- entry's key (a comment's request key, a run event's) starts with no
-- action kind and is kept. A worker of the previous release still
-- running during the rollout records the old form: the trigger renames
-- it as it is inserted.
UPDATE transcript_entries SET key = task_provider_name(key)
WHERE key ~ '^[a-z-]+:vikunja/(task|project|comment)/';

CREATE FUNCTION transcript_entries_task_provider_name() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.key := task_provider_name(NEW.key);
    RETURN NEW;
END $$;

CREATE TRIGGER transcript_entries_task_provider_name BEFORE INSERT ON transcript_entries
    FOR EACH ROW WHEN (NEW.key ~ '^[a-z-]+:vikunja/(task|project|comment)/')
    EXECUTE FUNCTION transcript_entries_task_provider_name();
