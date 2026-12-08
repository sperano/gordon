-- The fix-suggestions flag: whether a review bot's suggestions (not only
-- its blocking findings) start follow-ups on the task's pull requests.
-- It replaces the fix-suggestions label on the pull request.
--
-- project_settings.fix_suggestions is the project's default, on: every
-- implementation run used to open its pull request with the label.
-- tasks.flag_fix_suggestions is the task's own flag: a new row takes its
-- project's setting (on without settings, internal/store/tasks.go), the
-- task sync never rewrites it, and the suggestions cap turns it off.
--
-- Backfill: every existing row is on, so the open pull requests of tasks
-- created before this migration keep their suggestion fixes. One whose
-- suggestions cap was reached under the label is capped again by the
-- next suggestions-only review, which turns the flag off.
ALTER TABLE project_settings ADD COLUMN fix_suggestions boolean NOT NULL DEFAULT true;
ALTER TABLE tasks ADD COLUMN flag_fix_suggestions boolean NOT NULL DEFAULT true;
