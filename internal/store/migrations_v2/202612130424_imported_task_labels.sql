-- Gordon no longer reads Vikunja (nextgen Gordon M5.2): a task imported
-- from Vikunja is read from its row like every other task, its labels
-- from task_labels. They are copied once here from the task's import
-- snapshot (the Vikunja listing object the import stored), with the
-- creator each counts as created by. A task with labels in task_labels
-- already keeps them.
--
-- labels_copied marks an import whose labels are settled: a later import
-- copies none (store.importLabels), so a label removed in Gordon stays
-- removed. Gordon keeps one creator per title, and this copy does not
-- know the trusted creator (configuration): a title Vikunja carried
-- twice by different creators keeps the label created first, and its
-- task stays unmarked, so the next import gives that title to the
-- trusted creator when the snapshot has the trusted creator's label.
ALTER TABLE vikunja_imports ADD COLUMN labels_copied boolean NOT NULL DEFAULT false;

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

UPDATE vikunja_imports i SET labels_copied = true
WHERE NOT EXISTS (
    SELECT 1 FROM jsonb_array_elements(
        CASE WHEN jsonb_typeof(i.snapshot->'labels') = 'array' THEN i.snapshot->'labels' ELSE '[]'::jsonb END) l
    WHERE coalesce(l.value->>'title', '') <> ''
    GROUP BY l.value->>'title'
    HAVING count(DISTINCT coalesce(l.value->'created_by'->>'username', '')) > 1);
