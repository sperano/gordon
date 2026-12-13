-- The inbox row the image build scheduler's outbox actions hang on
-- (every action names an inbox row): no delivery, done from the start, so
-- the processor never claims it. One row for every build, so an action
-- may wait for another of its build's (after_key).
INSERT INTO inbox (source, delivery_key, state, finished_at)
VALUES ('gordon', 'gordon/image-builds', 'done', now())
ON CONFLICT (delivery_key) DO NOTHING;
