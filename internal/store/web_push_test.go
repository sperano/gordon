package store_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// pushStores are the owner's store and the worker's and the web role's,
// on a database with tasks 101 to 103 in the backlog.
type pushStores struct {
	owner, worker, web *store.Store
	dbURL              string
	workerRole         string
	webRole            string
}

func openPushStores(t *testing.T) pushStores {
	t.Helper()
	owner, dbURL := storetest.Open(t)
	rows := []store.TaskRow{}
	for id := int64(101); id <= 103; id++ {
		rows = append(rows, taskRow(id, store.StatusBacklog))
	}
	if _, err := owner.SeedTasks(ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	p := pushStores{owner: owner, dbURL: dbURL, workerRole: role(t, dbURL), webRole: role(t, dbURL)}
	if err := owner.Grant(ctx, store.Roles{Worker: p.workerRole, Web: p.webRole}); err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct {
		name string
		s    **store.Store
	}{{p.workerRole, &p.worker}, {p.webRole, &p.web}} {
		s, err := store.Open(ctx, storetest.WithUser(t, dbURL, r.name, rolePassword))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		*r.s = s
	}
	return p
}

// webPushActions are the web-push actions queued, by key, with their
// family and project.
func webPushActions(t *testing.T, dbURL string) []string {
	t.Helper()
	var out []string
	storetest.QueryRow(t, dbURL, `SELECT coalesce(array_agg(a.key || ' ' || a.family || ' ' || a.project ORDER BY a.id), '{}')
		FROM actions a JOIN inbox i ON i.id = a.inbox_id
		WHERE a.kind = $1 AND i.delivery_key = $2`, []any{string(action.WebPush), store.WebPushInbox}, &out)
	return out
}

// latestNotification is the newest notification's id.
func latestNotification(t *testing.T, dbURL string) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `SELECT max(id) FROM notifications`, nil, &id)
	return id
}

func subscribeEndpoint(t *testing.T, s *store.Store, endpoint string) {
	t.Helper()
	if err := s.SavePushSubscription(ctx, endpoint, "key", "secret"); err != nil {
		t.Fatal(err)
	}
}

// TestNotificationQueuesAWebPushWhileSubscribed: without a subscription
// a new notification queues nothing; with one, each queues its web-push
// action under action.WebPushNotification's key.
func TestNotificationQueuesAWebPushWhileSubscribed(t *testing.T) {
	p := openPushStores(t)
	setStatus(t, p.dbURL, 101, store.StatusWaitingOnYou)
	if got := webPushActions(t, p.dbURL); len(got) != 0 {
		t.Fatalf("actions without a subscription = %v, want none", got)
	}
	subscribeEndpoint(t, p.web, "https://push.example/a")
	setStatus(t, p.dbURL, 102, store.StatusReadyToMerge)
	first := latestNotification(t, p.dbURL)
	// The worker's status write queues it too: the trigger needs no
	// right of the worker's on actions.
	if _, err := roleConn(t, p.dbURL, p.workerRole).Exec(ctx,
		`UPDATE tasks SET status = 'waiting_on_you' WHERE id = 103`); err != nil {
		t.Fatal(err)
	}
	second := latestNotification(t, p.dbURL)
	want := []string{action.WebPushNotification(first).Key + " web-push gordon",
		action.WebPushNotification(second).Key + " web-push gordon"}
	if got := webPushActions(t, p.dbURL); !slices.Equal(got, want) {
		t.Fatalf("actions = %v, want %v", got, want)
	}
	var target string
	storetest.QueryRow(t, p.dbURL, `SELECT target FROM actions WHERE key = $1`,
		[]any{action.WebPushNotification(first).Key}, &target)
	if target != string(action.Notification(first)) {
		t.Fatalf("target = %q, want %q", target, action.Notification(first))
	}
}

// TestSavePushSubscriptionRenewsAndCaps: an endpoint subscribed again
// gets its new keys; a new endpoint past MaxPushSubscriptions is refused,
// an existing one still renewed.
func TestSavePushSubscriptionRenewsAndCaps(t *testing.T) {
	p := openPushStores(t)
	subscribeEndpoint(t, p.web, "https://push.example/0")
	if err := p.web.SavePushSubscription(ctx, "https://push.example/0", "key2", "secret2"); err != nil {
		t.Fatal(err)
	}
	subs, err := p.worker.PushSubscriptions(ctx)
	if err != nil || len(subs) != 1 || subs[0].P256dh != "key2" || subs[0].Auth != "secret2" {
		t.Fatalf("subscriptions = %+v, %v; want endpoint 0 with the new keys", subs, err)
	}
	for i := 1; i < store.MaxPushSubscriptions; i++ {
		subscribeEndpoint(t, p.web, fmt.Sprintf("https://push.example/%d", i))
	}
	err = p.web.SavePushSubscription(ctx, "https://push.example/new", "k", "s")
	if !errors.Is(err, store.ErrTooManyPushSubscriptions) {
		t.Fatalf("SavePushSubscription past the cap = %v, want ErrTooManyPushSubscriptions", err)
	}
	if err := p.web.SavePushSubscription(ctx, "https://push.example/3", "key3", "s"); err != nil {
		t.Fatalf("renewing at the cap = %v, want nil", err)
	}
	if subs, _ := p.worker.PushSubscriptions(ctx); len(subs) != store.MaxPushSubscriptions || subs[3].P256dh != "key3" {
		t.Fatalf("subscriptions = %d, fourth %+v; want %d, the fourth renewed", len(subs), subs[3], store.MaxPushSubscriptions)
	}
}

