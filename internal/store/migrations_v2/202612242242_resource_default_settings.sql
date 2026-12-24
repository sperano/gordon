-- The cores and memory defaults as settings: the core_choices and
-- memory_choices choice a task's runs take when its row chooses none,
-- before the dispatch configuration's default_cores and default_memory.
--
-- project_settings.default_cores and default_memory are the project's
-- own choice; NULL (every existing row) follows the global setting.
-- global_settings.default_cores and default_memory are every project's
-- default; NULL (the seeded row) leaves the dispatch configuration's
-- default_cores and default_memory to decide, as before this migration.
-- Each names a choice of the trusted configuration, which keeps what it
-- means: a name it no longer lists is skipped, never refused.
ALTER TABLE global_settings ADD COLUMN default_cores text, ADD COLUMN default_memory text;

ALTER TABLE project_settings ADD COLUMN default_cores text, ADD COLUMN default_memory text;
