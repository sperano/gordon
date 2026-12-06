-- The typed task row (nextgen Gordon M1.1): one row per task, its state
-- as fields instead of Vikunja labels and buckets. id is the Gordon id;
-- vikunja_id the Vikunja task it mirrors. Until Vikunja becomes a
-- projection, the worker's task sync derives the status, mode, agent and
-- flags from Vikunja's labels, buckets and assignees (mode through the
-- router's start mode, which also reads the creator), the project from
-- the routing configuration and the title from the task; effort stays
-- NULL until project settings exist (internal/tasksync).
CREATE TABLE tasks (
    id                bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    vikunja_id        bigint      NOT NULL UNIQUE CHECK (vikunja_id > 0),
    project           text        NOT NULL,
    title             text        NOT NULL,
    status            text        NOT NULL CHECK (status IN
        ('backlog', 'queued', 'running', 'waiting_on_you', 'review', 'done', 'wont_do')),
    mode              text        NOT NULL CHECK (mode IN
        ('ask', 'do', 'discuss', 'ops', 'aws-apply', 'ansible-apply')),
    -- agent is the variant (the Vikunja agent user) and effort its
    -- override; NULL inherits the project's default and the agent's.
    agent             text,
    effort            text,
    flag_local        boolean     NOT NULL DEFAULT false,
    flag_manual_steps boolean     NOT NULL DEFAULT false,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX tasks_status ON tasks (status);

-- Each relation once: task_id's parent, task_id blocked by other_id, or
-- task_id related to other_id (stored with task_id < other_id).
CREATE TABLE task_relations (
    task_id  bigint NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    kind     text   NOT NULL CHECK (kind IN ('parent', 'blocked_by', 'related')),
    other_id bigint NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    PRIMARY KEY (task_id, kind, other_id),
    CHECK (task_id <> other_id),
    CHECK (kind <> 'related' OR task_id < other_id)
);

CREATE INDEX task_relations_other ON task_relations (other_id);
