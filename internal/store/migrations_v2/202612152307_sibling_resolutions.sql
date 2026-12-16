-- Speculative conflict resolution of sibling pull requests (nextgen
-- Gordon M6.5b). When a trial merge of a pull request's head with an
-- earlier sibling's ready head conflicts, an agent resolves the
-- conflict on a side branch; once the sibling merged with that head,
-- Gordon replays the resolution onto the pull request. One row per pair
-- of heads; outcome stays NULL until the resolution is replayed, fails
-- or is discarded, then is set once (settled_at with it).
CREATE TABLE sibling_resolutions (
    repository   text        NOT NULL CHECK (repository <> ''),
    number       integer     NOT NULL CHECK (number > 0),
    head_sha     text        NOT NULL CHECK (head_sha <> ''),
    sibling      integer     NOT NULL CHECK (sibling > 0),
    sibling_head text        NOT NULL CHECK (sibling_head <> ''),
    outcome      text        CHECK (outcome IN ('replayed', 'failed', 'discarded')),
    recorded_at  timestamptz NOT NULL DEFAULT now(),
    settled_at   timestamptz,
    PRIMARY KEY (repository, number, head_sha, sibling, sibling_head),
    CHECK ((outcome IS NULL) = (settled_at IS NULL))
);

-- The unsettled resolutions of a pull request (the readiness read, the
-- conflict reconciliation's skip).
CREATE INDEX sibling_resolutions_unsettled ON sibling_resolutions (repository, number) WHERE outcome IS NULL;
