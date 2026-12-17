package graph_test

import (
	"errors"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// snoozeNow is the clock of the snooze tests: the resolver's and the
// fake database's.
var snoozeNow = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

// snoozeStore holds task 1 waiting on the owner and blocked by one open
// task, task 2 in review, task 3 done.
func snoozeStore() *graphtest.Store {
	blocked := view(1, store.StatusWaitingOnYou, 0)
	blocked.OpenBlockers = 1
	return &graphtest.Store{Now: snoozeNow,
		Views: []store.TaskView{blocked, view(2, store.StatusReview, 1), view(3, store.StatusDone, 2)}}
}

func snoozeResolver(s graph.Store) *graph.Resolver {
	return &graph.Resolver{Store: s, Routing: testRouting(), Owner: "eric", Now: func() time.Time { return snoozeNow }}
}

const snoozeFields = `{ id snoozedUntil snoozedUntilUnblocked openBlockers }`

func TestSnoozeTaskForDaysEndsThatManyDaysFromNow(t *testing.T) {
	s := snoozeStore()
	wantData(t, runResolver(t, snoozeResolver(s), `mutation { snoozeTask(id: "2", days: 5) `+snoozeFields+` }`),
		`{"snoozeTask":{"id":"2","snoozedUntil":"2026-12-15T12:00:00Z","snoozedUntilUnblocked":false,"openBlockers":0}}`)
}

func TestSnoozeTaskDaysBounds(t *testing.T) {
	for _, c := range []struct {
		days, want string
	}{
		{"1", "2026-12-11T12:00:00Z"},
		{"365", "2027-12-10T12:00:00Z"},
	} {
		wantData(t, runResolver(t, snoozeResolver(snoozeStore()), `mutation { snoozeTask(id: "2", days: `+c.days+`) { snoozedUntil } }`),
			`{"snoozeTask":{"snoozedUntil":"`+c.want+`"}}`)
	}
}

func TestSnoozeTaskUntilADate(t *testing.T) {
	s := snoozeStore()
	wantData(t, runResolver(t, snoozeResolver(s),
		`mutation { snoozeTask(id: "2", until: "2027-01-04T08:00:00Z") `+snoozeFields+` }`),
		`{"snoozeTask":{"id":"2","snoozedUntil":"2027-01-04T08:00:00Z","snoozedUntilUnblocked":false,"openBlockers":0}}`)
}

func TestSnoozeTaskUntilUnblocked(t *testing.T) {
	s := snoozeStore()
	wantData(t, runResolver(t, snoozeResolver(s), `mutation { snoozeTask(id: "1", untilUnblocked: true) `+snoozeFields+` }`),
		`{"snoozeTask":{"id":"1","snoozedUntil":null,"snoozedUntilUnblocked":true,"openBlockers":1}}`)
}

func TestUnsnoozeTaskEndsTheSnooze(t *testing.T) {
	s := snoozeStore()
	end := snoozeNow.Add(time.Hour)
	s.Views[1].Snooze = store.Snooze{Until: &end}
	wantData(t, runResolver(t, snoozeResolver(s), `mutation { unsnoozeTask(id: "2") `+snoozeFields+` }`),
		`{"unsnoozeTask":{"id":"2","snoozedUntil":null,"snoozedUntilUnblocked":false,"openBlockers":0}}`)
}

func TestSnoozeTaskRefusals(t *testing.T) {
	for _, c := range []struct {
		name, args, msg string
		stored          bool
	}{
		{"none", `id: "2"`, graph.ErrSnoozeChoice.Error(), false},
		{"two", `id: "2", days: 5, untilUnblocked: true`, graph.ErrSnoozeChoice.Error(), false},
		{"unblocked false alone", `id: "2", untilUnblocked: false`, graph.ErrSnoozeChoice.Error(), false},
		{"zero days", `id: "2", days: 0`, graph.ErrSnoozeDays.Error(), false},
		{"too many days", `id: "2", days: 366`, graph.ErrSnoozeDays.Error(), false},
		{"past date", `id: "2", until: "2026-12-10T12:00:00Z"`, store.ErrSnoozePast.Error(), true},
		{"no blocker", `id: "2", untilUnblocked: true`, store.ErrNoOpenBlocker.Error(), true},
		{"closed", `id: "3", days: 1`, store.ErrTaskClosed.Error(), true},
		{"no task", `id: "9", days: 1`, graph.ErrNoTask.Error(), true},
	} {
		s := snoozeStore()
		wantError(t, runResolver(t, snoozeResolver(s), `mutation { snoozeTask(`+c.args+`) { id } }`), c.msg, `null`)
		if got := s.Reads["SnoozeTask"] > 0; got != c.stored {
			t.Errorf("%s: store asked = %v, want %v", c.name, got, c.stored)
		}
		for _, v := range s.Views {
			if v.Snooze != (store.Snooze{}) {
				t.Errorf("%s: task %d snoozed %+v", c.name, v.ID, v.Snooze)
			}
		}
	}
}

func TestSnoozeFailureIsAnError(t *testing.T) {
	s := snoozeStore()
	s.Fail = map[string]error{"SnoozeTask": errors.New("connection refused")}
	wantError(t, runResolver(t, snoozeResolver(s), `mutation { snoozeTask(id: "2", days: 5) { id } }`),
		"connection refused", `null`)
}

func TestInboxLeavesOutSnoozedAndBlockedTasks(t *testing.T) {
	s := snoozeStore()
	later, earlier := snoozeNow.Add(time.Hour), snoozeNow.Add(-time.Hour)
	waiting, review, over, unblocked := view(4, store.StatusWaitingOnYou, 3), view(5, store.StatusReview, 4),
		view(6, store.StatusReview, 5), view(7, store.StatusReview, 6)
	waiting.Snooze.Until, over.Snooze.Until = &later, &earlier
	unblocked.Snooze.ForBlockers, unblocked.OpenBlockers = true, 1
	review.OpenBlockers = 1
	s.Views = append(s.Views, waiting, review, over, unblocked)
	// 1 waits on the owner behind an open blocker, 4 is snoozed for an
	// hour, 7 until unblocked; 5 is in review (its blocker holds nothing
	// back), 6's snooze is over.
	wantData(t, run(t, s, `{ inbox { waitingOnYou { id } review { id } } }`),
		`{"inbox":{"waitingOnYou":[],"review":[{"id":"6"},{"id":"5"},{"id":"2"}]}}`)
	if s.Reads["Tasks"] != 2 {
		t.Errorf("Tasks read %d times, want 2 (the status sections, the tasks awaiting approval)", s.Reads["Tasks"])
	}
}

func TestInboxReadyToMergeLeavesOutSnoozedTasksOnly(t *testing.T) {
	s := snoozeStore()
	later := snoozeNow.Add(time.Hour)
	snoozed, blocked := view(4, store.StatusReadyToMerge, 3), view(5, store.StatusReadyToMerge, 4)
	snoozed.Snooze.Until = &later
	blocked.OpenBlockers = 1
	s.Views = append(s.Views, snoozed, blocked)
	// 4 is snoozed for an hour; 5's open blocker holds back only a task
	// waiting on the owner.
	wantData(t, run(t, s, `{ inbox { readyToMerge { id } } }`), `{"inbox":{"readyToMerge":[{"id":"5"}]}}`)
}
