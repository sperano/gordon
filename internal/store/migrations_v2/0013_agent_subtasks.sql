-- Agent-created subtasks (nextgen Gordon M4.7). An agent creates
-- subtasks of its own task through Gordon's MCP server: each is created
-- in Vikunja at once (a create-task action keyed by key, the mark its
-- description carries) and recorded here. A discuss subtask is approved
-- at once; a do subtask is proposed and waits for the owner's go.
-- parent and subtask are Vikunja task ids; subtask is NULL until the
-- create-task action linked the task it created. blocked_by are the ids
-- of the same parent's earlier subtasks it waits for. A proposal leaves
-- proposed once, to approved or rejected (decided_by is the owner
-- command's delivery key); an approved one not created yet may still be
-- rejected. One whose create-task action was dead-lettered (or
-- cancelled behind one that was) is failed, never created: failure says
-- why.
CREATE TABLE agent_subtasks (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    parent     bigint      NOT NULL CHECK (parent > 0),
    key        text        NOT NULL UNIQUE CHECK (key <> ''),
    batch      text        NOT NULL CHECK (batch <> ''),
    position   integer     NOT NULL CHECK (position >= 0),
    title      text        NOT NULL,
    mode       text        NOT NULL CHECK (mode IN ('do', 'discuss')),
    state      text        NOT NULL CHECK (state IN ('proposed', 'approved', 'rejected', 'failed')),
    subtask    bigint      UNIQUE CHECK (subtask > 0 AND subtask <> parent),
    blocked_by bigint[]    NOT NULL DEFAULT '{}',
    decided_by text        NOT NULL DEFAULT '',
    failure    text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    decided_at timestamptz,
    UNIQUE (batch, position),
    CHECK ((state = 'failed') = (failure <> '')),
    CHECK (state <> 'failed' OR subtask IS NULL)
);

CREATE INDEX agent_subtasks_parent ON agent_subtasks (parent, id);

-- A task's wake requests: once every member (agent_subtasks ids of the
-- parent) is settled, the wake fires, once: its results are recorded and
-- Gordon's own wake command queued, whose decision starts the parent's
-- next run. One pending wake per task: a later request joins it.
-- requests are the command keys that asked, each once. A wake fires
-- whatever its task became meanwhile: the wake command's decision starts
-- no run of a task the owner closed or put back in the backlog.
CREATE TABLE subtask_wakes (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    parent     bigint      NOT NULL CHECK (parent > 0),
    state      text        NOT NULL CHECK (state IN ('pending', 'fired')),
    members    bigint[]    NOT NULL CHECK (cardinality(members) > 0),
    requests   text[]      NOT NULL CHECK (cardinality(requests) > 0),
    results    jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    fired_at   timestamptz,
    CHECK ((state = 'fired') = (results IS NOT NULL AND fired_at IS NOT NULL))
);

CREATE UNIQUE INDEX subtask_wakes_pending ON subtask_wakes (parent) WHERE state = 'pending';
CREATE INDEX subtask_wakes_parent ON subtask_wakes (parent, id);
