-- tasks.vikunja_id is gone after 202612170408_drop_vikunja_data.sql.
-- Keep classifying inserts from old workers by the task key retained in the
-- transcript entry.
CREATE OR REPLACE FUNCTION mark_title_only_creation_ask() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
DECLARE
    spec jsonb;
BEGIN
    SELECT a.detail::jsonb INTO spec
    FROM tasks t
    JOIN actions a
      ON a.kind = 'create-task'
     AND t.create_key = 'task:' || split_part(a.target, '/', 3) || '/' || a.value
    WHERE t.task_key = NEW.vikunja_id
    ORDER BY a.id
    LIMIT 1;
    IF spec->>'then' = 'ask'
       AND coalesce(spec->>'description', '') = ''
       AND NEW.body = spec->>'title' THEN
        NEW.ref := 'creation/title-only';
    END IF;
    RETURN NEW;
END $$;
