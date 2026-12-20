-- An ask's reply while its Session's turn still runs: the worker
-- replaces a key's body with the text the turn has streamed so far (its
-- finished text blocks and the one under way), and deletes the row in
-- the transaction that records the reply under the same key; the web
-- role reads a task's rows for its event stream. key is the reply's
-- transcript key, task_key the task's, author the reply's.
-- Additive: older pods never read the table.
CREATE TABLE ask_drafts (
    key        text        PRIMARY KEY CHECK (key <> ''),
    task_key   bigint      NOT NULL CHECK (task_key > 0),
    author     text        NOT NULL,
    body       text        NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX ask_drafts_task_key ON ask_drafts (task_key);
