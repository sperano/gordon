-- Gordon no longer reads Vikunja (nextgen Gordon M5.2): a task imported
-- from Vikunja is read from its row like every other task, its labels
-- from task_labels. They are copied once here from the task's import
-- snapshot (the Vikunja listing object the import stored), with the
-- creator each counts as created by; a title Vikunja carried twice keeps
-- the label created first. A task with labels in task_labels already
-- keeps them.
INSERT INTO task_labels (task_id, title, created_by)
SELECT DISTINCT ON (t.id, l.value->>'title')
    t.id, l.value->>'title', coalesce(l.value->'created_by'->>'username', '')
FROM tasks t
JOIN vikunja_imports i ON i.vikunja_id = t.vikunja_id
CROSS JOIN LATERAL jsonb_array_elements(
    CASE WHEN jsonb_typeof(i.snapshot->'labels') = 'array' THEN i.snapshot->'labels' ELSE '[]'::jsonb END) l
WHERE coalesce(l.value->>'title', '') <> ''
    AND NOT EXISTS (SELECT 1 FROM task_labels o WHERE o.task_id = t.id)
ORDER BY t.id, l.value->>'title', (l.value->>'id')::bigint NULLS LAST
ON CONFLICT (task_id, title) DO NOTHING;
