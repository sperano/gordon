-- Validates the check 0030 added NOT VALID. VALIDATE CONSTRAINT takes a
-- SHARE UPDATE EXCLUSIVE lock, so run_streams stays readable and
-- writable while it scans the existing rows, which the narrower check it
-- replaced already held to.
ALTER TABLE run_streams VALIDATE CONSTRAINT run_streams_vikunja_id_check;