// TestSavePushSubscriptionWaitsForAConcurrentSave: a new endpoint saved
// while another save holds the lock, one subscription short of the cap,
// waits for it and is refused once it commits. Without the lock its
// count would not see the uncommitted row and both would be stored.
func TestSavePushSubscriptionWaitsForAConcurrentSave(t *testing.T) {
	p := openPushStores(t)
	for i := 1; i < store.MaxPushSubscriptions; i++ {
		subscribeEndpoint(t, p.web, fmt.Sprintf("https://push.example/%d", i))
	}
	holder, err := pgx.Connect(ctx, p.dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close(ctx)
	tx, err := holder.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))",
		store.PushSubscriptionsLock); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO push_subscriptions (endpoint, p256dh, auth)
		VALUES ('https://push.example/held', 'k', 's')`); err != nil {
		t.Fatal(err)
	}
	saved := make(chan error, 1)
	go func() { saved <- p.web.SavePushSubscription(ctx, "https://push.example/late", "k", "s") }()
	waitForLockedSession(t, p.dbURL, saved)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-saved; !errors.Is(err, store.ErrTooManyPushSubscriptions) {
		t.Fatalf("save behind a concurrent one at the cap = %v, want ErrTooManyPushSubscriptions", err)
	}
	if subs, err := p.worker.PushSubscriptions(ctx); err != nil || len(subs) != store.MaxPushSubscriptions {
		t.Fatalf("subscriptions = %d, %v; want %d", len(subs), err, store.MaxPushSubscriptions)
	}
}

func TestDeletePushSubscription(t *testing.T) {
	p := openPushStores(t)
	subscribeEndpoint(t, p.web, "https://push.example/a")
	subscribeEndpoint(t, p.web, "https://push.example/b")
	if ok, err := p.web.DeletePushSubscription(ctx, "https://push.example/a"); err != nil || !ok {
		t.Fatalf("DeletePushSubscription = %v, %v; want true", ok, err)
	}
	if ok, err := p.web.DeletePushSubscription(ctx, "https://push.example/a"); err != nil || ok {
		t.Fatalf("DeletePushSubscription again = %v, %v; want false", ok, err)
	}
	subs, err := p.worker.PushSubscriptions(ctx)
	if err != nil || len(subs) != 1 || subs[0].Endpoint != "https://push.example/b" {
		t.Fatalf("subscriptions = %+v, %v; want b alone", subs, err)
	}
}

// TestWebPushSendsBookkeeping: the worker reads the notification,
// reserves sends and records their outcomes; dropping a subscription
// takes its sends with it.
func TestWebPushSendsBookkeeping(t *testing.T) {
	p := openPushStores(t)
	subscribeEndpoint(t, p.web, "https://push.example/a")
	subscribeEndpoint(t, p.web, "https://push.example/b")
	setStatus(t, p.dbURL, 101, store.StatusWaitingOnYou)
	note := latestNotification(t, p.dbURL)
	n, err := p.worker.PushNote(ctx, note)
	task := gordonIDOf(t, p.dbURL, 101)
	want := store.PushNote{ID: note, Task: task, Title: "T", Project: "gordon", Kind: store.StatusWaitingOnYou}
	if err != nil || n != want {
		t.Fatalf("PushNote = %+v, %v; want %+v", n, err, want)
	}
	subs, err := p.worker.PushSubscriptions(ctx)
	if err != nil || len(subs) != 2 {
		t.Fatalf("subscriptions = %+v, %v", subs, err)
	}
	a, b := subs[0].ID, subs[1].ID
	for _, r := range []struct {
		sub     int64
		attempt int
		o       store.WebPushOutcome
	}{{b, 1, store.WebPushFailed}, {a, 1, store.WebPushDelivered}, {b, 2, ""}} {
		if err := p.worker.ReserveWebPushSend(ctx, note, r.sub, r.attempt); err != nil {
			t.Fatal(err)
		}
		if r.o != "" {
			if err := p.worker.SetWebPushOutcome(ctx, note, r.sub, r.attempt, r.o); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := p.worker.ReserveWebPushSend(ctx, note, a, 1); err == nil {
		t.Fatal("a second reservation of an attempt was accepted")
	}
	got, err := p.worker.WebPushSends(ctx, note)
	wantSends := []store.WebPushSend{{Subscription: a, Attempt: 1, Outcome: store.WebPushDelivered},
		{Subscription: b, Attempt: 1, Outcome: store.WebPushFailed}, {Subscription: b, Attempt: 2, Outcome: store.WebPushPending}}
	if err != nil || !slices.Equal(got, wantSends) {
		t.Fatalf("WebPushSends = %+v, %v; want %+v", got, err, wantSends)
	}
	if err := p.worker.DropPushSubscription(ctx, b); err != nil {
		t.Fatal(err)
	}
	if got, _ := p.worker.WebPushSends(ctx, note); !slices.Equal(got, wantSends[:1]) {
		t.Fatalf("sends after the drop = %+v, want a's alone", got)
	}
	if err := p.worker.SetWebPushOutcome(ctx, note, b, 2, store.WebPushDelivered); !errors.Is(err, store.ErrNoWebPushSend) {
		t.Fatalf("SetWebPushOutcome of a dropped send = %v, want ErrNoWebPushSend", err)
	}
}

// TestPushNoteReadAndDeleted: a notification superseded (read) or of a
// deleted task says so; an unknown id is ErrNoNotification.
func TestPushNoteReadAndDeleted(t *testing.T) {
	p := openPushStores(t)
	setStatus(t, p.dbURL, 101, store.StatusWaitingOnYou)
	first := latestNotification(t, p.dbURL)
	setStatus(t, p.dbURL, 101, store.StatusReadyToMerge)
	if n, err := p.worker.PushNote(ctx, first); err != nil || !n.Read || n.Deleted {
		t.Fatalf("superseded PushNote = %+v, %v; want read", n, err)
	}
	storetest.Exec(t, p.dbURL, `UPDATE tasks SET deleted_at = now() WHERE id = 101`)
	if n, err := p.worker.PushNote(ctx, latestNotification(t, p.dbURL)); err != nil || n.Read || !n.Deleted {
		t.Fatalf("deleted task's PushNote = %+v, %v; want deleted", n, err)
	}
	if _, err := p.worker.PushNote(ctx, first+100); !errors.Is(err, store.ErrNoNotification) {
		t.Fatalf("PushNote of no notification = %v, want ErrNoNotification", err)
	}
}

// TestGrantPushRights: the worker never stores, renews or re-keys a
// subscription; the web role never writes a send, picks a subscription's
// id nor points a stored subscription at another endpoint.
func TestGrantPushRights(t *testing.T) {
	p := openPushStores(t)
	deniedAs(t, p.dbURL, p.workerRole,
		`INSERT INTO push_subscriptions (endpoint, p256dh, auth) VALUES ('https://x', 'k', 's')`,
		`UPDATE push_subscriptions SET auth = 's'`)
	deniedAs(t, p.dbURL, p.webRole,
		`INSERT INTO web_push_sends (notification_id, subscription_id, attempt) VALUES (1, 1, 1)`,
		`UPDATE web_push_sends SET outcome = 'failed'`,
		`INSERT INTO push_subscriptions (id, endpoint, p256dh, auth) OVERRIDING SYSTEM VALUE VALUES (9, 'https://x', 'k', 's')`,
		`UPDATE push_subscriptions SET endpoint = 'https://attacker.example/'`)
}

// webPushMigration is the migration that adds Web Push.
const webPushMigration = "202612170228_web_push.sql"

// TestWebPushMigrationOnAnEarlierDatabase: a database with notifications
// already gets the tables and the trigger's new body, and its earlier
// notifications stay as they were.
func TestWebPushMigrationOnAnEarlierDatabase(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, webPushMigration); err != nil {
		t.Fatal(err)
	}
	// The schema before the migration derives task_key from vikunja_id;
	// the task's Gordon id is the same, as the later re-key would make it.
	storetest.Exec(t, dbURL, `INSERT INTO tasks (id, vikunja_id, project, title, status, mode)
		OVERRIDING SYSTEM VALUE VALUES (101, 101, 'gordon', 'T', 'backlog', 'do')`)
	setStatus(t, dbURL, 101, store.StatusWaitingOnYou)
	before := latestNotification(t, dbURL)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := s.PushNote(ctx, before); err != nil || n.Read || n.Kind != store.StatusWaitingOnYou {
		t.Fatalf("earlier PushNote = %+v, %v; want unread, waiting on you", n, err)
	}
	subscribeEndpoint(t, s, "https://push.example/a")
	setStatus(t, dbURL, 101, store.StatusReadyToMerge)
	want := []string{action.WebPushNotification(latestNotification(t, dbURL)).Key + " web-push gordon"}
	if got := webPushActions(t, dbURL); !slices.Equal(got, want) {
		t.Fatalf("actions = %v, want %v", got, want)
	}
}
