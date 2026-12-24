-- Auto merge as a setting: whether a new task takes the trusted
-- auto-merge label when its creation does not say (the web app's form
-- and quick add, an agent's create_task and create_subtasks, a triage
-- task alike).
--
-- global_settings is one row of the owner's settings that are no
-- project's: auto_merge is the default of every project that does not
-- set its own, on, as the web app's new-task form defaulted to before
-- this migration.
--
-- project_settings.auto_merge is the project's own choice; NULL (every
-- existing row) follows global_settings.auto_merge.
CREATE TABLE global_settings (
    id boolean PRIMARY KEY DEFAULT true CHECK (id),
    auto_merge boolean NOT NULL DEFAULT true,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by text
);

INSERT INTO global_settings DEFAULT VALUES;

ALTER TABLE project_settings ADD COLUMN auto_merge boolean;
