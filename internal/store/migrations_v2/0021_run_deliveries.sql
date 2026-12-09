-- Messages delivered into a live run (nextgen Gordon M6.4): an owner's
-- follow-up queued behind the run answering its task, handed to that run
-- when its pod asks (the agent listener's message route) instead of
-- starting as the next turn once the run ends. The queued run is
-- finished in the same transaction, so it never starts; this row is what
-- the live run reads back, by id, so a pod that lost an answer reads the
-- same messages again.
--
-- run_name and inbox_id are the live run and its generation;
-- queued_run and queued_inbox the follow-up's run and generation, one
-- delivery each. body is the owner's message as the transcript holds it
-- (Vikunja's HTML, Gordon's or GitHub's Markdown, source says which).
CREATE TABLE run_deliveries (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_name     text        NOT NULL CHECK (run_name <> ''),
    inbox_id     bigint      NOT NULL CHECK (inbox_id > 0),
    vikunja_id   bigint      NOT NULL CHECK (vikunja_id > 0),
    queued_run   text        NOT NULL CHECK (queued_run <> ''),
    queued_inbox bigint      NOT NULL CHECK (queued_inbox > 0),
    source       text        NOT NULL CHECK (source IN ('vikunja', 'github', 'gordon')),
    ref          text        NOT NULL DEFAULT '',
    body         text        NOT NULL,
    delivered_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (queued_run, queued_inbox)
);

CREATE INDEX run_deliveries_run ON run_deliveries (run_name, inbox_id, id);
