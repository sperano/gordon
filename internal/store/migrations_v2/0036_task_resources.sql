-- A task's choice of cores and memory limit, which Gordon holds instead
-- of a Vikunja label: each is the name of a choice the trusted dispatch
-- configuration lists (a core_labels or memory_labels key), never a
-- value, so the configuration keeps what a choice means. NULL is no
-- choice: dispatch then reads the task's labels as before. The task sync
-- fills a column from the labels only while it is NULL, so a choice made
-- in Gordon is never overwritten. Existing rows start without a choice
-- and are filled by the next sync pass.
ALTER TABLE tasks ADD COLUMN cores text CHECK (cores <> ''),
    ADD COLUMN memory text CHECK (memory <> '');
