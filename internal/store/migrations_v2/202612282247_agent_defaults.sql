-- The default agents as settings: one for implementation, one for chat
-- and one for planning, set globally and, for chat and planning, per
-- project.
--
-- global_settings.default_agent is the implementation agent a project
-- without a settings row takes, and the agent the worker seeds a new
-- project's row with; NULL (the seeded row) leaves the routing
-- configuration's auto_assign_variant, then default_variant, to decide,
-- as before this migration. project_settings.default_agent stays the
-- project's own, NOT NULL.
--
-- chat_agent answers a task's asks and the project chat, plan_agent a
-- plan-now and an ask-first ask: each names the agent of one of the
-- project's ask Sessions (the routing configuration's ask_session and
-- fan_out_sessions), whose Session then answers. A project's NULL (every
-- existing row) follows the global setting; the global NULL (the seeded
-- row) leaves the project's ask_session to answer, as before this
-- migration. A name the project's Sessions no longer run is skipped for
-- the next level, never refused.
ALTER TABLE global_settings
    ADD COLUMN default_agent text CHECK (default_agent <> ''),
    ADD COLUMN chat_agent text CHECK (chat_agent <> ''),
    ADD COLUMN plan_agent text CHECK (plan_agent <> '');

ALTER TABLE project_settings
    ADD COLUMN chat_agent text CHECK (chat_agent <> ''),
    ADD COLUMN plan_agent text CHECK (plan_agent <> '');
