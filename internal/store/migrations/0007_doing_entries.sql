-- Each Vikunja task's Doing state as its last decision saw it: entry
-- counts its card's entries into Doing (an undone task in the Doing
-- bucket), in_doing is whether it was there. A card that entered Doing
-- with no agent user assigned gets one notice per entry, keyed by it.
CREATE TABLE doing_entries (
    task_id    bigint      PRIMARY KEY,
    entry      integer     NOT NULL DEFAULT 0,
    in_doing   boolean     NOT NULL DEFAULT false,
    updated_at timestamptz NOT NULL DEFAULT now()
);
