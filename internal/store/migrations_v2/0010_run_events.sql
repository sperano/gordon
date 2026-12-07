-- Run events (nextgen Gordon M2.2): each run's Lucarne stream (its
-- snapshot, then its server-sent events), written as it flows, so a
-- finished run stays readable after Kelos' TTL deletes its Task (and
-- Lucarne with it forgets the run).
--
-- A stream is keyed by the Kelos Task's UID (a retry or a new generation
-- of the same run name is another Task, another stream) and names its
-- Vikunja task, like the transcript. Only runs of a task are followed.
-- The worker that follows a stream holds its lease (token and expiry);
-- every write is fenced by the token. A stream is deleted, with its
-- events and attempts, once its last write is older than the retention.
CREATE TABLE run_streams (
    task_uid       text        PRIMARY KEY CHECK (task_uid ~ '^[0-9a-f-]+$'),
    run_name       text        NOT NULL CHECK (run_name <> ''),
    vikunja_id     bigint      NOT NULL CHECK (vikunja_id > 0),
    -- Lucarne's Run, as its latest snapshot or run update gave it; NULL
    -- before the first. Kept as json (not jsonb) because runner text can
    -- hold \u0000, which jsonb refuses.
    run            json,
    -- The position in Lucarne's history the stored state reflects: its
    -- epoch and the last seq written ('' and 0 before the first
    -- snapshot). seqs of different epochs are unrelated.
    epoch          text        NOT NULL DEFAULT '',
    last_seq       bigint      NOT NULL DEFAULT 0 CHECK (last_seq >= 0),
    -- The events and bytes stored, the events Gordon dropped (oldest
    -- first, past its caps) and those Lucarne had dropped before Gordon
    -- read them (its snapshot's stream.droppedEvents).
    events         integer     NOT NULL DEFAULT 0 CHECK (events >= 0),
    bytes          bigint      NOT NULL DEFAULT 0 CHECK (bytes >= 0),
    dropped        bigint      NOT NULL DEFAULT 0 CHECK (dropped >= 0),
    source_dropped bigint      NOT NULL DEFAULT 0 CHECK (source_dropped >= 0),
    -- Why nothing more will come: Lucarne's end reasons, run_not_found
    -- (Lucarne no longer knows the run), stream_closed (Lucarne answered
    -- the cursor 204); '' while it is followed.
    ended          text        NOT NULL DEFAULT '' CHECK (ended IN ('', 'run_finished', 'run_deleted',
        'run_not_found', 'stream_closed')),
    lease_token    uuid,
    lease_owner    text,
    -- Until when the lease holds; also the earliest next claim after a
    -- failed follow (the token cleared).
    lease_until    timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX run_streams_task ON run_streams (vikunja_id, created_at);
CREATE INDEX run_streams_updated ON run_streams (updated_at);

-- Each attempt's latest state (Lucarne's Attempt), by attempt id.
CREATE TABLE run_attempts (
    task_uid   text NOT NULL REFERENCES run_streams (task_uid) ON DELETE CASCADE,
    attempt_id text NOT NULL CHECK (attempt_id <> ''),
    body       json NOT NULL,
    PRIMARY KEY (task_uid, attempt_id)
);

-- The events (Lucarne's Event, as sent), in the order Gordon stored
-- them (id), deduplicated by Lucarne's event id, which is stable for the
-- same log read the same way: a snapshot read again after a reset or a
-- new epoch adds only the events after the last one the stream holds
-- (an earlier one is stored already or was pruned past the caps).
CREATE TABLE run_events (
    id       bigint  GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    task_uid text    NOT NULL REFERENCES run_streams (task_uid) ON DELETE CASCADE,
    event_id text    NOT NULL CHECK (event_id <> ''),
    kind     text    NOT NULL CHECK (kind <> ''),
    attempt  text    NOT NULL,
    body     json    NOT NULL,
    bytes    integer NOT NULL CHECK (bytes > 0),
    UNIQUE (task_uid, event_id)
);

CREATE INDEX run_events_stream ON run_events (task_uid, id);
