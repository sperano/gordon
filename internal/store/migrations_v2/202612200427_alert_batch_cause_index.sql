-- Exact cause containment keeps task linking off the full batch history.
-- PostgreSQL maintains this index for older workers' batch writes too.
CREATE INDEX alert_batches_causes ON alert_batches USING gin (causes);
