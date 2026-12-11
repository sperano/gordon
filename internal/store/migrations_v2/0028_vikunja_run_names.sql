-- Run names and branches keyed by Gordon's task id (nextgen Gordon
-- M5.2c). A task's new runs are named task-<id>-... and push
-- kelos/task-<id>, unless the task's runs were keyed by its Vikunja id
-- before (vik-<id>-..., kelos/vikunja-<id>): every task that exists now
-- is marked so, whether or not it has run, so a branch or pull request it
-- already has keeps receiving its runs. A task created from now on is
-- not. Additive: older pods never read the column.
ALTER TABLE tasks ADD COLUMN vikunja_run_names boolean NOT NULL DEFAULT false;
UPDATE tasks SET vikunja_run_names = true;
