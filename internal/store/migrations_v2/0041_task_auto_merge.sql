-- The auto-merge flag: whether the task carries the auto-merge label its
-- trusted creator made (policy auto_merge_label, auto_merge_label_creator),
-- on which the readiness family merges the task's pull request once its
-- head is ready. The label stays the state routing reads, from the fresh
-- Vikunja task; this column is its copy for the web app, which the task
-- sync rewrites on every pass as it does flag_local. Existing rows start
-- off and are filled by the next sync pass.
ALTER TABLE tasks ADD COLUMN flag_auto_merge boolean NOT NULL DEFAULT false;
