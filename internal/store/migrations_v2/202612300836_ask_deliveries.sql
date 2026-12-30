-- The asks the worker delivered to their Session, for their tokens: key
-- is the ask's reply key (ask/<session>/<value>, asklane.ReplyKey),
-- task_key its task's Gordon id, request its request key (the ask
-- command's key), session the Session's name, variant the Session's
-- agent variant and planning whether it is a planning request. The
-- worker inserts a row just before it posts the ask's message (a no-op
-- when it is there already), sets answered_at in the transaction that
-- records the ask's reply, and deletes the row in the one that
-- dead-letters the ask; the reconciliation settles the rows an older
-- pod ended without marking them, and deletes the rows answered past
-- the upload grace. An ask's token is accepted while its row is
-- unanswered, and at the session store's ask routes also for
-- store.AskUploadGrace after the answer; the Session's ask-token route
-- answers it only while the row is unanswered.
-- Additive: older pods never read the table.
CREATE TABLE ask_deliveries (
    key          text        PRIMARY KEY CHECK (key <> ''),
    task_key     bigint      NOT NULL CHECK (task_key > 0),
    request      text        NOT NULL CHECK (request <> ''),
    session      text        NOT NULL CHECK (session <> ''),
    variant      text        NOT NULL,
    planning     boolean     NOT NULL DEFAULT false,
    delivered_at timestamptz NOT NULL DEFAULT now(),
    answered_at  timestamptz
);

CREATE INDEX ask_deliveries_task_request ON ask_deliveries (task_key, request);
CREATE INDEX ask_deliveries_answered ON ask_deliveries (answered_at) WHERE answered_at IS NOT NULL;
