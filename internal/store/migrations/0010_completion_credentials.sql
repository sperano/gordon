-- The subscription account each finished run used: its profile's
-- credential Secret (claude-oauth, codex-oauth; '' for a runner without
-- one), copied from runs.profile when the completion is recorded, so the
-- web role, which never reads a run's profile, can tell which account a
-- limit stop hit (store.AccountActivitySince). Completions recorded before
-- this migration get theirs from their run when it is still there.
ALTER TABLE run_completions ADD COLUMN credential text NOT NULL DEFAULT '';

UPDATE run_completions c SET credential = r.profile ->> 'credential_secret'
    FROM runs r
    WHERE r.name = c.name AND c.credential = '' AND coalesce(r.profile ->> 'credential_secret', '') <> '';

-- The account limits read: each account's recent completions.
CREATE INDEX run_completions_credential ON run_completions (credential, completed_at) WHERE credential <> '';
