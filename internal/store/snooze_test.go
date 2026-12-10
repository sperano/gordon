package store_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// Fixed times far from the test's clock: a snooze ending in the distant
// future is in force, one ended in the distant past is over.
var (
	farFuture = time.Date(2100, 1, 2, 3, 4, 5, 0, time.UTC)
	farPast   = time.Date(2000, 1, 2, 3, 4, 5, 0, time.UTC)
)

// snoozeStore is webStore with Vikunja task 102 blocking 101 and 103.
func snoozeStore(t *testing.T) (owner, web *store.Store, dbURL string) {
	t.Helper()
	owner, web, dbURL = webStore(t)
	rels := []store.TaskRelation{{Task: 101, Kind: store.RelationBlockedBy, Other: 102},
		{Task: 103, Kind: store.RelationBlockedBy, Other: 102}}
	if _, err := owner.SyncTasks(ctx, []store.TaskRow{taskRow(101, store.StatusBacklog),
		taskRow(102, store.StatusBacklog), taskRow(103, store.StatusBacklog)}, rels); err != nil {
		t.Fatal(err)
	}
	return owner, web, dbURL
}

// setStatus puts Vikunja task id in status, as Gordon's decisions do.
func setStatus(t *testing.T, dbURL string, id int64, status store.TaskStatus) {
	t.Helper()
	storetest.Exec(t, dbURL, `UPDATE tasks SET status = $2 WHERE vikunja_id = $1`, id, string(status))
}

// snoozeOf reads Vikunja task id's snooze and open blockers.
func snoozeOf(t *testing.T, s *store.Store, id int64) (store.Snooze, int) {
	t.Helper()
	v, err := s.TaskView(ctx, gordonID(t, s, id))
	if err != nil {
		t.Fatal(err)
	}
	return v.Snooze, v.OpenBlockers
}

// inbox is the Vikunja ids of the tasks the inbox lists, ordered.
func inbox(t *testing.T, s *store.Store) []int64 {
	t.Helper()
	views, _, err := s.Tasks(ctx, store.TaskQuery{
		Statuses: []store.TaskStatus{store.StatusWaitingOnYou, store.StatusReview}, Limit: 10, Actionable: true})
	if err != nil {
		t.Fatal(err)
	}
	var out []int64
	for _, v := range views {
		out = append(out, v.Row.VikunjaID)
	}
	slices.Sort(out)
	return out
}

