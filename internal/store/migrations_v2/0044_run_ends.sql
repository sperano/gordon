-- How each run ended, kept after Kelos deletes its Task: the Task's
-- status message (the controller's reason), the agent's final answer
-- (its tail, store.MaxCompletionResponse bytes at most), when the Task
-- was created and the head its run worked on (runs.identity's head_sha,
-- '' for a run of none). A completion recorded before has none of them.
ALTER TABLE run_completions ADD COLUMN message text NOT NULL DEFAULT '';
ALTER TABLE run_completions ADD COLUMN response text NOT NULL DEFAULT '';
ALTER TABLE run_completions ADD COLUMN started_at timestamptz;
ALTER TABLE run_completions ADD COLUMN head_sha text NOT NULL DEFAULT '';

-- The check runs the readiness gate last read unfinished on a pull
-- request's head, one row per check name: each read replaces the pull
-- request's rows. The worker's gauge of check runs open too long
-- (store.LongOpenChecks) counts them; rows not read again for a while
-- (a pull request closed, its head gone) are pruned.
CREATE TABLE unfinished_check_runs (
    repository text        NOT NULL CHECK (repository <> ''),
    number     integer     NOT NULL CHECK (number > 0),
    name       text        NOT NULL CHECK (name <> ''),
    head_sha   text        NOT NULL,
    started_at timestamptz NOT NULL,
    read_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (repository, number, name)
);
