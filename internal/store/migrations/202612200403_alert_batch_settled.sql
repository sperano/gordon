-- An alert batch's settlement: set once the alert pass recorded the
-- summary of its succeeded triage run, after which the batch links no
-- more tasks and closes once every task linked to it is closed
-- (internal/alerttriage). NULL for a batch not settled yet, and for
-- every batch made before this column: the next pass settles those
-- whose task is still open and whose newest run finished and succeeded,
-- with no run of the task live and no filing pending.
ALTER TABLE alert_batches ADD COLUMN settled_at timestamptz;
