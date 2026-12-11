package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// setResourcesTarget is the task the set-resources tests write.
const setResourcesTarget = "vikunja/task/12"

// setResourcesRow syncs task 12's row with cores and memory choices.
func setResourcesRow(t *testing.T, s *store.Store, cores, memory string) {
	t.Helper()
	row := taskRow(12, store.StatusBacklog)
	row.Cores, row.Memory = cores, memory
	syncRows(t, s, row)
}

// setResources runs SetResources of task 12 for key, failing the test
// on an error.
func setResources(t *testing.T, s *store.Store, key string, r route.Resources) bool {
	t.Helper()
	superseded, err := s.SetResources(ctx, setResourcesTarget, key, 12, r)
	if err != nil {
		t.Fatalf("SetResources(%s) = %v", key, err)
	}
	return superseded
}

// TestSetResources: the owner's choices are written to the row, a
// choice changed and one cleared (NULL, the labels' again), then set
// again; a task without a row has nothing written.
func TestSetResources(t *testing.T) {
	s, dbURL := storetest.Open(t)
	setResourcesRow(t, s, "cores-2", "8Gi")
	key := seedAction(t, dbURL, action.SetResources, setResourcesTarget, "c1", store.ActionRunning, "")
	if setResources(t, s, key, route.Resources{Cores: "cores-8"}) {
		t.Fatal("superseded, want written")
	}
	if got := resourcesOf(t, s, 12); got != (route.Resources{Cores: "cores-8"}) {
		t.Errorf("choices %+v, want cores-8 and none", got)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE vikunja_id = 12 AND memory IS NULL`); n != 1 {
		t.Errorf("%d rows with memory NULL, want 1", n)
	}
	setResources(t, s, key, route.Resources{Cores: "cores-8", Memory: "16Gi"})
	if got := resourcesOf(t, s, 12); got != (route.Resources{Cores: "cores-8", Memory: "16Gi"}) {
		t.Errorf("choices %+v, want cores-8 16Gi", got)
	}
	if setResources(t, s, "set-resources:vikunja/task/99:k", route.Resources{Cores: "cores-8"}) {
		t.Error("an action missing from the outbox is superseded, want not")
	}
	if _, err := s.SetResources(ctx, "vikunja/task/13", "k", 13, route.Resources{Cores: "cores-8"}); err != nil {
		t.Errorf("SetResources without a row = %v, want nothing written", err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE vikunja_id = 13`); n != 0 {
		t.Errorf("%d rows of task 13, want none", n)
	}
}

// TestSetResourcesSuperseded: a set-resources queued after this one that
// is pending, running, ambiguous or made supersedes it (no row write);
// one dead-lettered or cancelled does not, nor one of another task or
// another kind.
func TestSetResourcesSuperseded(t *testing.T) {
	for _, tc := range []struct {
		name, state, lastError string
		kind                   action.Kind
		target                 string
		want                   bool
	}{
		{"pending", store.ActionPending, "", action.SetResources, setResourcesTarget, true},
		{"running", store.ActionRunning, "", action.SetResources, setResourcesTarget, true},
		{"ambiguous", store.ActionAmbiguous, "", action.SetResources, setResourcesTarget, true},
		{"done", store.ActionDone, "", action.SetResources, setResourcesTarget, true},
		{"failed", store.ActionFailed, "boom", action.SetResources, setResourcesTarget, false},
		{"cancelled", store.ActionDone, "cancelled: run stopped", action.SetResources, setResourcesTarget, false},
		{"other task", store.ActionPending, "", action.SetResources, "vikunja/task/13", false},
		{"other kind", store.ActionPending, "", action.SetAgent, setResourcesTarget, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, dbURL := storetest.Open(t)
			setResourcesRow(t, s, "cores-2", "")
			key := seedAction(t, dbURL, action.SetResources, setResourcesTarget, "c1", store.ActionRunning, "")
			seedAction(t, dbURL, tc.kind, tc.target, "c2", tc.state, tc.lastError)
			if got := setResources(t, s, key, route.Resources{Memory: "16Gi"}); got != tc.want {
				t.Errorf("superseded %v, want %v", got, tc.want)
			}
			want := map[bool]route.Resources{true: {Cores: "cores-2"}, false: {Memory: "16Gi"}}[tc.want]
			if got := resourcesOf(t, s, 12); got != want {
				t.Errorf("choices %+v, want %+v", got, want)
			}
		})
	}
}

// TestResourcesOfAGordonOnlyTask: SetResources, TaskResources and
// LinkedTask find a Gordon-only task by its task key, its Gordon id,
// which no Vikunja id holds.
func TestResourcesOfAGordonOnlyTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id := newGordon(t, s, "task:12/resources")
	target := string(action.VikunjaTask(id))
	key := seedAction(t, dbURL, action.SetResources, target, "c1", store.ActionRunning, "")
	want := route.Resources{Cores: "cores-8", Memory: "16Gi"}
	if superseded, err := s.SetResources(ctx, target, key, id, want); err != nil || superseded {
		t.Fatalf("SetResources = %v, %v; want written", superseded, err)
	}
	if got, err := s.TaskResources(ctx, id); err != nil || got != want {
		t.Fatalf("TaskResources = %+v, %v; want %+v", got, err, want)
	}
	lt, err := s.LinkedTask(ctx, id, "gordon")
	if err != nil || lt.GordonID != id || lt.Project != "gordon" || lt.Resources != want {
		t.Fatalf("LinkedTask = %+v, %v; want Gordon id %d of gordon with %+v", lt, err, id, want)
	}
}
