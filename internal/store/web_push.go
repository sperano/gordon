package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// WebPushInbox is the delivery key of the inbox row the web-push
// actions are queued on (migration 202612170228_web_push): no delivery,
// done from the start.
const WebPushInbox = "gordon/web-push"

// MaxPushSubscriptions bounds the browsers subscribed at once: each new
// notification is sent to every one of them.
const MaxPushSubscriptions = 20

// ErrTooManyPushSubscriptions is a new subscription past
// MaxPushSubscriptions.
var ErrTooManyPushSubscriptions = errors.New("too many push subscriptions")

// pushSubscriptionsLock is the advisory lock key every
// SavePushSubscription holds around its count and insert, so two new
// browsers subscribing at once cannot both pass the cap.
const pushSubscriptionsLock = "gordon/push-subscriptions"

// PushSubscription is a browser subscribed to the notifications
// (push_subscriptions): its push service's endpoint and its keys.
type PushSubscription struct {
	ID       int64
	Endpoint string
	P256dh   string
	Auth     string
}

// SavePushSubscription stores a browser's subscription, or renews the
// keys of the one stored under its endpoint (a browser subscribing
// again); a new one past MaxPushSubscriptions is refused. Saves are
// serialised by pushSubscriptionsLock: under READ COMMITTED, two inserts
// counting at once would each see room for one more.
func (s *Store) SavePushSubscription(ctx context.Context, endpoint, p256dh, auth string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))",
			pushSubscriptionsLock); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE push_subscriptions SET p256dh = $2, auth = $3, updated_at = now()
			WHERE endpoint = $1`, endpoint, p256dh, auth)
		if err != nil || tag.RowsAffected() > 0 {
			return err
		}
		tag, err = tx.Exec(ctx, `INSERT INTO push_subscriptions (endpoint, p256dh, auth)
			SELECT $1, $2, $3 WHERE (SELECT count(*) FROM push_subscriptions) < $4
			ON CONFLICT (endpoint) DO UPDATE SET p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth, updated_at = now()`,
			endpoint, p256dh, auth, MaxPushSubscriptions)
		if err == nil && tag.RowsAffected() == 0 {
			err = ErrTooManyPushSubscriptions
		}
		return err
	})
}

// DeletePushSubscription forgets the subscription of endpoint, with its
// sends; it reports whether one was stored.
func (s *Store) DeletePushSubscription(ctx context.Context, endpoint string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM push_subscriptions WHERE endpoint = $1`, endpoint)
	return tag.RowsAffected() > 0, err
}

// DropPushSubscription forgets subscription id, with its sends: its
// push service answered that it is gone.
func (s *Store) DropPushSubscription(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM push_subscriptions WHERE id = $1`, id)
	return err
}

// PushSubscriptions are the stored subscriptions, oldest first.
func (s *Store) PushSubscriptions(ctx context.Context) ([]PushSubscription, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, endpoint, p256dh, auth FROM push_subscriptions ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[PushSubscription])
}

// PushNote is what a notification's push says, and whether it is still
// worth sending.
type PushNote struct {
	ID      int64
	Task    int64
	Title   string
	Project string
	Kind    TaskStatus
	// Read is a notification the owner read (or a later one of its task
	// superseded); Deleted, one whose task was deleted.
	Read    bool
	Deleted bool
}

// ErrNoNotification is a notification id with no row.
var ErrNoNotification = errors.New("no such notification")

// PushNote reads notification id with its task's title and project.
func (s *Store) PushNote(ctx context.Context, id int64) (PushNote, error) {
	n := PushNote{ID: id}
	err := s.pool.QueryRow(ctx, `SELECT n.task_id, t.title, t.project, n.kind, n.read_at IS NOT NULL,
			t.deleted_at IS NOT NULL
		FROM notifications n JOIN tasks t ON t.id = n.task_id WHERE n.id = $1`, id).
		Scan(&n.Task, &n.Title, &n.Project, &n.Kind, &n.Read, &n.Deleted)
	if errors.Is(err, pgx.ErrNoRows) {
		return n, ErrNoNotification
	}
	return n, err
}

// WebPushOutcome is what became of a web push send
// (web_push_sends.outcome).
type WebPushOutcome string

const (
	// WebPushPending is a send reserved whose outcome is unknown: it may
	// have reached the push service.
	WebPushPending WebPushOutcome = "pending"
	// WebPushFailed is a send the push service did not take, which a
	// later one retries.
	WebPushFailed    WebPushOutcome = "failed"
	WebPushDelivered WebPushOutcome = "delivered"
)

// WebPushSend is one send of a notification to a subscription.
type WebPushSend struct {
	Subscription int64
	Attempt      int
	Outcome      WebPushOutcome
}

// WebPushSends are the sends of notification note, by subscription and
// attempt.
func (s *Store) WebPushSends(ctx context.Context, note int64) ([]WebPushSend, error) {
	rows, err := s.pool.Query(ctx, `SELECT subscription_id, attempt, outcome FROM web_push_sends
		WHERE notification_id = $1 ORDER BY subscription_id, attempt`, note)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[WebPushSend])
}

// ReserveWebPushSend records send attempt of notification note to
// subscription sub, pending, before it is made.
func (s *Store) ReserveWebPushSend(ctx context.Context, note, sub int64, attempt int) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO web_push_sends (notification_id, subscription_id, attempt)
		VALUES ($1, $2, $3)`, note, sub, attempt)
	return err
}

// ErrNoWebPushSend is an outcome recorded for a send never reserved (or
// whose subscription was deleted since).
var ErrNoWebPushSend = errors.New("no such web push send reserved")

// SetWebPushOutcome records the outcome of a reserved send.
func (s *Store) SetWebPushOutcome(ctx context.Context, note, sub int64, attempt int, o WebPushOutcome) error {
	tag, err := s.pool.Exec(ctx, `UPDATE web_push_sends SET outcome = $4, updated_at = now()
		WHERE notification_id = $1 AND subscription_id = $2 AND attempt = $3`, note, sub, attempt, string(o))
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrNoWebPushSend
	}
	return err
}
