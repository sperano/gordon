-- The Vikunja import (nextgen Gordon M5.1): `gordon import-vikunja`
-- copies every task of the routed projects (and, asked to, of the others)
-- into Gordon before Vikunja is switched off. Additive and safe with older
-- pods: they never read the new columns and tables, and the trigger
-- change below only adds a branch they never take.

-- archived_at: a task the import archived (closed in Vikunja, or of a
-- project Gordon does not route). An archived task is read-only: every
-- command on it is refused (task-archived), but a cancel of a run still
-- live on it; the task sync clears it when Vikunja lists the task open
-- again. description: the task's description (Vikunja HTML) as the
-- import last read it; NULL until imported.
ALTER TABLE tasks ADD COLUMN archived_at timestamptz;
ALTER TABLE tasks ADD COLUMN description text;

-- historical: an entry the import recorded that is older than every entry
-- recorded as it happened. A task's transcript reads its historical
-- entries first, by time, then the others by id (the commit order), so
-- an old comment imported today does not read as the newest message.
ALTER TABLE transcript_entries ADD COLUMN historical boolean NOT NULL DEFAULT false;

-- source_updated_at: when Vikunja last saw an imported comment changed
-- (its "updated"); NULL for every other entry.
ALTER TABLE transcript_entries ADD COLUMN source_updated_at timestamptz;

-- What the import read of each task: Vikunja's task object as it was
-- listed (every field, those Gordon models nothing of included: labels,
-- dates, buckets, relation kinds without a Gordon kind), so nothing is
-- lost once Vikunja is gone. One row per task; a later import replaces
-- the snapshot. The Gordon id of a former Vikunja id is tasks.vikunja_id's
-- (unique); this table names the tasks the import holds. unarchived_at:
-- the owner unarchived the task (gordon import-vikunja --unarchive), so
-- a later import never archives it again.
CREATE TABLE vikunja_imports (
    vikunja_id         bigint      PRIMARY KEY CHECK (vikunja_id > 0),
    task_id            bigint      NOT NULL UNIQUE REFERENCES tasks (id) ON DELETE CASCADE,
    vikunja_project_id bigint      NOT NULL CHECK (vikunja_project_id > 0),
    snapshot           jsonb       NOT NULL,
    first_imported_at  timestamptz NOT NULL DEFAULT now(),
    imported_at        timestamptz NOT NULL DEFAULT now(),
    unarchived_at      timestamptz
);

-- What the import read of each Vikunja project it imported: the project
-- object as Vikunja listed it (title, description, colour, parent, ...)
-- and its views with each Kanban view's buckets, so nothing of the
-- project is lost once Vikunja is gone. A later import replaces them.
CREATE TABLE vikunja_project_imports (
    vikunja_project_id bigint      PRIMARY KEY CHECK (vikunja_project_id > 0),
    snapshot           jsonb       NOT NULL,
    views              jsonb       NOT NULL,
    first_imported_at  timestamptz NOT NULL DEFAULT now(),
    imported_at        timestamptz NOT NULL DEFAULT now()
);

-- A task's attachments, imported from Vikunja: the metadata always, the
-- content as 1 MiB chunks when it was read (stored), or the reason it
-- was not (missing: too large, gone upstream). source_path is the
-- Vikunja API path it was read from, so a missing one can still be
-- fetched by hand.
CREATE TABLE task_attachments (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    vikunja_id   bigint      NOT NULL UNIQUE CHECK (vikunja_id > 0),
    task_id      bigint      NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    file_name    text        NOT NULL,
    content_type text        NOT NULL DEFAULT '',
    size         bigint      NOT NULL CHECK (size >= 0),
    created_at   timestamptz NOT NULL,
    author       text        NOT NULL DEFAULT '',
    source_path  text        NOT NULL CHECK (source_path <> ''),
    bytes        bigint      CHECK (bytes >= 0),
    sha256       bytea       CHECK (length(sha256) = 32),
    missing      text        NOT NULL DEFAULT '',
    imported_at  timestamptz NOT NULL DEFAULT now(),
    CHECK ((bytes IS NULL) = (sha256 IS NULL)),
    CHECK ((bytes IS NULL) = (missing <> ''))
);

CREATE INDEX task_attachments_task ON task_attachments (task_id, id);

CREATE TABLE task_attachment_chunks (
    attachment_id bigint  NOT NULL REFERENCES task_attachments (id) ON DELETE CASCADE,
    n             integer NOT NULL CHECK (n >= 0),
    data          bytea   NOT NULL CHECK (length(data) > 0),
    PRIMARY KEY (attachment_id, n)
);

-- Attachments are mostly compressed already (images, archives): store
-- the chunks out of line without trying to compress them again.
ALTER TABLE task_attachment_chunks ALTER COLUMN data SET STORAGE EXTERNAL;

-- A relation the import writes existed before the import: it adds no
-- "subtask added" or "removed" event to the parent's transcript. The
-- import sets gordon.import for its own transactions only.
CREATE OR REPLACE FUNCTION transcript_subtask_link() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF current_setting('gordon.import', true) = 'on' THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'INSERT' THEN
        PERFORM transcript_subtask_event(NEW.task_id, NEW.other_id, 'added');
    ELSE
        PERFORM transcript_subtask_event(OLD.task_id, OLD.other_id, 'removed');
    END IF;
    RETURN NULL;
END $$;

-- Nor does a subtask the import closes (closed in Vikunja before the
-- import read it) add a "done" or "wont_do" event, dated now, to its
-- parent's transcript.
CREATE OR REPLACE FUNCTION transcript_subtask_status() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF current_setting('gordon.import', true) = 'on' THEN
        RETURN NULL;
    END IF;
    PERFORM transcript_subtask_event(NEW.id, r.other_id, NEW.status)
    FROM task_relations r WHERE r.task_id = NEW.id AND r.kind = 'parent';
    RETURN NULL;
END $$;
