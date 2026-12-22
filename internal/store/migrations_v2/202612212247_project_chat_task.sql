-- A project's chat: one Gordon-only task per project (origin
-- 'project-chat') whose thread is the owner's conversation with the
-- project's ask Session, about no task in particular. Like the global
-- chat task, the board, inbox, search and project lists leave it out,
-- the router takes only an ask on it, and Gordon never writes its status.
-- At most one such task exists per project.
ALTER TABLE tasks DROP CONSTRAINT tasks_origin_check;
ALTER TABLE tasks ADD CONSTRAINT tasks_origin_check
    CHECK (origin IN ('cluster-triage', 'global-chat', 'project-chat'));
CREATE UNIQUE INDEX tasks_project_chat ON tasks (project) WHERE origin = 'project-chat';

-- project_chat_task is the Gordon id of project's chat task, created on
-- its first read. The web role, which inserts no task, calls it (its
-- EXECUTE is granted by Grant): the caller checks the project is a
-- configured one. Concurrent first reads create one task: the loser's
-- insert does nothing and it reads the winner's row.
CREATE FUNCTION project_chat_task(project text) RETURNS bigint LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
DECLARE
    found bigint;
BEGIN
    INSERT INTO tasks (project, title, status, mode, origin, create_key)
    VALUES (project_chat_task.project, project_chat_task.project || ' chat', 'backlog', 'ask', 'project-chat',
        'project-chat:' || project_chat_task.project)
    ON CONFLICT DO NOTHING;
    SELECT t.id INTO found FROM tasks t WHERE t.origin = 'project-chat' AND t.project = project_chat_task.project;
    RETURN found;
END $$;

REVOKE ALL ON FUNCTION project_chat_task(text) FROM PUBLIC;
