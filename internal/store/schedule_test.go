package store_test

import (
	"maps"
	"slices"
	"sync"
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// schedProject is the project the scheduler tests' tasks are in.
const schedProject = "sillage"

// seedSchedTask stores a task row of schedProject in status, with its
// parent when parent is not 0.
func seedSchedTask(t *testing.T, dbURL string, id int64, status string, parent int64) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO tasks (vikunja_id, project, title, status, mode)
		VALUES ($1, $2, 'T', $3, 'do')`, id, schedProject, status)
	if parent != 0 {
		storetest.Exec(t, dbURL, `INSERT INTO task_relations (task_id, kind, other_id)
			SELECT c.id, 'parent', p.id FROM tasks c, tasks p WHERE c.vikunja_id = $1 AND p.vikunja_id = $2`, id, parent)
	}
}

// setSlots gives schedProject n concurrency slots.
func setSlots(t *testing.T, dbURL string, n int) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO project_settings (project, default_agent, default_mode, concurrency_slots)
		VALUES ($1, 'claude-opus', 'do', $2)`, schedProject, n)
}

// seedActiveRun stores a run of task in project that is not finished.
func seedActiveRun(t *testing.T, dbURL, name, project string, task int64) {
	t.Helper()
	var inbox int64
	storetest.QueryRow(t, dbURL, `INSERT INTO inbox (source, delivery_key, kind, scope, headers, body)
		VALUES ('vikunja', $1, 'task.updated', '', '{}', '{}') RETURNING id`, []any{"seed/" + name}, &inbox)
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, project, inbox_id, identity, profile, state)
		VALUES ($1, 'vikunja-implement', $2, $3, jsonb_build_object('task_id', $4::bigint), '{}', 'active')`,
		name, project, inbox, task)
}

// chainDecision is parent's decision starting subs in their order.
func chainDecision(key string, parent int64, parallel bool, subs ...int64) route.Decision {
	fd := route.FamilyDecision{Family: run.VikunjaChain, Outcome: route.Act,
		Schedule: &route.Schedule{Parent: parent, ProjectID: 136, Project: schedProject, Parallel: parallel}}
	for _, id := range subs {
		fd.Starts = append(fd.Starts, route.Start{TaskID: id, Agent: "claude-opus", Chain: parent})
		fd.Schedule.Nodes = append(fd.Schedule.Nodes, route.ScheduleNode{TaskID: id, State: route.NodeStarting})
	}
	return route.Decision{Outcome: route.Act, DeliveryKey: key, Families: []route.FamilyDecision{fd}}
}

// queuedStarts are the tasks of the start commands queued, by task.
func queuedStarts(t *testing.T, dbURL string) []int64 {
	t.Helper()
	var ids []int64
	storetest.QueryRow(t, dbURL, `SELECT coalesce(array_agg((convert_from(body, 'UTF8')::jsonb->>'task')::bigint
		ORDER BY 1), '{}') FROM inbox WHERE source = 'command'`, nil, &ids)
	slices.Sort(ids)
	return ids
}

func nodeStates(s *route.Schedule) map[int64]route.NodeState {
	out := map[int64]route.NodeState{}
	for _, n := range s.Nodes {
		out[n.TaskID] = n.State
	}
	return out
}

// TestParallelStartsTakeOnlyFreeSlots pins slot admission: with three
// slots and one taken by a run of the project, a parallel chain starts
// its first two subtasks, the third waits for a slot, and the decision
// is recorded as admitted.
func TestParallelStartsTakeOnlyFreeSlots(t *testing.T) {
	s, dbURL := storetest.Open(t)
	setSlots(t, dbURL, 3)
	seedSchedTask(t, dbURL, 40, "running", 0)
	seedActiveRun(t, dbURL, "other", schedProject, 30)
	seedActiveRun(t, dbURL, "elsewhere", "gordon", 31)
	accept(t, s, "k1")
	got, err := s.Complete(ctx, claimOne(t, s, "w").Lease, chainDecision("k1", 40, true, 42, 41, 43))
	if err != nil {
		t.Fatal(err)
	}
	if q := queuedStarts(t, dbURL); !slices.Equal(q, []int64{41, 42}) {
		t.Fatalf("queued %v, want 42 and 41", q)
	}
	fd := got.Families[0]
	want := map[int64]route.NodeState{42: route.NodeStarting, 41: route.NodeStarting, 43: route.NodeWaitingSlot}
	if st := nodeStates(fd.Schedule); !maps.Equal(st, want) || len(fd.Starts) != 2 {
		t.Fatalf("nodes %v, starts %+v, want %v", st, fd.Starts, want)
	}
	var recorded string
	storetest.QueryRow(t, dbURL, `SELECT decision->'families'->0->'schedule'->'nodes'->2->>'state' FROM decisions`, nil, &recorded)
	if recorded != string(route.NodeWaitingSlot) {
		t.Errorf("recorded node state %q, want the admitted waiting_slot", recorded)
	}
	use, err := s.SlotUse(ctx, schedProject)
	if err != nil || use != (store.SlotUse{Slots: 3, Used: 3}) || use.Free() != 0 {
		t.Errorf("SlotUse = %+v, %v, want 3 of 3: the run and both pending starts", use, err)
	}
}

// TestSequentialStartsIgnoreSlots pins the default: a sequential chain
// starts its subtask whatever the slots (its variant limits it).
func TestSequentialStartsIgnoreSlots(t *testing.T) {
	s, dbURL := storetest.Open(t)
	setSlots(t, dbURL, 1)
	seedActiveRun(t, dbURL, "other", schedProject, 30)
	accept(t, s, "k1")
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, chainDecision("k1", 40, false, 41)); err != nil {
		t.Fatal(err)
	}
	if q := queuedStarts(t, dbURL); !slices.Equal(q, []int64{41}) {
		t.Fatalf("queued %v, want 41", q)
	}
}

// TestStartIsNotRepeated pins at most one start per subtask: a second
// decision (another parent's, or the same parent's next one) does not
// start a subtask whose start is still pending or whose run is not
// finished; it records the subtask in flight.
func TestStartIsNotRepeated(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedActiveRun(t, dbURL, "running-41", schedProject, 41)
	accept(t, s, "k1")
	accept(t, s, "k2")
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, chainDecision("k1", 40, true, 41, 42)); err != nil {
		t.Fatal(err)
	}
	got, err := s.Complete(ctx, claimOne(t, s, "w").Lease, chainDecision("k2", 40, false, 42))
	if err != nil {
		t.Fatal(err)
	}
	if q := queuedStarts(t, dbURL); !slices.Equal(q, []int64{42}) {
		t.Fatalf("queued %v, want 42 once", q)
	}
	fd := got.Families[0]
	if len(fd.Starts) != 0 || fd.Schedule.Nodes[0].State != route.NodeInFlight || fd.Reason != route.ReasonChainWaiting {
		t.Errorf("second decision %+v, want no start, 42 in flight", fd)
	}
}

// TestConcurrentDecisionsShareOneSlot pins the slot count under
// concurrency: two parents deciding at once for the project's last free
// slot start one subtask between them.
func TestConcurrentDecisionsShareOneSlot(t *testing.T) {
	s, dbURL := storetest.Open(t)
	setSlots(t, dbURL, 1)
	seedSchedTask(t, dbURL, 40, "running", 0)
	seedSchedTask(t, dbURL, 50, "running", 0)
	accept(t, s, "k1")
	accept(t, s, "k2")
	items, err := s.Claim(ctx, "w", 2, testTTL)
	if err != nil || len(items) != 2 {
		t.Fatalf("Claim = %d items, %v", len(items), err)
	}
	decs := []route.Decision{chainDecision("k1", 40, true, 41), chainDecision("k2", 50, true, 51)}
	var wg sync.WaitGroup
	errs := make([]error, len(items))
	for i := range items {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.Complete(ctx, items[i].Lease, decs[i])
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if q := queuedStarts(t, dbURL); len(q) != 1 {
		t.Fatalf("queued %v, want one start for the one slot", q)
	}
}

// TestWaitingParents lists the parents under way of the project with a
// subtask not started, by id, once each.
func TestWaitingParents(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, 50, "running", 0)
	seedSchedTask(t, dbURL, 40, "queued", 0)
	seedSchedTask(t, dbURL, 60, "running", 0)
	seedSchedTask(t, dbURL, 70, "backlog", 0)
	for _, c := range [][3]int64{{51, 50}, {52, 50}, {41, 40}, {61, 60}, {71, 70}} {
		status := "backlog"
		if c[0] == 61 {
			status = "running"
		}
		seedSchedTask(t, dbURL, c[0], status, c[1])
	}
	got, err := s.WaitingParents(ctx, schedProject, 10)
	if err != nil || !slices.Equal(got, []int64{40, 50}) {
		t.Fatalf("WaitingParents = %v, %v, want [40 50]", got, err)
	}
}

// TestRunSlotUseAsTheWebRole pins the web role's read of a project's
// slots: its concurrency slots and its runs not finished, through its
// own grants.
func TestRunSlotUseAsTheWebRole(t *testing.T) {
	_, web, dbURL := webStore(t)
	setSlots(t, dbURL, 2)
	seedActiveRun(t, dbURL, "one", schedProject, 41)
	seedActiveRun(t, dbURL, "elsewhere", "gordon", 42)
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, project, inbox_id, identity, profile, state)
		SELECT 'done', 'vikunja-implement', $1, inbox_id, identity, '{}', 'finished' FROM runs WHERE name = 'one'`,
		schedProject)
	if u, err := web.RunSlotUse(ctx, schedProject); err != nil || u != (store.SlotUse{Slots: 2, Used: 1}) {
		t.Fatalf("RunSlotUse = %+v, %v, want 1 of 2", u, err)
	}
	if u, err := web.RunSlotUse(ctx, "unset"); err != nil || u != (store.SlotUse{}) {
		t.Fatalf("RunSlotUse without settings = %+v, %v, want unbounded and unused", u, err)
	}
}