func snooze(t *testing.T, s *store.Store, id int64, sn store.Snooze) store.Snooze {
	t.Helper()
	got, err := s.SnoozeTask(ctx, gordonID(t, s, id), sn)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestSnoozeTaskPersistsAndReplaces(t *testing.T) {
	_, web, _ := snoozeStore(t)
	end := farFuture
	if got := snooze(t, web, 104, store.Snooze{Until: &end}); got.Until == nil || !got.Until.Equal(farFuture) || got.ForBlockers {
		t.Fatalf("timed snooze = %+v, want until %v", got, farFuture)
	}
	if sn, blockers := snoozeOf(t, web, 104); sn.Until == nil || !sn.Until.Equal(farFuture) || sn.ForBlockers || blockers != 0 {
		t.Fatalf("read = %+v, %d blockers, want until %v and none", sn, blockers, farFuture)
	}
	if got := snooze(t, web, 101, store.Snooze{ForBlockers: true}); got.Until != nil || !got.ForBlockers {
		t.Fatalf("snooze until unblocked = %+v", got)
	}
	if sn, blockers := snoozeOf(t, web, 101); sn.Until != nil || !sn.ForBlockers || blockers != 1 {
		t.Fatalf("read = %+v, %d blockers, want until unblocked and 1", sn, blockers)
	}
	if got := snooze(t, web, 104, store.Snooze{}); got != (store.Snooze{}) {
		t.Fatalf("unsnooze = %+v, want none", got)
	}
	if sn, _ := snoozeOf(t, web, 104); sn != (store.Snooze{}) {
		t.Fatalf("read after unsnooze = %+v, want none", sn)
	}
}

func TestSnoozeTaskRefusals(t *testing.T) {
	_, web, dbURL := snoozeStore(t)
	past, future := farPast, farFuture
	setStatus(t, dbURL, 105, store.StatusDone)
	setStatus(t, dbURL, 106, store.StatusWontDo)
	for _, c := range []struct {
		name string
		id   int64
		sn   store.Snooze
		want error
	}{
		{"past end", 104, store.Snooze{Until: &past}, store.ErrSnoozePast},
		{"no blocker", 104, store.Snooze{ForBlockers: true}, store.ErrNoOpenBlocker},
		{"done", 105, store.Snooze{Until: &future}, store.ErrTaskClosed},
		{"won't do", 106, store.Snooze{ForBlockers: true}, store.ErrTaskClosed},
	} {
		if _, err := web.SnoozeTask(ctx, gordonID(t, web, c.id), c.sn); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
		if sn, _ := snoozeOf(t, web, c.id); sn != (store.Snooze{}) {
			t.Errorf("%s: stored %+v after a refusal", c.name, sn)
		}
	}
	if _, err := web.SnoozeTask(ctx, 999999, store.Snooze{Until: &future}); !errors.Is(err, store.ErrNoTask) {
		t.Errorf("unknown task: err = %v, want ErrNoTask", err)
	}
	// Ending a closed task's snooze is taken.
	storetest.Exec(t, dbURL, `UPDATE tasks SET snoozed_until = $2 WHERE vikunja_id = $1`, int64(105), farFuture)
	if got := snooze(t, web, 105, store.Snooze{}); got != (store.Snooze{}) {
		t.Errorf("unsnooze of a done task = %+v", got)
	}
}

func TestSnoozeTaskUntilUnblockedRefusedOnceBlockerSettled(t *testing.T) {
	_, web, dbURL := snoozeStore(t)
	setStatus(t, dbURL, 102, store.StatusWontDo)
	if _, err := web.SnoozeTask(ctx, gordonID(t, web, 101), store.Snooze{ForBlockers: true}); !errors.Is(err, store.ErrNoOpenBlocker) {
		t.Fatalf("err = %v, want ErrNoOpenBlocker: a won't-do blocker is settled", err)
	}
}

func TestInboxLeavesOutSnoozedAndBlockedTasks(t *testing.T) {
	_, web, dbURL := snoozeStore(t)
	for _, id := range []int64{101, 104, 105} {
		setStatus(t, dbURL, id, store.StatusWaitingOnYou)
	}
	setStatus(t, dbURL, 103, store.StatusReview)
	setStatus(t, dbURL, 106, store.StatusReview)
	// 101 waits on the owner, blocked by the open 102: left out. 103 is
	// in review: its blocker does not hold it back.
	if got := inbox(t, web); !slices.Equal(got, []int64{103, 104, 105, 106}) {
		t.Fatalf("inbox = %v, want 103 to 106", got)
	}
	end := farFuture
	snooze(t, web, 104, store.Snooze{Until: &end})
	snooze(t, web, 103, store.Snooze{ForBlockers: true})
	// An expired timed snooze is over: 106 is listed again.
	storetest.Exec(t, dbURL, `UPDATE tasks SET snoozed_until = $2 WHERE vikunja_id = $1`, int64(106), farPast)
	if got := inbox(t, web); !slices.Equal(got, []int64{105, 106}) {
		t.Fatalf("inbox = %v, want 105 and 106", got)
	}
	if sn, _ := snoozeOf(t, web, 106); sn.Until != nil {
		t.Errorf("expired snooze read as %v, want nil", sn.Until)
	}
	// The board's read (no Actionable) still lists every one.
	views, _, err := web.Tasks(ctx, store.TaskQuery{
		Statuses: []store.TaskStatus{store.StatusWaitingOnYou, store.StatusReview}, Limit: 10})
	if err != nil || len(views) != 5 {
		t.Fatalf("board read = %d tasks (%v), want 5", len(views), err)
	}
}

func TestInboxReadyToMergeLeavesOutSnoozedTasksOnly(t *testing.T) {
	_, web, dbURL := snoozeStore(t)
	for _, id := range []int64{103, 104} {
		setStatus(t, dbURL, id, store.StatusReadyToMerge)
	}
	end := farFuture
	snooze(t, web, 104, store.Snooze{Until: &end})
	// 104 is snoozed; 103's open blocker 102 holds back only a task
	// waiting on the owner.
	views, _, err := web.Tasks(ctx, store.TaskQuery{
		Statuses: []store.TaskStatus{store.StatusReadyToMerge}, Limit: 10, Actionable: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].Row.VikunjaID != 103 {
		t.Fatalf("ready to merge inbox = %+v, want only 103", views)
	}
}

func TestFinalBlockerSettledMakesTasksActionable(t *testing.T) {
	owner, web, dbURL := snoozeStore(t)
	// 104 also blocks 101: 102 settling is not 101's final blocker.
	if _, err := owner.SyncTasks(ctx, []store.TaskRow{taskRow(101, store.StatusBacklog)}, []store.TaskRelation{
		{Task: 101, Kind: store.RelationBlockedBy, Other: 102}, {Task: 101, Kind: store.RelationBlockedBy, Other: 104}}); err != nil {
		t.Fatal(err)
	}
	setStatus(t, dbURL, 101, store.StatusWaitingOnYou)
	setStatus(t, dbURL, 103, store.StatusReview)
	snooze(t, web, 101, store.Snooze{ForBlockers: true})
	snooze(t, web, 103, store.Snooze{ForBlockers: true})

	if _, err := owner.CloseTasks(ctx, []int64{102}, store.StatusDone); err != nil {
		t.Fatal(err)
	}
	if sn, blockers := snoozeOf(t, web, 101); !sn.ForBlockers || blockers != 1 {
		t.Errorf("101 = %+v with %d open blockers, want still snoozed behind 104", sn, blockers)
	}
	if sn, blockers := snoozeOf(t, web, 103); sn.ForBlockers || blockers != 0 {
		t.Errorf("103 = %+v with %d open blockers, want unsnoozed: its final blocker is done", sn, blockers)
	}
	if got := inbox(t, web); !slices.Equal(got, []int64{103}) {
		t.Fatalf("inbox = %v, want 103", got)
	}
	setStatus(t, dbURL, 104, store.StatusWontDo)
	if sn, _ := snoozeOf(t, web, 101); sn.ForBlockers {
		t.Errorf("101 still snoozed after its final blocker is won't do")
	}
	if got := inbox(t, web); !slices.Equal(got, []int64{101, 103}) {
		t.Fatalf("inbox = %v, want 101 and 103", got)
	}
}

func TestBlockerRelationRemovedEndsSnoozeUntilUnblocked(t *testing.T) {
	owner, web, dbURL := snoozeStore(t)
	setStatus(t, dbURL, 101, store.StatusWaitingOnYou)
	snooze(t, web, 101, store.Snooze{ForBlockers: true})
	if _, err := owner.SyncTasks(ctx, []store.TaskRow{taskRow(101, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	if sn, blockers := snoozeOf(t, web, 101); sn.ForBlockers || blockers != 0 {
		t.Errorf("101 = %+v with %d open blockers, want unsnoozed once nothing blocks it", sn, blockers)
	}
	if got := inbox(t, web); !slices.Equal(got, []int64{101}) {
		t.Fatalf("inbox = %v, want 101", got)
	}
}

func TestActivityEndsTimedSnooze(t *testing.T) {
	owner, web, dbURL := snoozeStore(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Web: ""}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ws.Close)
	for i, kind := range []store.TranscriptKind{store.KindOwnerMessage, store.KindRunEvent, store.KindPREvent,
		store.KindReviewVerdict} {
		end := farFuture
		snooze(t, web, 104, store.Snooze{Until: &end})
		// A notice is no activity of the owner's, a run's or a pull
		// request's: the snooze holds.
		recordEntry(t, ws, store.TranscriptEntry{TaskID: 104, Key: "notice-" + string(kind), Source: store.SourceGordon,
			Kind: store.KindNotice})
		if sn, _ := snoozeOf(t, web, 104); sn.Until == nil {
			t.Fatalf("a notice ended the snooze")
		}
		recordEntry(t, ws, store.TranscriptEntry{TaskID: 104, Key: "activity-" + string(kind), Source: store.SourceGordon,
			Kind: kind})
		if sn, _ := snoozeOf(t, web, 104); sn.Until != nil {
			t.Errorf("%d %s: snooze until %v, want ended", i, kind, sn.Until)
		}
	}
}

func TestActivityKeepsSnoozeUntilUnblocked(t *testing.T) {
	_, web, dbURL := snoozeStore(t)
	snooze(t, web, 101, store.Snooze{ForBlockers: true})
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, source, kind) VALUES (101, 'vikunja', 'owner_message')`)
	if sn, _ := snoozeOf(t, web, 101); !sn.ForBlockers {
		t.Errorf("an owner message ended the snooze until unblocked")
	}
}

func recordEntry(t *testing.T, s *store.Store, e store.TranscriptEntry) {
	t.Helper()
	if err := s.RecordKeyedEntry(ctx, e); err != nil {
		t.Fatal(err)
	}
}

func TestGrantWebSnoozeRightsAreExact(t *testing.T) {
	_, _, dbURL, name := webRole(t)
	conn := roleConn(t, dbURL, name)
	for _, q := range []string{
		"UPDATE tasks SET status = 'done'",
		"UPDATE tasks SET title = 'x'",
		"UPDATE tasks SET updated_at = now()",
		"DELETE FROM tasks",
	} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("web %s = %v, want permission denied", q, err)
		}
	}
}
