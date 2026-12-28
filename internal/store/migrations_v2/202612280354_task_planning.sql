-- A task's planning activity: the owner's latest request for a plan
-- from the project's Session (the plan-now command), which is no task
-- status and no mode. One row per task, the latest request's: request
-- is the plan-now command's idempotency key (the ask it posts carries
-- it), state where that request stands:
--
--   waiting       queued, the Session not reached yet (busy, resuming,
--                 not ready);
--   planning      posted to the Session, its turn under way;
--   needs_answer  answered without a new plan revision: the Session
--                 asks the owner;
--   plan_ready    answered with a new plan revision (later than
--                 base_revision, task_plans.latest when the request was
--                 made);
--   superseded    ended by the owner (cancel-planning, a start, a close,
--                 an approval: reason says which); a late reply is
--                 archived as superseded;
--   failed        the request could not reach its Session, or its turn
--                 ended without completing (reason says which).
--
-- A new plan-now replaces the row (a new request, back to waiting); the
-- router refuses one while the row is waiting or planning.
CREATE TABLE task_planning (
    task_id       bigint      PRIMARY KEY REFERENCES tasks (id),
    request       text        NOT NULL CHECK (request <> ''),
    state         text        NOT NULL CHECK (state IN ('waiting', 'planning', 'needs_answer', 'plan_ready',
                                                        'superseded', 'failed')),
    base_revision integer     NOT NULL DEFAULT 0 CHECK (base_revision >= 0),
    reason        text        NOT NULL DEFAULT '',
    requested_at  timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
