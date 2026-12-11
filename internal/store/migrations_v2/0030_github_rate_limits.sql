-- The GitHub App installation's API rate limits (the web header): the
-- worker reads GET /rate_limit as the installation on its interval and
-- keeps the latest reading of each resource (core, graphql), which the
-- web role reads. The installation's budget is shared by Gordon's reads
-- and writes and every agent's GH_TOKEN. Additive: older pods never
-- read the table.
CREATE TABLE github_rate_limits (
    resource text PRIMARY KEY CHECK (resource <> ''),
    "limit" integer NOT NULL CHECK ("limit" >= 0),
    remaining integer NOT NULL CHECK (remaining >= 0),
    used integer NOT NULL CHECK (used >= 0),
    resets_at timestamptz NOT NULL,
    read_at timestamptz NOT NULL
);
