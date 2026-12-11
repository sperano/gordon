-- A short history of the GitHub App installation's rate limit readings,
-- beside github_rate_limits' latest one: the worker inserts each reading
-- and deletes the ones older than its retention, and its MCP server
-- reads them so an agent can tell how fast the shared budget burns.
-- Additive: older pods never read the table.
CREATE TABLE github_rate_limit_readings (
    resource text NOT NULL CHECK (resource <> ''),
    read_at timestamptz NOT NULL,
    "limit" integer NOT NULL CHECK ("limit" >= 0),
    remaining integer NOT NULL CHECK (remaining >= 0),
    used integer NOT NULL CHECK (used >= 0),
    resets_at timestamptz NOT NULL,
    PRIMARY KEY (resource, read_at)
);
