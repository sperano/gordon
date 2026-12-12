-- Gordon's one taskless global conversation. The worker records each
-- owner message and Session reply under a durable action-derived key;
-- the web and owner APIs read it in id order.
CREATE TABLE global_chat_entries (
    id     bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at     timestamptz NOT NULL DEFAULT now(),
    role   text NOT NULL CHECK (role IN ('owner', 'assistant')),
    author text NOT NULL DEFAULT '',
    body   text NOT NULL CHECK (body <> ''),
    key    text NOT NULL UNIQUE
);

CREATE INDEX global_chat_entries_order ON global_chat_entries (id);
