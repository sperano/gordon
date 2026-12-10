-- ntfy sends of ready pull-request heads (nextgen Gordon M5.2b): the
-- bookkeeping the worker kept in reactions on the Vikunja task before
-- (⏳<short sha>-<attempt> reserved, 🔁 failed, 🔔<short sha> delivered).
-- A row is a send's reservation, made before the send (a send is never
-- made without one), then its outcome. Keyed by the Vikunja task id,
-- like runs and the transcript, until those are re-keyed. Additive:
-- older pods never read the table (they keep the reactions).
CREATE TABLE ntfy_sends (
    vikunja_id  bigint      NOT NULL CHECK (vikunja_id > 0),
    head_sha    text        NOT NULL CHECK (head_sha <> ''),
    attempt     integer     NOT NULL CHECK (attempt > 0),
    outcome     text        NOT NULL DEFAULT 'pending' CHECK (outcome IN ('pending', 'failed', 'delivered')),
    reserved_at timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (vikunja_id, head_sha, attempt)
);
