package store_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/asklane"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// answeredCase is a task's starting status and mode, the status a
// recorded ask reply leaves it in, and whether that reply adds a
// waiting_on_you notification.
type answeredCase struct {
	from   store.TaskStatus
	mode   store.TaskMode
	want   store.TaskStatus
	notify bool
}

// answeredCases are every starting status for an ask task and a do task:
// an ask task waits on the owner from running (its ask) or the backlog;
// any other status stays, a do task's always (its runs own it, and a
// never-started do task must stay startable); every open task with no
// live run is notified, a do task's running being a live run.
var answeredCases = []answeredCase{
	{store.StatusBacklog, store.ModeAsk, store.StatusWaitingOnYou, true},
	{store.StatusQueued, store.ModeAsk, store.StatusQueued, true},
	{store.StatusRunning, store.ModeAsk, store.StatusWaitingOnYou, true},
	{store.StatusWaitingOnYou, store.ModeAsk, store.StatusWaitingOnYou, true},
	{store.StatusReview, store.ModeAsk, store.StatusReview, true},
	{store.StatusReadyToMerge, store.ModeAsk, store.StatusReadyToMerge, true},
	{store.StatusDone, store.ModeAsk, store.StatusDone, false},
	{store.StatusWontDo, store.ModeAsk, store.StatusWontDo, false},
	{store.StatusBacklog, store.ModeDo, store.StatusBacklog, true},
	{store.StatusQueued, store.ModeDo, store.StatusQueued, true},
	{store.StatusRunning, store.ModeDo, store.StatusRunning, false},
	{store.StatusWaitingOnYou, store.ModeDo, store.StatusWaitingOnYou, true},
	{store.StatusReview, store.ModeDo, store.StatusReview, true},
	{store.StatusReadyToMerge, store.ModeDo, store.StatusReadyToMerge, true},
	{store.StatusDone, store.ModeDo, store.StatusDone, false},
	{store.StatusWontDo, store.ModeDo, store.StatusWontDo, false},
}

// TestAskReplyStatusPerStatusAndMode: the worker role records an ask's
// reply with what asklane.Answered makes it do, which moves the task and
// adds its notification as answeredCases says, the earlier unread one
// read.
func TestAskReplyStatusPerStatusAndMode(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	for _, c := range answeredCases {
		t.Run(string(c.mode)+"/"+string(c.from), func(t *testing.T) {
			seedAnsweredTask(t, dbURL, c.from, c.mode, "")
			// An earlier unread notification, which a new one supersedes.
			storetest.Exec(t, dbURL, `INSERT INTO notifications (task_id, kind) VALUES ($1, 'waiting_on_you')`,
				int64(transcriptTask))
			earlier := latestNotification(t, dbURL)
			recordAnswer(t, ws, "ask/ask-gordon/5/"+string(c.mode)+"-"+string(c.from), c.mode)
			if got := statusOf(t, ws); got != c.want {
				t.Errorf("status %q, want %q", got, c.want)
			}
			want := []string{}
			if c.notify {
				want = []string{"waiting_on_you unread"}
			}
			if got := notificationsAfter(t, dbURL, earlier); !slices.Equal(got, want) {
				t.Errorf("notifications added %v, want %v", got, want)
			}
			if got, wantUnread := unreadNotifications(t, dbURL), 1; got != wantUnread {
				t.Errorf("%d unread notifications, want %d", got, wantUnread)
			}
		})
	}
}

// TestAskReplyNotifiesOnce: a reply recorded again (a retry after a
// lost answer) notifies nothing more.
func TestAskReplyNotifiesOnce(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	seedAnsweredTask(t, dbURL, store.StatusReview, store.ModeDo, "")
	recordAnswer(t, ws, "ask/ask-gordon/5/k1", store.ModeDo)
	recordAnswer(t, ws, "ask/ask-gordon/5/k1", store.ModeDo)
	if got := notificationsAfter(t, dbURL, 0); !slices.Equal(got, []string{"waiting_on_you unread"}) {
		t.Fatalf("notifications %v, want one unread waiting_on_you", got)
	}
}

// TestAskReplyNotifiesNoChatOrDeletedTask: a chat task's answer (a
// project's chat, its status never Gordon's to write) and a deleted
// task's notify nothing.
func TestAskReplyNotifiesNoChatOrDeletedTask(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	seedAnsweredTask(t, dbURL, store.StatusBacklog, store.ModeDo, "project-chat")
	recordAnswer(t, ws, "ask/ask-gordon/5/chat", store.ModeDo)
	// Checked before the next seed, which deletes the task and, by
	// cascade, any notification of it.
	if got := notificationsAfter(t, dbURL, 0); len(got) != 0 {
		t.Fatalf("chat task notifications %v, want none", got)
	}
	seedAnsweredTask(t, dbURL, store.StatusBacklog, store.ModeDo, "")
	storetest.Exec(t, dbURL, `UPDATE tasks SET deleted_at = now() WHERE id = $1`, int64(transcriptTask))
	recordAnswer(t, ws, "ask/ask-gordon/5/deleted", store.ModeDo)
	if got := notificationsAfter(t, dbURL, 0); len(got) != 0 {
		t.Fatalf("deleted task notifications %v, want none", got)
	}
}

