-- A task's origin: what filed it, when that is not the owner or an
-- agent working on another task. NULL for those; 'cluster-triage' for
-- a task the cluster triage agent filed (its Vikunja label of the same
-- name). The task sync sets it from the label and never clears it, so
-- an origin outlives a label removed by hand.
ALTER TABLE tasks ADD COLUMN origin text CHECK (origin IN ('cluster-triage'));
