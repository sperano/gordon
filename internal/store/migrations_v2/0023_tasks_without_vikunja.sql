-- Tasks without a Vikunja task (nextgen Gordon M5.2a): tasks.id is the
-- task's identity; vikunja_id is the Vikunja task an imported or synced
-- task mirrors, NULL for a task that only Gordon holds. The UNIQUE and
-- CHECK (vikunja_id > 0) constraints stay: NULLs never conflict.
--
-- Every reader keyed by a Vikunja id (the task sync, the router's
-- ledger, runs, the transcript, agent subtasks) matches no such row; the
-- readers keyed by the Gordon id (the web app, GraphQL, /v2/, the agent
-- MCP server) show it without a Vikunja id.
ALTER TABLE tasks ALTER COLUMN vikunja_id DROP NOT NULL;

-- A subtask's change goes on its parent's transcript, which is keyed by
-- the parent's Vikunja id: a parent without one has no transcript to
-- write to yet (its entries would violate transcript_entries.vikunja_id
-- NOT NULL and fail the status or relation write that fired them). The
-- ref is the subtask's Vikunja id, empty for a subtask without one.
CREATE OR REPLACE FUNCTION transcript_subtask_event(child bigint, parent bigint, change text) RETURNS void
LANGUAGE sql AS $$
    SELECT transcript_lock(p.vikunja_id) FROM tasks p WHERE p.id = parent AND p.vikunja_id IS NOT NULL;
    INSERT INTO transcript_entries (vikunja_id, source, kind, detail, ref, body)
    SELECT p.vikunja_id, 'gordon', 'subtask_event', change, coalesce(c.vikunja_id::text, ''), c.title
    FROM tasks c, tasks p WHERE c.id = child AND p.id = parent AND p.vikunja_id IS NOT NULL
$$;
