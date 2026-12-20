-- The subscription account a run's credential Secret is, kept apart from
-- its profile so the web role, which never reads a run's profile, can
-- show it on the task page: generated from the recorded profile, so no
-- writer sets it and an older pod's insert fills it too. NULL for a run
-- of no account (a runner without accounts, or a run without a choice
-- nor a default).
ALTER TABLE runs ADD COLUMN account text GENERATED ALWAYS AS (NULLIF(profile ->> 'account', '')) STORED;
