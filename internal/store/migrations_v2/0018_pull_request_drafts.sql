-- The pull requests Gordon converted to a draft itself, for a follow-up
-- run: a row is Gordon's record that the draft is its own, so it marks
-- the pull request ready again once a follow-up on it succeeds and none
-- other is active or queued. A draft the owner set has no row and is
-- never marked ready by Gordon.
--
-- The conversion writes the row (drafted_at: now) just before each
-- attempt of its GraphQL mutation, so a mutation whose answer is lost is
-- still recorded. A fresh read of the pull request deletes the row once
-- it finds it merged or closed, or ready (the owner marked it ready by
-- hand) when the row is older than the read by a safety margin (a read
-- racing the conversion leaves it); it adds one for a draft still
-- carrying the retired kelos:follow-up label, which the previous release
-- drafted. Marking ready deletes the row it read (by drafted_at), never a
-- newer conversion's.
CREATE TABLE pull_request_drafts (
    repository text        NOT NULL CHECK (repository <> ''),
    number     integer     NOT NULL CHECK (number > 0),
    drafted_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (repository, number)
);
