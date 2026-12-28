-- A task's plan: the revisions its project's ask Session proposes
-- (propose_plan), numbered per task from 1, and the owner's approval of
-- one exact revision (the approve-plan command).
--
-- plan_revisions holds each revision as it was proposed: immutable once
-- written (the trigger refuses an UPDATE or a DELETE; no runtime role is
-- granted either). Its shape is one task (agent, effort, cores, memory
-- and rationale, each '' for "the inherited default") or children (the
-- subtasks to create, each {"title","brief","agent","effort","cores",
-- "memory","blocked_by"}, blocked_by the positions of earlier children).
CREATE TABLE plan_revisions (
    task_id     bigint      NOT NULL REFERENCES tasks (id),
    revision    integer     NOT NULL CHECK (revision > 0),
    title       text        NOT NULL CHECK (title <> ''),
    brief       text        NOT NULL,
    outcome     text        NOT NULL DEFAULT '',
    scope       text        NOT NULL DEFAULT '',
    exclusions  text[]      NOT NULL DEFAULT '{}',
    acceptance  text[]      NOT NULL DEFAULT '{}',
    assumptions text[]      NOT NULL DEFAULT '{}',
    questions   text[]      NOT NULL DEFAULT '{}',
    shape       text        NOT NULL CHECK (shape IN ('task', 'children')),
    agent       text        NOT NULL DEFAULT '',
    effort      text        NOT NULL DEFAULT '',
    cores       text        NOT NULL DEFAULT '',
    memory      text        NOT NULL DEFAULT '',
    rationale   text        NOT NULL DEFAULT '',
    children    jsonb       NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(children) = 'array'),
    author      text        NOT NULL CHECK (author <> ''),
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, revision),
    CHECK ((shape = 'children') = (jsonb_array_length(children) > 0)),
    CHECK (shape = 'task' OR (agent, effort, cores, memory, rationale) = ('', '', '', '', ''))
);

CREATE FUNCTION plan_revisions_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'plan revision % of task % is immutable', OLD.revision, OLD.task_id;
END $$;

CREATE TRIGGER plan_revisions_immutable BEFORE UPDATE OR DELETE ON plan_revisions
    FOR EACH ROW EXECUTE FUNCTION plan_revisions_immutable();

-- task_plans is a planned task's head: its latest revision (the next
-- proposal takes latest + 1, in the row's own update, so two proposals
-- never share a number), and once the owner approved one, which
-- (approved_revision: no proposal follows it), under which command's
-- delivery key (approved_by), and the execution choices resolved then
-- (resolved: {"task": {...}} or {"children": [...]}, each
-- {"agent","effort","cores","memory"}), which a later default change
-- leaves as approved. The approval's apply-plan action adopts the
-- revision's title and brief: original_title, original_description and
-- original_format keep what the task held before, once, set with
-- applied_at.
CREATE TABLE task_plans (
    task_id              bigint      PRIMARY KEY REFERENCES tasks (id),
    latest               integer     NOT NULL CHECK (latest > 0),
    approved_revision    integer     CHECK (approved_revision > 0 AND approved_revision <= latest),
    approved_by          text        NOT NULL DEFAULT '',
    approved_at          timestamptz,
    resolved             jsonb,
    original_title       text,
    original_description text,
    original_format      text        CHECK (original_format IN ('html', 'markdown')),
    applied_at           timestamptz,
    updated_at           timestamptz NOT NULL DEFAULT now(),
    CHECK ((approved_revision IS NULL) = (approved_at IS NULL)),
    CHECK ((approved_revision IS NULL) = (resolved IS NULL)),
    CHECK (applied_at IS NULL OR approved_revision IS NOT NULL),
    CHECK ((applied_at IS NULL) = (original_title IS NULL)),
    FOREIGN KEY (task_id, approved_revision) REFERENCES plan_revisions (task_id, revision)
);
