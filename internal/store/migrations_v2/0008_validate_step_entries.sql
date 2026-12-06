-- Validates the check 0007 added NOT VALID, under a lock that lets the
-- transcript's reads and writes go on (as 0006 did).
ALTER TABLE transcript_entries VALIDATE CONSTRAINT transcript_entries_kind_check;
