-- A task the owner deleted (the delete command: a task filed by
-- mistake): the decision's transaction sets deleted_at, and the web
-- reads of the board, the list and the inbox leave the row out. Nothing
-- else changes: the row, its transcript and its runs stay, and its page
-- still answers. Existing rows stay undeleted.
ALTER TABLE tasks ADD COLUMN deleted_at timestamptz;
