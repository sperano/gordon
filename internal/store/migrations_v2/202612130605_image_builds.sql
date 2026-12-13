-- Image builds (fonderie's queue moved into Gordon): one row per build
-- request, both the queues and their history. internal/buildqueue owns
-- the transitions; the checks keep the vocabulary closed whatever writes
-- the row. fonderie's migrations 0001 to 0004 in one.
CREATE TABLE image_builds (
    id            text        PRIMARY KEY CHECK (id ~ '^[a-z0-9]([a-z0-9-]{0,28}[a-z0-9])?$'),
    image         text        NOT NULL,
    environment   text        NOT NULL,
    kind          text        NOT NULL CHECK (kind IN ('manual', 'branch-head')),
    ref           text        NOT NULL,
    branch        text,
    sha           text,
    state         text        NOT NULL CHECK (state IN ('queued', 'waiting', 'running',
                      'succeeded', 'failed', 'superseded', 'deferred', 'cancelled')),
    requested_by  text        NOT NULL,
    source        text        NOT NULL CHECK (source IN ('api', 'push', 'reconcile')),
    not_before    timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    started_at    timestamptz,
    finished_at   timestamptz,
    task_name     text,
    -- The Kubernetes UID of the Task named task_name; NULL before it exists.
    task_uid      text,
    attempt       integer     NOT NULL DEFAULT 1 CHECK (attempt >= 1),
    result        jsonb,
    reason        text,
    -- When a branch-head row's first request arrived: its quiet window
    -- never ends after first_seen_at + maxWaitSeconds.
    first_seen_at timestamptz,
    -- The ids of the branch-head requests of the same key and branch
    -- merged into this row, oldest first.
    merged_ids    text[]      NOT NULL DEFAULT '{}',
    -- Who cancelled the build; NULL when not cancelled or not said.
    cancelled_by  text,
    -- A branch-head row names its branch, so one_pending_head (which
    -- ignores NULLs) holds for every pending head.
    CHECK (kind = 'manual' OR branch IS NOT NULL)
);

CREATE INDEX image_builds_key_state ON image_builds (image, environment, state);
CREATE INDEX image_builds_created_at ON image_builds (created_at);
-- Get by a merged request id.
CREATE INDEX image_builds_merged_ids ON image_builds USING gin (merged_ids);

-- At most one running build per key, whatever writes the row.
CREATE UNIQUE INDEX image_builds_one_running ON image_builds (image, environment)
    WHERE state = 'running';

-- At most one pending branch-head row per key and branch: newer heads
-- update it instead of adding a row.
CREATE UNIQUE INDEX image_builds_one_pending_head ON image_builds (image, environment, branch)
    WHERE kind = 'branch-head' AND state IN ('queued', 'waiting');

-- A lease one worker replica holds at a time, by name: the image build
-- scheduler's tick decides only under it, and its writes are fenced by
-- the token.
CREATE TABLE worker_leases (
    name        text        PRIMARY KEY,
    owner       text        NOT NULL,
    token       uuid        NOT NULL,
    lease_until timestamptz NOT NULL
);
