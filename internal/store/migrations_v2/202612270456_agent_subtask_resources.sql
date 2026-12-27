-- The cores and memory choices an agent asked for on a subtask it
-- proposed (create_subtasks' cores and memory): the names of choices of
-- the trusted dispatch configuration, NULL for none (the task's runs
-- take the default). They are applied to the subtask's task row when it
-- is created; from then on the row's own choices (set-resources) are
-- the subtask's, and these stay as the agent asked.
ALTER TABLE agent_subtasks
    ADD COLUMN cores  text CHECK (cores <> ''),
    ADD COLUMN memory text CHECK (memory <> '');
