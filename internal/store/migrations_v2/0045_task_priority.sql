-- The owner's priority of a task: low, medium, high or urgent, NULL for
-- none. Gordon holds it alone (neither the task sync nor the Vikunja
-- import writes it); the web role sets it (store.SetTaskPriority).
-- Existing rows start without one.
ALTER TABLE tasks ADD COLUMN priority text
    CHECK (priority IN ('low', 'medium', 'high', 'urgent'));
