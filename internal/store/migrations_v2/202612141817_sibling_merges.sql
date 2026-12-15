-- Speculative merging of sibling pull requests (nextgen Gordon M6.5a).
-- A trial merge is GitHub's merge of a sibling's overlapping head into a
-- pull request's head, on a short-lived branch: a clean one lifts the
-- wait of Gordon's merge when green behind the sibling. Each pair of
-- heads is tried once; its result never changes.
CREATE TABLE sibling_trial_merges (
    repository   text        NOT NULL CHECK (repository <> ''),
    number       integer     NOT NULL CHECK (number > 0),
    head_sha     text        NOT NULL CHECK (head_sha <> ''),
    sibling      integer     NOT NULL CHECK (sibling > 0),
    sibling_head text        NOT NULL CHECK (sibling_head <> ''),
    result       text        NOT NULL CHECK (result IN ('clean', 'conflict', 'failed')),
    recorded_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (repository, number, head_sha, sibling, sibling_head)
);

-- A branch update merges a pull request's base into its head once a
-- sibling's overlapping pull request merged, so its checks run again on
-- the merged code: once per pull request and merged sibling. from_sha is
-- the head it updated; a push whose first parent it is only brought in
-- the base, and starts no reviewer.
CREATE TABLE sibling_branch_updates (
    repository  text        NOT NULL CHECK (repository <> ''),
    number      integer     NOT NULL CHECK (number > 0),
    sibling     integer     NOT NULL CHECK (sibling > 0),
    from_sha    text        NOT NULL CHECK (from_sha <> ''),
    result      text        NOT NULL CHECK (result IN ('updated', 'current', 'conflict', 'refused')),
    recorded_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (repository, number, sibling)
);
