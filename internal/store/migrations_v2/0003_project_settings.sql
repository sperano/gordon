-- Project settings (nextgen Gordon M1.2): one row per configured project,
-- the defaults a new task inherits. The worker seeds a row for each
-- project of the routing configuration that has none (from the routing
-- and dispatch configurations, internal/settings) and never rewrites
-- one; the /v2/ API edits them. A task row created after its project's
-- row exists takes default_agent and default_effort when Vikunja gives
-- it none (internal/store/tasks.go).
CREATE TABLE project_settings (
    project           text        PRIMARY KEY CHECK (project <> ''),
    default_agent     text        NOT NULL CHECK (default_agent <> ''),
    default_mode      text        NOT NULL CHECK (default_mode IN ('ask', 'do', 'discuss')),
    -- NULL is the agent's own default effort.
    default_effort    text        CHECK (default_effort <> ''),
    -- The reviewers every pull request of the project gets, by name.
    reviewers         text[]      NOT NULL DEFAULT '{}',
    -- How many of the project's tasks may run at once; 0 is unbounded.
    concurrency_slots integer     NOT NULL CHECK (concurrency_slots >= 0),
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);
