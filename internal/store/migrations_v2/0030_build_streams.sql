-- fonderie's image builds have their output stored too: the worker
-- follows each build Task (labelled fonderie.spe.quebec/build) as it
-- follows a task's runs, and the Builds page reads the stream by the
-- Task's name. A build belongs to no task, so its stream's vikunja_id
-- is 0. Additive: older pods claim streams from runs only and read them
-- by a task's id, so they never see a build's.
-- Dropping and adding the check take an ACCESS EXCLUSIVE lock on
-- run_streams, held until this migration's transaction commits:
-- lock_timeout bounds how long every later read and write of run_streams
-- queues behind a request waiting on a long transaction; past it this
-- migration fails and the pod retries it on its next start. The check is
-- added NOT VALID, so no row is scanned under that lock; 0031 validates
-- it. The build streams' index scans the table, so it is built in 0032,
-- under a SHARE lock only, not under this one.
SET LOCAL lock_timeout = '500ms';
ALTER TABLE run_streams DROP CONSTRAINT run_streams_vikunja_id_check;
ALTER TABLE run_streams ADD CONSTRAINT run_streams_vikunja_id_check CHECK (vikunja_id >= 0) NOT VALID;
