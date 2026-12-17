-- The discuss (plan) task mode is gone: a task is ask, do or a label mode
-- (ops, aws-apply, ansible-apply), and its agent's subtasks are all
-- proposals in do. A discuss task, subtask or project default becomes do
-- (a run on a task used to be read-only in discuss; a do on a task not
-- started now starts it), and the checks no longer admit the value.
UPDATE tasks SET mode = 'do' WHERE mode = 'discuss';
ALTER TABLE tasks DROP CONSTRAINT tasks_mode_check;
ALTER TABLE tasks ADD CONSTRAINT tasks_mode_check CHECK (mode IN
    ('ask', 'do', 'ops', 'aws-apply', 'ansible-apply'));

UPDATE agent_subtasks SET mode = 'do' WHERE mode = 'discuss';
ALTER TABLE agent_subtasks DROP CONSTRAINT agent_subtasks_mode_check;
ALTER TABLE agent_subtasks ADD CONSTRAINT agent_subtasks_mode_check CHECK (mode IN ('do'));

UPDATE project_settings SET default_mode = 'do' WHERE default_mode = 'discuss';
ALTER TABLE project_settings DROP CONSTRAINT project_settings_default_mode_check;
ALTER TABLE project_settings ADD CONSTRAINT project_settings_default_mode_check CHECK (default_mode IN ('ask', 'do'));
