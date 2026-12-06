-- Post-merge steps (nextgen Gordon M1.8): the allowlisted `just` recipes
-- an agent declares, through the MCP server, for Gordon to run once its
-- task's pull request merged and the owner said go.
--
-- A step is declared for the next merge (merge_sha NULL; the agent's
-- latest declaration replaces the task's declared steps), then bound to
-- the merge commit of the task's pull request when it merges. A bound
-- step's runs are the post-merge-steps runs of its task, merge commit
-- and position (runs.identity), so its result is the latest attempt's
-- run phase. Keyed by the Vikunja task id, like the transcript.
CREATE TABLE post_merge_steps (
    id               bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    vikunja_id       bigint      NOT NULL CHECK (vikunja_id > 0),
    position         integer     NOT NULL CHECK (position >= 1),
    recipe           text        NOT NULL CHECK (recipe <> ''),
    args             text[]      NOT NULL DEFAULT '{}',
    -- The ArgoCD Application that must have synced the merge commit
    -- before the step runs; '' for none.
    after_argocd_app text        NOT NULL DEFAULT '',
    -- Who declared it: the agent run's variant.
    declared_by      text        NOT NULL DEFAULT '',
    declared_at      timestamptz NOT NULL DEFAULT now(),
    -- The merge the step runs on, set together once the pull request
    -- merged.
    merge_sha        text        CHECK (merge_sha ~ '^[0-9a-f]{40}$'),
    repository       text        NOT NULL DEFAULT '',
    pr_number        integer     NOT NULL DEFAULT 0,
    bound_at         timestamptz,
    CHECK ((merge_sha IS NULL) = (bound_at IS NULL))
);

CREATE UNIQUE INDEX post_merge_steps_declared ON post_merge_steps (vikunja_id, position)
    WHERE merge_sha IS NULL;
CREATE UNIQUE INDEX post_merge_steps_bound ON post_merge_steps (vikunja_id, merge_sha, position)
    WHERE merge_sha IS NOT NULL;

-- The latest attempt's run of a step (task, merge commit, position):
-- its name, state, Kelos phase ('Succeeded', 'Failed', '' while it runs
-- or once it stopped without one) and attempt; NULLs before its first
-- run. The arguments are positional: runs has a task column.
CREATE FUNCTION post_merge_step_run(bigint, text, integer,
    OUT name text, OUT state text, OUT phase text, OUT attempt integer)
LANGUAGE sql STABLE AS $$
    SELECT r.name, r.state, r.phase, coalesce((r.identity->>'attempt')::integer, 1)
    FROM runs r
    WHERE r.family = 'post-merge-steps' AND r.identity->>'task_id' = $1::text
        AND r.identity->>'head_sha' = $2 AND (r.identity->>'step')::integer = $3
    ORDER BY coalesce((r.identity->>'attempt')::integer, 1) DESC
    LIMIT 1
$$;

-- Whether a task has post-merge steps left: steps declared for the next
-- merge, or a step of its latest merge whose latest attempt did not
-- succeed. The task sync sets the task's manual-steps flag from it.
CREATE FUNCTION post_merge_steps_pending(bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM post_merge_steps WHERE vikunja_id = $1 AND merge_sha IS NULL)
        OR EXISTS (
            SELECT 1 FROM post_merge_steps s
            WHERE s.vikunja_id = $1 AND s.merge_sha IS NOT NULL
                AND s.bound_at = (SELECT max(bound_at) FROM post_merge_steps WHERE vikunja_id = $1)
                AND coalesce((post_merge_step_run($1, s.merge_sha, s.position)).phase, '') <> 'Succeeded')
$$;

-- A step's log joins its task's transcript as a 'step' entry. Widening
-- the check is safe with older pods, which write only the kinds it
-- already allowed; it is added NOT VALID and validated by 0008, as
-- 0005 and 0006 did.
ALTER TABLE transcript_entries DROP CONSTRAINT transcript_entries_kind_check;
ALTER TABLE transcript_entries ADD CONSTRAINT transcript_entries_kind_check CHECK (kind IN ('task_created',
    'owner_message', 'agent_reply', 'notice', 'comment', 'review_verdict', 'pr_event', 'run_event',
    'subtask_event', 'command', 'step')) NOT VALID;
