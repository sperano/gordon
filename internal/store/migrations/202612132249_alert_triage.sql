-- Alertmanager alerts and the cluster-triage runs they start
-- (internal/alerttriage). The worker records each sanitized alert of a
-- notification with its decision (alert_firings, alert_causes), and its
-- alert pass turns the causes' pending events into comments on their
-- triage tasks and batches of new causes into triage runs
-- (alert_batches), under one advisory lock.

-- One firing of one alert: Alertmanager's fingerprint and the firing's
-- start, so a resend of the same firing (a group's repeat, a group
-- update listing it again) counts once.
CREATE TABLE alert_firings (
    fingerprint text        NOT NULL CHECK (fingerprint ~ '^[0-9a-f]{16}$'),
    starts_at   timestamptz NOT NULL,
    cause_key   text        NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    resolved_at timestamptz,
    PRIMARY KEY (fingerprint, starts_at)
);

-- One cause (alert.CauseKey): its firings counted, the events the alert
-- pass has not handled yet (fired_pending, resolved_pending), whether it
-- waits for a batch (queued_at) and when a batch last took it
-- (dispatched_at, the cooldown's start).
CREATE TABLE alert_causes (
    key              text        PRIMARY KEY CHECK (key LIKE 'alert/%'),
    alertname        text        NOT NULL,
    severity         text        NOT NULL DEFAULT '',
    first_seen_at    timestamptz NOT NULL DEFAULT now(),
    fire_count       integer     NOT NULL DEFAULT 0 CHECK (fire_count >= 0),
    last_fired_at    timestamptz,
    fired_pending    integer     NOT NULL DEFAULT 0 CHECK (fired_pending >= 0),
    last_resolved_at timestamptz,
    resolved_pending boolean     NOT NULL DEFAULT false,
    queued_at        timestamptz,
    dispatched_at    timestamptz,
    batch_id         bigint,
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX alert_causes_pending ON alert_causes (key) WHERE fired_pending > 0 OR resolved_pending;
CREATE INDEX alert_causes_queued ON alert_causes (queued_at, key) WHERE queued_at IS NOT NULL;

-- One triage run's batch: the causes it took and the Gordon task whose
-- run it is (set in the transaction that inserts the batch, once the
-- task, created under the batch's id, has its own). Its creation time is
-- what the rolling day's limit counts.
CREATE TABLE alert_batches (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    created_at timestamptz NOT NULL,
    task_id    bigint,
    causes     text[]      NOT NULL CHECK (cardinality(causes) > 0)
);

CREATE INDEX alert_batches_created ON alert_batches (created_at);
