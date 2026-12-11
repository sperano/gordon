-- fonderie's image builds have their output stored too: the worker
-- follows each build Task (labelled fonderie.spe.quebec/build) as it
-- follows a task's runs, and the Builds page reads the stream by the
-- Task's name. A build belongs to no task, so its stream's vikunja_id
-- is 0. Additive: older pods claim streams from runs only and read them
-- by a task's id, so they never see a build's.
ALTER TABLE run_streams DROP CONSTRAINT run_streams_vikunja_id_check;
ALTER TABLE run_streams ADD CONSTRAINT run_streams_vikunja_id_check CHECK (vikunja_id >= 0);
CREATE INDEX run_streams_build ON run_streams (run_name) WHERE vikunja_id = 0;
