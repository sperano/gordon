-- A standalone proposal is a task an ask filed (its create_task) for
-- the owner's go on the asking task (parent): related to it, not its
-- subtask, and possibly in another project. The owner decides it with
-- the parent's subtasks; the parent's scheduler, completion and wakes
-- leave it out, and an approved one waits in its backlog. A row an
-- older pod inserts is a subtask.
ALTER TABLE agent_subtasks ADD COLUMN standalone boolean NOT NULL DEFAULT false;
