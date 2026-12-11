-- Ask is every project's default mode: a task created without a mode
-- (the web app's new-task form, quick add) is answered from the
-- project's warm Session instead of starting an implementation run. A
-- project without an ask_session still creates it in do
-- (route.newTaskMode). Only the rows nobody edited since they were
-- seeded (updated_by NULL) change: an owner's choice of do stays.
UPDATE project_settings SET default_mode = 'ask'
WHERE default_mode = 'do' AND updated_by IS NULL;
