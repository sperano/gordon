-- The subscription accounts' settings: the owner turns an account a
-- runner of the routing file lists off, or leaves it on until a date,
-- without a deploy. The routing file still declares the accounts; this
-- only marks them off.
--
-- global_settings.accounts maps an account's name to its setting,
-- {"enabled": false} or {"enabled": true, "enabled_until": "2027-01-31"}
-- (the last day it is on, in America/Los_Angeles); an account it does
-- not name is on, with no end, as every account was before this
-- migration (the seeded row's empty object).
ALTER TABLE global_settings ADD COLUMN accounts jsonb NOT NULL DEFAULT '{}'
    CHECK (jsonb_typeof(accounts) = 'object');
