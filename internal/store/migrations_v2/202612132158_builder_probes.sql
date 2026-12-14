-- The BuildKit builders' latest probes (fonderie's builders strip): the
-- worker probes each configured platform's builder on its interval and
-- replaces the platform's row with the result; the web role reads them.
-- since is when the row's state began; error is empty when healthy.
-- Additive: older pods never read the table.
CREATE TABLE builder_probes (
    platform   text        PRIMARY KEY CHECK (platform <> ''),
    address    text        NOT NULL,
    state      text        NOT NULL CHECK (state IN ('healthy', 'unreachable', 'refused')),
    workers    integer     NOT NULL CHECK (workers >= 0),
    error      text        NOT NULL DEFAULT '',
    checked_at timestamptz NOT NULL,
    since      timestamptz NOT NULL CHECK (since <= checked_at),
    CHECK (state <> 'healthy' OR error = '')
);
