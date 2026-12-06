-- Validates the check 0005 added NOT VALID. VALIDATE CONSTRAINT takes a
-- SHARE UPDATE EXCLUSIVE lock, so the transcript stays readable and
-- writable while it scans the existing rows, which the narrower check it
-- replaced already held to.
ALTER TABLE transcript_entries VALIDATE CONSTRAINT transcript_entries_kind_check;
