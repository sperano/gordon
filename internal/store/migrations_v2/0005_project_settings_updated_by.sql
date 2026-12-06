-- Who last edited a project's settings through /v2/: the Authentik
-- username the v2 listener authenticated (X-authentik-username). NULL for
-- a row nobody edited since it was seeded, and for edits by receivers
-- older than this column. Later v2 rows that start work record
-- requested_by the same way.
ALTER TABLE project_settings ADD COLUMN updated_by text CHECK (updated_by <> '');
