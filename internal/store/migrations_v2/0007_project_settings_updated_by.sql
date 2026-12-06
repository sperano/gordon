-- Who last edited a project's settings through /v2/: the Authentik
-- username the v2 listener authenticated (X-authentik-username). NULL for
-- a row nobody edited since it was seeded. An edit by a receiver older
-- than this column leaves it unchanged (NULL, or the previous editor).
-- Later v2 rows that start work record requested_by the same way.
ALTER TABLE project_settings ADD COLUMN updated_by text CHECK (updated_by <> '');
