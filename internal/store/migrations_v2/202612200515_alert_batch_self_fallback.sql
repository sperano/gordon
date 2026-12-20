-- Repair causes whose newest batch was the triage task itself. Exclude
-- self before LIMIT so the latest preceding non-self batch remains visible.
-- Keep earlier migrations unchanged and preserve existing relation/notice keys.
SET LOCAL lock_timeout = '500ms';

CREATE TEMP TABLE alert_batch_self_links ON COMMIT DROP AS
SELECT DISTINCT t.id AS task_id, b.task_id AS batch_id, l.created_by AS author
FROM tasks t
JOIN task_labels l ON l.task_id = t.id AND l.title = 'cluster-triage'
CROSS JOIN LATERAL unnest(regexp_split_to_array(coalesce(t.description, ''), '[^A-Za-z0-9._:/-]+')) AS c(cause)
CROSS JOIN LATERAL (
    SELECT ab.task_id FROM alert_batches ab
    WHERE ab.causes @> ARRAY[c.cause] AND ab.created_at <= t.created_at
      AND ab.task_id IS NOT NULL AND ab.task_id <> t.id
      AND EXISTS (SELECT 1 FROM tasks bt WHERE bt.id = ab.task_id)
    ORDER BY ab.created_at DESC, ab.id DESC LIMIT 1
) b
WHERE t.deleted_at IS NULL
  AND EXISTS (
    SELECT 1 FROM alert_batches self
    WHERE self.task_id = t.id AND self.causes @> ARRAY[c.cause]
      AND self.created_at <= t.created_at
  );

INSERT INTO task_relations (task_id, kind, other_id)
SELECT least(task_id, batch_id), 'related', greatest(task_id, batch_id)
FROM alert_batch_self_links
ON CONFLICT DO NOTHING;

SELECT transcript_lock(batch_id) FROM (SELECT DISTINCT batch_id FROM alert_batch_self_links ORDER BY batch_id) b;

INSERT INTO transcript_entries (task_key, source, kind, author, detail, body, key)
SELECT batch_id, 'gordon', 'notice', author, 'alert-triage-task',
    format('Triage task for this batch: [task %s](/tasks/%s).', task_id, task_id),
    format('gordon/alert-triage-task/%s/%s', batch_id, task_id)
FROM alert_batch_self_links ORDER BY batch_id, task_id
ON CONFLICT (key) DO NOTHING;
