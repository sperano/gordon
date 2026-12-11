-- Indexes build streams (vikunja_id = 0, allowed since 0031) by their
-- Task's name, which the Builds page reads them by. In its own migration
-- so that the scan runs under the SHARE lock CREATE INDEX takes, which
-- keeps run_streams readable, rather than under 0031's ACCESS EXCLUSIVE
-- lock, which a migration's transaction would hold until it commits.
-- Writes to run_streams wait for the build. While the SHARE lock request
-- waits behind a transaction writing to run_streams, every later write
-- queues behind it: lock_timeout bounds that stall, past which this
-- migration fails and the pod retries it on its next start.
SET LOCAL lock_timeout = '500ms';
CREATE INDEX run_streams_build ON run_streams (run_name) WHERE vikunja_id = 0;
