-- Web Push of the owner's notifications (v2 0046_notifications): the
-- browsers that subscribed from the web app's bell, each send's
-- bookkeeping, and the outbox action each new notification queues.
--
-- A subscription is a push service's endpoint and the browser's keys
-- (PushSubscription's toJSON). The web role stores and deletes them
-- (store.SavePushSubscription, store.DeletePushSubscription); the worker
-- reads them and deletes one its push service answers gone.
CREATE TABLE push_subscriptions (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    endpoint   text        NOT NULL UNIQUE CHECK (endpoint LIKE 'https://%'),
    p256dh     text        NOT NULL CHECK (p256dh <> ''),
    auth       text        NOT NULL CHECK (auth <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- A send of a notification to a subscription, as ntfy_sends keeps an
-- ntfy send's: the reservation is made before the send (a send is never
-- made without one), then gets its outcome. A reservation left pending
-- may be a send that arrived, so the worker sends no more of that
-- notification to that subscription (webpush.MaxUnconfirmedSends).
CREATE TABLE web_push_sends (
    notification_id bigint      NOT NULL REFERENCES notifications (id) ON DELETE CASCADE,
    subscription_id bigint      NOT NULL REFERENCES push_subscriptions (id) ON DELETE CASCADE,
    attempt         integer     NOT NULL CHECK (attempt > 0),
    outcome         text        NOT NULL DEFAULT 'pending' CHECK (outcome IN ('pending', 'failed', 'delivered')),
    reserved_at     timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (notification_id, subscription_id, attempt)
);

-- The inbox row the web-push actions hang on (every action names one),
-- as the image builds' (202612132205_image_build_actions): no delivery,
-- done from the start, so the processor never claims it.
INSERT INTO inbox (source, delivery_key, state, finished_at)
VALUES ('gordon', 'gordon/web-push', 'done', now())
ON CONFLICT (delivery_key) DO NOTHING;

-- The status trigger of 0046_notifications, which now also queues the
-- new notification's web-push action (action.WebPushNotification: key
-- web-push:gordon/notification/<id>) while a browser is subscribed, in
-- the transaction that writes the status: every path that notifies
-- pushes, and none twice. Without a subscription nothing is queued, so
-- a deployment that never subscribed has no action to fail.
CREATE OR REPLACE FUNCTION task_status_notification() RETURNS trigger LANGUAGE plpgsql
    SECURITY DEFINER SET search_path FROM CURRENT AS $$
DECLARE
    note bigint;
BEGIN
    UPDATE notifications SET read_at = now() WHERE task_id = NEW.id AND read_at IS NULL;
    INSERT INTO notifications (task_id, kind) VALUES (NEW.id, NEW.status) RETURNING id INTO note;
    IF EXISTS (SELECT 1 FROM push_subscriptions) THEN
        INSERT INTO actions (inbox_id, key, kind, target, family, project)
        SELECT i.id, 'web-push:gordon/notification/' || note, 'web-push', 'gordon/notification/' || note,
               'web-push', NEW.project
        FROM inbox i WHERE i.delivery_key = 'gordon/web-push'
        ON CONFLICT (inbox_id, key) DO NOTHING;
    END IF;
    RETURN NULL;
END $$;
