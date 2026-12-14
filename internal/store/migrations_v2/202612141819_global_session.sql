-- The global chat's Session, which Gordon creates from the template the
-- owner picks in Settings: one row holding that choice (template, ''
-- for the configuration's first; revision counts the changes) and the
-- template, revision and UID of the Session Gordon last saw running
-- from it (NULL until it saw one). A configuration without templates
-- leaves the row unread.
CREATE TABLE global_session (
    id boolean PRIMARY KEY DEFAULT true CHECK (id),
    template text NOT NULL DEFAULT '',
    revision bigint NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by text,
    running_template text,
    running_revision bigint,
    running_uid text,
    running_at timestamptz
);

INSERT INTO global_session DEFAULT VALUES;

-- The inbox row the Session's create-or-replace actions hang on (every
-- action names an inbox row): no delivery, done from the start, so the
-- processor never claims it.
INSERT INTO inbox (source, delivery_key, state, finished_at)
VALUES ('gordon', 'gordon/global-session', 'done', now())
ON CONFLICT (delivery_key) DO NOTHING;
