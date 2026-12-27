package store_test

import (
	"testing"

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
// an open task with no live run waits on the owner (an ask task's
// running is its ask, a do task's a live run); queued, review, ready to
// merge and closed tasks stay, and a task waiting already is not
// notified again.
var answeredCases = []answeredCase{
	{store.StatusBacklog, store.ModeAsk, store.StatusWaitingOnYou, true},
	{store.StatusQueued, store.ModeAsk, store.StatusQueued, false},
	{store.StatusRunning, store.ModeAsk, store.StatusWaitingOnYou, true},
	{store.StatusWaitingOnYou, store.ModeAsk, store.StatusWaitingOnYou, false},
	{store.StatusReview, store.ModeAsk, store.StatusReview, false},
	{store.StatusReadyToMerge, store.ModeAsk, store.StatusReadyToMerge, false},
	{store.StatusDone, store.ModeAsk, store.StatusDone, false},
	{store.StatusWontDo, store.ModeAsk, store.StatusWontDo, false},
	{store.StatusBacklog, store.ModeDo, store.StatusWaitingOnYou, true},
	{store.StatusQueued, store.ModeDo, store.StatusQueued, false},
	{store.StatusRunning, store.ModeDo, store.StatusRunning, false},
	{store.StatusWaitingOnYou, store.ModeDo, store.StatusWaitingOnYou, false},
	{store.StatusReview, store.ModeDo, store.StatusReview, false},
	{store.StatusReadyToMerge, store.ModeDo, store.StatusReadyToMerge, false},
	{store.StatusDone, store.ModeDo, store.StatusDone, false},
	{store.StatusWontDo, store.ModeDo, store.StatusWontDo, false},
}

// TestAskReplyStatusPerStatusAndMode: the worker role records an ask's
// reply with the change asklane.Answered makes, which moves the task and
// adds its notification as answeredCases says.
func TestAskReplyStatusPerStatusAndMode(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	for i, c := range answeredCases {
		t.Run(string(c.mode)+"/"+string(c.from), func(t *testing.T) {
			storetest.Exec(t, dbURL, `DELETE FROM tasks WHERE id = $1`, int64(transcriptTask))
			storetest.Exec(t, dbURL, `INSERT INTO tasks (id, project, title, status, mode)
				OVERRIDING SYSTEM VALUE VALUES ($1, 'gordon', 'T', $2, $3)`,
				int64(transcriptTask), string(c.from), string(c.mode))
			before := waitingNotifications(t, dbURL)
			change := asklane.Answered(transcriptTask, c.mode == store.ModeAsk)
			e := askReply("ask/ask-gordon/5/" + string(c.mode) + "-" + string(c.from))
			if err := ws.RecordAskReply(ctx, e, &change); err != nil {
				t.Fatal(err)
			}
			if got := statusOf(t, ws); got != c.want {
				t.Errorf("case %d: status %q, want %q", i, got, c.want)
			}
			added := waitingNotifications(t, dbURL) - before
			want := 0
			if c.notify {
				want = 1
			}
			if added != want {
				t.Errorf("case %d: %d waiting_on_you notifications added, want %d", i, added, want)
			}
		})
	}
}

// waitingNotifications counts the transcript task's waiting_on_you
// notifications, read or not.
func waitingNotifications(t *testing.T, dbURL string) int {
	t.Helper()
	var n int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM notifications WHERE task_id = $1 AND kind = 'waiting_on_you'`,
		[]any{int64(transcriptTask)}, &n)
	return n
}