// subtasksDecision is parent's agent subtask scheduler starting subs,
// with the change of the waiting parent to running its starts make.
func subtasksDecision(key string, parent int64, parallel bool, subs ...int64) route.Decision {
	dec := chainDecision(key, parent, parallel, subs...)
	dec.Families[0].Family = run.VikunjaSubtasks
	dec.StatusChange = &route.StatusChange{TaskID: parent, Status: route.StatusRunning,
		From: []string{route.StatusBacklog, route.StatusQueued, route.StatusWaitingOnYou}}
	return dec
}

// schedTaskStatus is the row status of task id.
func schedTaskStatus(t *testing.T, dbURL string, id int64) string {
	t.Helper()
	var status string
	storetest.QueryRow(t, dbURL, `SELECT status FROM tasks WHERE vikunja_id = $1`, []any{id}, &status)
	return status
}

// TestSubtaskStartsMakeTheParentRunning pins the parent's status when
// the scheduler admits the starts of its agent subtasks: running once
// one starts, or while one is in flight and the others wait their turn;
// left waiting on the owner when every start waits for a slot, unless
// the decision dispatches a run of its own.
func TestSubtaskStartsMakeTheParentRunning(t *testing.T) {
	for _, c := range []struct {
		name     string
		slots    int
		parallel bool
		busy     int64
		dispatch bool
		want     string
	}{
		{name: "started", slots: 2, parallel: true, want: "running"},
		{name: "waiting for a slot", slots: 1, parallel: true, want: "waiting_on_you"},
		{name: "waiting for a slot, own run dispatched", slots: 1, parallel: true, dispatch: true, want: "running"},
		{name: "waiting its turn", busy: 42, want: "running"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, dbURL := storetest.Open(t)
			setSlots(t, dbURL, c.slots)
			seedSchedTask(t, dbURL, 40, "waiting_on_you", 0)
			seedActiveRun(t, dbURL, "other", schedProject, 30)
			dec := subtasksDecision("k1", 40, c.parallel, 41)
			if c.busy != 0 {
				seedActiveRun(t, dbURL, "busy", schedProject, c.busy)
				dec.Families[0].Schedule.Nodes = append(dec.Families[0].Schedule.Nodes,
					route.ScheduleNode{TaskID: c.busy, State: route.NodeInFlight})
			}
			if c.dispatch {
				dec.Families = append(dec.Families, route.FamilyDecision{Family: run.TaskImplement,
					Outcome: route.Dispatch})
			}
			accept(t, s, "k1")
			if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec); err != nil {
				t.Fatal(err)
			}
			if got := schedTaskStatus(t, dbURL, 40); got != c.want {
				t.Errorf("parent status %q, want %q", got, c.want)
			}
		})
	}
}
