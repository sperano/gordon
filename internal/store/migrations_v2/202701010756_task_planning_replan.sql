-- A planning request's owner's text, and its link to the move its
-- Session sent: a Session that finds its task filed in the wrong project
-- moves it (move_task), and Gordon then asks the new project's Session
-- for the plan, with the same text (event.ReplanCommand).
--
--   text         the owner's plan-now text ('' for none);
--   move_action  the key of the move-task action the request's Session
--                sent ('' for none): the move, once made, supersedes the
--                request (reason 'moved') if still pending and queues the
--                re-plan, once.
--
-- Additive: older pods never read the new columns, and a row they write
-- keeps the defaults (no text kept, no re-plan).
ALTER TABLE task_planning ADD COLUMN text text NOT NULL DEFAULT '';
ALTER TABLE task_planning ADD COLUMN move_action text NOT NULL DEFAULT '';
