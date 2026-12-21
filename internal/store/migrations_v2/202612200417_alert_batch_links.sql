-- Build the cause lookup index before reading historical batches.
-- Bound lock acquisition; the SHARE lock lasts through the backfill.
SET LOCAL lock_timeout = '500ms';
CREATE INDEX IF NOT EXISTS alert_batches_causes ON alert_batches USING gin (causes);

-- Recover discoverable work for historical alert batches. Match whole
-- cause keys, and choose the latest batch preceding the triage task for
-- each cause. These links mean shared work, not proof of which run filed
-- it. Do not infer relations from titles or match later regressions.
CREATE TEMP TABLE alert_batch_links ON COMMIT DROP AS
SELECT DISTINCT t.id AS task_id, b.task_id AS batch_id, l.created_by AS author
FROM tasks t
JOIN task_labels l ON l.task_id = t.id AND l.title = 'cluster-triage'
CROSS JOIN LATERAL unnest(regexp_split_to_array(coalesce(t.description, ''), '[^A-Za-z0-9._:/-]+')) AS c(cause)
CROSS JOIN LATERAL (
    SELECT ab.task_id FROM alert_batches ab
    WHERE ab.causes @> ARRAY[c.cause] AND ab.created_at <= t.created_at
      AND ab.task_id IS NOT NULL
      AND EXISTS (SELECT 1 FROM tasks bt WHERE bt.id = ab.task_id)
    ORDER BY ab.created_at DESC, ab.id DESC LIMIT 1
) b
WHERE t.deleted_at IS NULL
  AND t.id <> b.task_id;

INSERT INTO task_relations (task_id, kind, other_id)
SELECT least(task_id, batch_id), 'related', greatest(task_id, batch_id)
FROM alert_batch_links
ON CONFLICT DO NOTHING;

SELECT transcript_lock(batch_id) FROM (SELECT DISTINCT batch_id FROM alert_batch_links ORDER BY batch_id) b;

INSERT INTO transcript_entries (task_key, source, kind, author, detail, body, key)
SELECT batch_id, 'gordon', 'notice', author, 'alert-triage-task',
    format('Triage task for this batch: [task %s](/tasks/%s).', task_id, task_id),
    format('gordon/alert-triage-task/%s/%s', batch_id, task_id)
FROM alert_batch_links ORDER BY batch_id, task_id
ON CONFLICT (key) DO NOTHING;
