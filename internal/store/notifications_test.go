package store_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// notification is what a test compares of a store.Notification: its
// task's Vikunja id (webStore's tasks are 101 to 106), its kind and
// whether it is read.
type notification struct {
	task int64
	kind store.TaskStatus
	read bool
}

// notificationsOf reads s's notifications (newest first) and unread count.
func notificationsOf(t *testing.T, s *store.Store, dbURL string, limit int) ([]notification, int) {
	t.Helper()
	ns, unread, err := s.Notifications(ctx, limit)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]notification, 0, len(ns))
	for _, n := range ns {
		var vid int64
		storetest.QueryRow(t, dbURL, `SELECT vikunja_id FROM tasks WHERE id = $1`, []any{n.Task}, &vid)
		if n.Title != "T" || n.Project != "gordon" {
			t.Errorf("notification %d task = %q in %q, want T in gordon", n.ID, n.Title, n.Project)
		}
		out = append(out, notification{task: vid, kind: n.Kind, read: n.ReadAt != nil})
	}
	return out, unread
}

// TestStatusChangesNotify: a task entering waiting_on_you or
// ready_to_merge gets a notification; another status, a status written
// again unchanged, and a row inserted already waiting do not.
func TestStatusChangesNotify(t *testing.T) {
	owner, web, dbURL := webStore(t)
	setStatus(t, dbURL, 101, store.StatusWaitingOnYou)
	setStatus(t, dbURL, 102, store.StatusReview)
	setStatus(t, dbURL, 102, store.StatusReadyToMerge)
	setStatus(t, dbURL, 101, store.StatusWaitingOnYou)
	if _, err := owner.SyncTasks(ctx, []store.TaskRow{taskRow(110, store.StatusWaitingOnYou)}, nil); err != nil {
		t.Fatal(err)
	}
	got, unread := notificationsOf(t, web, dbURL, 10)
	want := []notification{{102, store.StatusReadyToMerge, false}, {101, store.StatusWaitingOnYou, false}}
	if !slices.Equal(got, want) || unread != 2 {
		t.Fatalf("notifications = %+v, %d unread; want %+v, 2", got, unread, want)
	}
}

// TestNotificationSupersedesTheTasksUnread: a task's new notification
// marks its unread ones read, which leaves the list, not another task's.
func TestNotificationSupersedesTheTasksUnread(t *testing.T) {
	_, web, dbURL := webStore(t)
	setStatus(t, dbURL, 101, store.StatusWaitingOnYou)
	setStatus(t, dbURL, 102, store.StatusWaitingOnYou)
	setStatus(t, dbURL, 101, store.StatusRunning)
	setStatus(t, dbURL, 101, store.StatusReadyToMerge)
	got, unread := notificationsOf(t, web, dbURL, 10)
	want := []notification{{101, store.StatusReadyToMerge, false}, {102, store.StatusWaitingOnYou, false}}
	if !slices.Equal(got, want) || unread != 2 {
		t.Fatalf("notifications = %+v, %d unread; want %+v, 2", got, unread, want)
	}
}

// TestNotificationsLimitSkipsTheRead: the limit counts only unread
// notifications, so read ones newer than an unread one do not push it
// out of the list.
func TestNotificationsLimitSkipsTheRead(t *testing.T) {
	_, web, dbURL := webStore(t)
	for _, id := range []int64{101, 102, 103} {
		setStatus(t, dbURL, id, store.StatusWaitingOnYou)
	}
	storetest.Exec(t, dbURL, `UPDATE notifications SET read_at = now()
		WHERE task_id IN (SELECT id FROM tasks WHERE vikunja_id IN (102, 103))`)
	got, unread := notificationsOf(t, web, dbURL, 1)
	want := []notification{{101, store.StatusWaitingOnYou, false}}
	if !slices.Equal(got, want) || unread != 1 {
		t.Fatalf("notifications = %+v, %d unread; want %+v, 1", got, unread, want)
	}
}

// TestNotificationsLimitKeepsTheUnreadCount: the list stops at limit,
// the newest first; the count holds the unread past it.
func TestNotificationsLimitKeepsTheUnreadCount(t *testing.T) {
	_, web, dbURL := webStore(t)
	for _, id := range []int64{101, 102, 103} {
		setStatus(t, dbURL, id, store.StatusWaitingOnYou)
	}
	got, unread := notificationsOf(t, web, dbURL, 2)
	want := []notification{{103, store.StatusWaitingOnYou, false}, {102, store.StatusWaitingOnYou, false}}
	if !slices.Equal(got, want) || unread != 3 {
		t.Fatalf("notifications = %+v, %d unread; want %+v, 3", got, unread, want)
	}
}

