-- Tasks Gordon creates without Vikunja (nextgen Gordon M5.2d).
--
-- task_key is the id every table and key that names a task "by its
-- Vikunja id" holds: the Vikunja id of a task Vikunja holds (so every
-- existing key, name and row stays byte-identical), the Gordon id of a
-- task only Gordon holds.
--
-- The two id spaces are kept apart by a floor: Gordon ids were drawn one
-- per imported or synced Vikunja task, so they run in Vikunja's range
-- and would collide with its ids. Gordon ids drawn from here on start at
-- 1000000 (the floor; Vikunja's ids are four digits), and a Gordon-only
-- task must have one at or above it. The unique index still refuses a
-- collision outright (a Vikunja id reaching the floor fails its sync
-- instead of sharing a key).
SELECT setval(pg_get_serial_sequence('tasks', 'id'),
    greatest(1000000, (SELECT coalesce(max(id), 0) + 1 FROM tasks)), false);
ALTER TABLE tasks ADD CONSTRAINT tasks_gordon_only_id_floor CHECK (vikunja_id IS NOT NULL OR id >= 1000000);
ALTER TABLE tasks ADD COLUMN task_key bigint GENERATED ALWAYS AS (coalesce(vikunja_id, id)) STORED;
CREATE UNIQUE INDEX tasks_task_key ON tasks (task_key);

-- create_key is what made a Gordon-only task: its creating action's
-- command key (store.CreateKey), unique, so a retried create finds the
-- task its first attempt inserted instead of a Vikunja mark. NULL for
-- every task Vikunja holds.
ALTER TABLE tasks ADD COLUMN create_key text UNIQUE CHECK (create_key <> '');

-- The labels of a Gordon-only task, which the router reads as it reads
-- a Vikunja task's (an auto-merge label, won't do, pr open, a push
-- rule's): created_by is who the label counts as created by (the
-- trusted auto-merge creator for that label). A Vikunja task's labels
-- stay Vikunja's.
CREATE TABLE task_labels (
    task_id    bigint      NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    title      text        NOT NULL CHECK (title <> ''),
    created_by text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, title)
);

-- The triggers that wrote a task's Vikunja id into the tables keyed by
-- it now write its task key: the same value for a Vikunja task, the
-- Gordon id for a Gordon-only one, which therefore gets its transcript.
CREATE OR REPLACE FUNCTION transcript_subtask_event(child bigint, parent bigint, change text) RETURNS void
LANGUAGE sql AS $$
    SELECT transcript_lock(p.task_key) FROM tasks p WHERE p.id = parent;
    INSERT INTO transcript_entries (vikunja_id, source, kind, detail, ref, body)
    SELECT p.task_key, 'gordon', 'subtask_event', change, c.task_key::text, c.title
    FROM tasks c, tasks p WHERE c.id = child AND p.id = parent
$$;

CREATE OR REPLACE FUNCTION subtask_wake_cancel() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    UPDATE subtask_wakes SET state = 'cancelled', updated_at = now()
    WHERE parent = NEW.task_key AND state = 'pending';
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION task_snooze_activity() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    UPDATE tasks SET snoozed_until = NULL
    WHERE task_key = NEW.vikunja_id AND snoozed_until IS NOT NULL;
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION transcript_description_edit() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
    PERFORM transcript_lock(NEW.task_key);
    INSERT INTO transcript_entries (vikunja_id, source, kind, author, detail, body)
    VALUES (NEW.task_key, 'gordon', 'command', coalesce(NEW.description_edited_by, ''), 'edit-description',
        coalesce(NEW.description, ''));
    RETURN NULL;
END $$;
