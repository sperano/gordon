package store_test

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const (
	// otherParent is a second parent with its own pending wake.
	otherParent = 41
	// backstopLimit is a backstop pass's limit above every wake a test
	// records.
	backstopLimit = 10
)

// wakeStates are the states of the parent's wakes, in id order.
func wakeStates(t *testing.T, dbURL string, parent int64) []string {
	t.Helper()
	var out []string
	storetest.QueryRow(t, dbURL, `SELECT coalesce(array_agg(state ORDER BY id), '{}') FROM subtask_wakes
		WHERE parent = $1`, []any{parent}, &out)
	return out
}

// TestClosedParentCancelsItsWake: a parent closed or put back in the
// backlog cancels its pending wake: the wake never fires (no wake
// command, no run) when its members settle afterwards, and the
// backstop tries it no more. A parent moving between open statuses
// keeps it.
func TestClosedParentCancelsItsWake(t *testing.T) {
	for _, status := range []store.TaskStatus{store.StatusDone, store.StatusWontDo, store.StatusBacklog} {
		t.Run(string(status), func(t *testing.T) {
			s, dbURL := storetest.Open(t)
			seedSchedTask(t, dbURL, subtaskParent, route.StatusRunning, 0)
			complete(t, s, "k1", proposals("k1", subtaskParent, true, approved))
			sub := link(t, s, dbURL, "k1", 0, route.StatusRunning)
			storetest.Exec(t, dbURL, `UPDATE tasks SET status = 'waiting_on_you' WHERE task_key = $1`, subtaskParent)
			if got := wakeStates(t, dbURL, subtaskParent); !slices.Equal(got, []string{"pending"}) {
				t.Fatalf("wakes %v after an open status, want it pending", got)
			}
			storetest.Exec(t, dbURL, `UPDATE tasks SET status = $2 WHERE task_key = $1`, subtaskParent, string(status))
			if got := wakeStates(t, dbURL, subtaskParent); !slices.Equal(got, []string{"cancelled"}) {
				t.Fatalf("wakes %v, want it cancelled", got)
			}
			if _, err := s.CloseSeeded(ctx, []int64{sub}, store.StatusDone); err != nil {
				t.Fatal(err)
			}
			if n, err := s.FirePendingWakes(ctx, backstopLimit); err != nil || n != 0 {
				t.Fatalf("backstop fired %d, %v; want none", n, err)
			}
			if ids := wakeCommands(t, dbURL); len(ids) != 0 {
				t.Errorf("wake commands %v for a cancelled wake", ids)
			}
		})
	}
}

// TestGrantWorkerCancelsAndTriesWakes: under its grants the worker's
// backstop marks its tries, and its close of a parent cancels the
// parent's wake (the trigger runs as the worker).
func TestGrantWorkerCancelsAndTriesWakes(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	seedSchedTask(t, dbURL, subtaskParent, route.StatusRunning, 0)
	completeAs(t, owner, ws, "k1", proposals("k1", subtaskParent, true, proposed))
	if _, err := ws.FirePendingWakes(ctx, backstopLimit); err != nil {
		t.Fatalf("worker backstop: %v", err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM subtask_wakes WHERE tried_at IS NOT NULL`); got != 1 {
		t.Errorf("%d wakes marked tried, want 1", got)
	}
	if _, err := ws.CloseSeeded(ctx, []int64{subtaskParent}, store.StatusWontDo); err != nil {
		t.Fatalf("worker close: %v", err)
	}
	if got := wakeStates(t, dbURL, subtaskParent); !slices.Equal(got, []string{"cancelled"}) {
		t.Errorf("wakes %v, want it cancelled", got)
	}
}

// TestBackstopTriesTheLeastRecentlyTried: pending wakes that stay
// pending past the pass's limit do not starve the others: each pass
// tries the least recently tried first, and marks its tries.
func TestBackstopTriesTheLeastRecentlyTried(t *testing.T) {
	s, dbURL := storetest.Open(t)
	complete(t, s, "k1", proposals("k1", subtaskParent, true, proposed))
	complete(t, s, "k2", proposals("k2", otherParent, true, proposed))
	const onePerPass = 1
	var tried []int64
	for range 3 {
		if n, err := s.FirePendingWakes(ctx, onePerPass); err != nil || n != 0 {
			t.Fatalf("backstop fired %d, %v; want none (both wait for the go)", n, err)
		}
		var parent int64
		storetest.QueryRow(t, dbURL, `SELECT parent FROM subtask_wakes WHERE state = 'pending'
			ORDER BY tried_at DESC NULLS LAST LIMIT 1`, nil, &parent)
		tried = append(tried, parent)
	}
	if want := []int64{subtaskParent, otherParent, subtaskParent}; !slices.Equal(tried, want) {
		t.Errorf("tried %v, want %v: each pass the least recently tried", tried, want)
	}
}

// TestClosedParentCancelsItsWakeWithoutWakeGrants: a role that may
// update tasks but holds no grant on subtask_wakes (an old worker pod
// before the grants are applied) closes a parent, and its wake is still
// cancelled.
func TestClosedParentCancelsItsWakeWithoutWakeGrants(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, subtaskParent, route.StatusRunning, 0)
	complete(t, s, "k1", proposals("k1", subtaskParent, true, approved))
	link(t, s, dbURL, "k1", 0, route.StatusRunning)
	old := role(t, dbURL)
	if err := s.Grant(ctx, store.Roles{Worker: old}); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, "REVOKE ALL ON subtask_wakes FROM "+old)
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, old, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `UPDATE tasks SET status = 'done' WHERE task_key = $1`, subtaskParent); err != nil {
		t.Fatalf("closing the parent without wake grants: %v", err)
	}
	if got := wakeStates(t, dbURL, subtaskParent); !slices.Equal(got, []string{"cancelled"}) {
		t.Fatalf("wakes %v, want it cancelled", got)
	}
}