// TestNotificationsLeaveOutDeletedTasks: a deleted task's notifications
// are neither listed nor counted unread.
func TestNotificationsLeaveOutDeletedTasks(t *testing.T) {
	_, web, dbURL := webStore(t)
	setStatus(t, dbURL, 101, store.StatusWaitingOnYou)
	setStatus(t, dbURL, 102, store.StatusWaitingOnYou)
	storetest.Exec(t, dbURL, `UPDATE tasks SET deleted_at = now() WHERE vikunja_id = 101`)
	got, unread := notificationsOf(t, web, dbURL, 10)
	want := []notification{{102, store.StatusWaitingOnYou, false}}
	if !slices.Equal(got, want) || unread != 1 {
		t.Fatalf("notifications = %+v, %d unread; want %+v, 1", got, unread, want)
	}
}

// TestMarkNotificationsRead: up to an id, for every task or only one;
// a later notification stays unread, and the ones read leave the list.
func TestMarkNotificationsRead(t *testing.T) {
	_, web, dbURL := webStore(t)
	for _, id := range []int64{101, 102, 103, 104} {
		setStatus(t, dbURL, id, store.StatusWaitingOnYou)
	}
	ns, _, err := web.Notifications(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	// Newest first: 104, 103, 102, 101.
	task103 := gordonIDOf(t, dbURL, 103)
	if n, err := web.MarkNotificationsRead(ctx, ns[0].ID, &task103); n != 1 || err != nil {
		t.Fatalf("MarkNotificationsRead(task 103) = %d, %v; want 1", n, err)
	}
	if n, err := web.MarkNotificationsRead(ctx, ns[2].ID, nil); n != 2 || err != nil {
		t.Fatalf("MarkNotificationsRead(up to 102's) = %d, %v; want 2", n, err)
	}
	if n, err := web.MarkNotificationsRead(ctx, ns[2].ID, nil); n != 0 || err != nil {
		t.Fatalf("MarkNotificationsRead again = %d, %v; want 0", n, err)
	}
	got, unread := notificationsOf(t, web, dbURL, 10)
	want := []notification{{104, store.StatusWaitingOnYou, false}}
	if !slices.Equal(got, want) || unread != 1 {
		t.Fatalf("notifications = %+v, %d unread; want %+v, 1", got, unread, want)
	}
}

// TestGrantNotifications: a worker writing a status notifies through
// the trigger without a right on the table; the web role reads and
// marks read, but neither inserts, deletes nor rewrites a row; the
// worker reads only the columns a push needs (store.PushNote) and the
// receiver cannot read the table.
func TestGrantNotifications(t *testing.T) {
	owner, web, dbURL, webName := webRole(t)
	worker := role(t, dbURL)
	receiver := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Receiver: receiver, Web: webName}); err != nil {
		t.Fatal(err)
	}
	wconn := roleConn(t, dbURL, worker)
	if _, err := wconn.Exec(ctx, `UPDATE tasks SET status = 'waiting_on_you' WHERE vikunja_id = 101`); err != nil {
		t.Fatalf("worker status write: %v", err)
	}
	if got, unread := notificationsOf(t, web, dbURL, 10); len(got) != 1 || unread != 1 {
		t.Fatalf("notifications = %+v, %d unread; want the worker's change", got, unread)
	}
	deniedAs(t, dbURL, webName, `INSERT INTO notifications (task_id, kind) SELECT id, 'waiting_on_you' FROM tasks LIMIT 1`,
		`DELETE FROM notifications`, `UPDATE notifications SET kind = 'ready_to_merge'`, `UPDATE notifications SET at = now()`)
	deniedAs(t, dbURL, worker, `SELECT at FROM notifications`, `UPDATE notifications SET read_at = now()`,
		`DELETE FROM notifications`)
	deniedAs(t, dbURL, receiver, `SELECT 1 FROM notifications`)
}

// notificationsPrevV2Version is v2 0045_task_priority, the migration
// before the notifications.
const notificationsPrevV2Version = 45

// TestMigrateNotificationsOnAnEarlierDatabase: a database migrated
// through 0045 applies the notifications on top, and a status change
// after it notifies.
func TestMigrateNotificationsOnAnEarlierDatabase(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, notificationsPrevV2Version); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Migrate(ctx); n != store.LatestVersions().V2-notificationsPrevV2Version || err != nil {
		t.Fatalf("Migrate = %d, %v", n, err)
	}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{taskRow(101, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	setStatus(t, dbURL, 101, store.StatusWaitingOnYou)
	if got, unread := notificationsOf(t, s, dbURL, 10); len(got) != 1 || unread != 1 {
		t.Fatalf("notifications = %+v, %d unread; want one", got, unread)
	}
}
