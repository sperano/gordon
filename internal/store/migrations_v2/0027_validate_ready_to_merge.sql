-- Validates the check 0026 added NOT VALID. VALIDATE CONSTRAINT takes a
-- SHARE UPDATE EXCLUSIVE lock, so the tasks stay readable and writable
-- while it scans the existing rows, which the narrower check it replaced
-- already held to.
ALTER TABLE tasks VALIDATE CONSTRAINT tasks_status_check;