// TestAskReplyNotifiesAfterTheLastAsk: while another ask on the task is
// unanswered (a fan-out's second Session), a reply notifies nothing;
// the last one does.
func TestAskReplyNotifiesAfterTheLastAsk(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	seedAnsweredTask(t, dbURL, store.StatusReview, store.ModeDo, "")
	const value = "5/cmd"
	seedTaskAsk(t, dbURL, action.AskSession, "ask-a", value, store.ActionRunning, `{"task":5}`)
	seedTaskAsk(t, dbURL, action.AskSession, "ask-b", value, store.ActionRunning, `{"task":5}`)
	recordAnswer(t, ws, "ask/ask-a/"+value, store.ModeDo)
	if got := notificationsAfter(t, dbURL, 0); len(got) != 0 {
		t.Fatalf("notifications with an ask unanswered %v, want none", got)
	}
	recordAnswer(t, ws, "ask/ask-b/"+value, store.ModeDo)
	if got := notificationsAfter(t, dbURL, 0); !slices.Equal(got, []string{"waiting_on_you unread"}) {
		t.Fatalf("notifications after the last reply %v, want one unread waiting_on_you", got)
	}
}

// TestAskAnswerQueuesAWebPushWhileSubscribed: an answer's notification,
// like a status change's, queues its web-push action while a browser is
// subscribed.
func TestAskAnswerQueuesAWebPushWhileSubscribed(t *testing.T) {
	p := openPushStores(t)
	subscribeEndpoint(t, p.web, "https://push.example/a")
	answer := asklane.Answered(101, false)
	e := store.TranscriptEntry{TaskID: 101, Key: "ask/ask-gordon/101/k1", Source: store.SourceGordon,
		Kind: store.KindAgentReply, Body: "Because."}
	if err := p.worker.RecordAskReply(ctx, e, &answer); err != nil {
		t.Fatal(err)
	}
	note := latestNotification(t, p.dbURL)
	if n, err := p.owner.PushNote(ctx, note); err != nil || n.Task != 101 || n.Kind != store.StatusWaitingOnYou {
		t.Fatalf("PushNote = %+v, %v; want task 101 waiting on you", n, err)
	}
	want := []string{action.WebPushNotification(note).Key + " web-push gordon"}
	if got := webPushActions(t, p.dbURL); !slices.Equal(got, want) {
		t.Fatalf("actions = %v, want %v", got, want)
	}
}

// seedAnsweredTask makes the transcript task a fresh row in status and
// mode, of origin (none when "").
func seedAnsweredTask(t *testing.T, dbURL string, status store.TaskStatus, mode store.TaskMode, origin string) {
	t.Helper()
	storetest.Exec(t, dbURL, `DELETE FROM tasks WHERE id = $1`, int64(transcriptTask))
	storetest.Exec(t, dbURL, `INSERT INTO tasks (id, project, title, status, mode, origin)
		OVERRIDING SYSTEM VALUE VALUES ($1, 'gordon', 'T', $2, $3, NULLIF($4, ''))`,
		int64(transcriptTask), string(status), string(mode), origin)
}

// recordAnswer records an ask's reply keyed key on the transcript task
// in mode, with what asklane.Answered makes it do.
func recordAnswer(t *testing.T, ws *store.Store, key string, mode store.TaskMode) {
	t.Helper()
	answer := asklane.Answered(transcriptTask, mode == store.ModeAsk)
	if err := ws.RecordAskReply(ctx, askReply(key), &answer); err != nil {
		t.Fatal(err)
	}
}

// notificationsAfter are the transcript task's notifications after id,
// oldest first, as "<kind> read|unread".
func notificationsAfter(t *testing.T, dbURL string, id int64) []string {
	t.Helper()
	var out []string
	storetest.QueryRow(t, dbURL, `SELECT coalesce(array_agg(kind || CASE WHEN read_at IS NULL THEN ' unread' ELSE ' read' END
		ORDER BY id), '{}') FROM notifications WHERE task_id = $1 AND id > $2`,
		[]any{int64(transcriptTask), id}, &out)
	return out
}

// unreadNotifications counts the transcript task's unread notifications.
func unreadNotifications(t *testing.T, dbURL string) int {
	t.Helper()
	var n int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM notifications WHERE task_id = $1 AND read_at IS NULL`,
		[]any{int64(transcriptTask)}, &n)
	return n
}
