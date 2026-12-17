-- Mark the synthetic first ask of an existing task created without a
-- description. New workers put the same marker on the entry as they record it;
-- this backfill preserves the original classification across task renames.

UPDATE transcript_entries e
SET ref = 'creation/title-only'
FROM tasks t
JOIN LATERAL (
    SELECT a.detail::jsonb AS spec
    FROM actions a
    WHERE a.kind = 'create-task'
      AND t.create_key = 'task:' || split_part(a.target, '/', 3) || '/' || a.value
    ORDER BY a.id
    LIMIT 1
) a ON true
WHERE t.vikunja_id IS NULL
  AND e.vikunja_id = t.id
  AND e.kind = 'owner_message'
  AND e.key = format('command/task/%s/gordon-new-task', t.id)
  AND a.spec->>'then' = 'ask'
  AND coalesce(a.spec->>'description', '') = ''
  AND e.body = a.spec->>'title';

-- An old worker may record the first ask during a rolling deployment after
-- this migration has run. Classify that insert from the retained create action
-- too, so the marker does not depend on which worker version handles it.
CREATE FUNCTION mark_title_only_creation_ask() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
DECLARE
    spec jsonb;
BEGIN
    SELECT a.detail::jsonb INTO spec
    FROM tasks t
    JOIN actions a
      ON a.kind = 'create-task'
     AND t.create_key = 'task:' || split_part(a.target, '/', 3) || '/' || a.value
    WHERE t.task_key = NEW.vikunja_id AND t.vikunja_id IS NULL
    ORDER BY a.id
    LIMIT 1;
    IF spec->>'then' = 'ask'
       AND coalesce(spec->>'description', '') = ''
       AND NEW.body = spec->>'title' THEN
        NEW.ref := 'creation/title-only';
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER mark_title_only_creation_ask BEFORE INSERT ON transcript_entries
    FOR EACH ROW WHEN (
        NEW.kind = 'owner_message'
        AND NEW.key LIKE 'command/task/%/gordon-new-task'
        AND NEW.ref = ''
    ) EXECUTE FUNCTION mark_title_only_creation_ask();
