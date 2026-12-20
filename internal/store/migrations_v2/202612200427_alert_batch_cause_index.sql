-- Ensure the index exists for databases that already ran the links backfill.
-- PostgreSQL maintains this index for older workers' batch writes too.
SET LOCAL lock_timeout = '500ms';
CREATE INDEX IF NOT EXISTS alert_batches_causes ON alert_batches USING gin (causes);
