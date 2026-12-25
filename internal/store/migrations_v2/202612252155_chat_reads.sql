-- How far the owner has read each chat (the global chat's task, a
-- project's): the id of the last transcript entry seen on its page. The
-- inbox lists a chat with an agent reply past that id as unread
-- (store.UnreadChats); the chat's page moves it forward
-- (store.MarkChatRead), never back. Only the web role touches it.
CREATE TABLE chat_reads (
    task_id      bigint      PRIMARY KEY REFERENCES tasks (id) ON DELETE CASCADE,
    read_through bigint      NOT NULL CHECK (read_through >= 0),
    read_at      timestamptz NOT NULL DEFAULT now()
);

-- The replies recorded before the inbox listed chats count as read: the
-- owner saw them on the chat's page, and the inbox would otherwise list
-- every chat at once on the deploy.
INSERT INTO chat_reads (task_id, read_through)
SELECT t.id, max(e.id) FROM tasks t JOIN transcript_entries e ON e.task_key = t.id
WHERE t.origin IN ('global-chat', 'project-chat')
GROUP BY t.id;
