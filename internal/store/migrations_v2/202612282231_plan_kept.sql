-- A kept plan: the owner's keep-plan of the task's latest unapproved
-- revision (kept_revision) under which command's delivery key (kept_by)
-- and when (kept_at). The keep returns the task from waiting on the
-- owner to the backlog; the revision stays approvable. Each keep
-- replaces the one before; a later revision or an approval leaves it
-- as recorded.
--
-- Additive: older pods never read the new columns, and no write of
-- theirs sets them.
ALTER TABLE task_plans
    ADD COLUMN kept_revision integer,
    ADD COLUMN kept_by       text NOT NULL DEFAULT '',
    ADD COLUMN kept_at       timestamptz,
    ADD CONSTRAINT task_plans_kept_at CHECK ((kept_revision IS NULL) = (kept_at IS NULL)),
    ADD CONSTRAINT task_plans_kept_revision FOREIGN KEY (task_id, kept_revision)
        REFERENCES plan_revisions (task_id, revision);
