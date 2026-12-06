-- Opens the v2 track: the /v2/ API's tables follow as 0002, 0003, ...
-- They live beside v1's in the same schema and refer to v1's rows (a
-- Vikunja task id, a run name) instead of copying them, so a task exists
-- once whichever API path touches it.
COMMENT ON TABLE schema_migrations_v2 IS 'Applied migrations of the /v2/ API track (internal/store/migrations_v2).';
