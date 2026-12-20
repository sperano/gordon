-- A task's choice of subscription account: the name of an account its
-- agent's runner lists in the trusted routing configuration (a runner's
-- accounts), never a credential Secret, so the configuration keeps
-- which Secret an account is. NULL is no choice: a run then takes the
-- runner's default account, else its credential_secret. Existing rows
-- start without a choice.
ALTER TABLE tasks ADD COLUMN account text CHECK (account <> '');
