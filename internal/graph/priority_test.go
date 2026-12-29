package graph_test

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// priorityStore holds task 1 normal, task 2 high, task 3 archived and
// normal.
func priorityStore() *graphtest.Store {
	normal := view(1, store.StatusBacklog, 0)
	normal.Priority = store.PriorityNormal
	high := view(2, store.StatusBacklog, 1)
	high.Priority = store.PriorityHigh
	archived := view(3, store.StatusDone, 2)
	archived.Archived, archived.Priority = true, store.PriorityNormal
	return &graphtest.Store{Views: []store.TaskView{normal, high, archived}}
}

// TestTaskPriorityRead: a task and its summaries read the stored
// priority as the enum, a view without one as NORMAL.
func TestTaskPriorityRead(t *testing.T) {
	s := priorityStore()
	s.Views[0].Priority = ""
	wantData(t, run(t, s, `{ a: task(id: 1) { priority } b: task(id: 2) { priority } }`),
		`{"a":{"priority":"NORMAL"},"b":{"priority":"HIGH"}}`)
}

// TestTaskPriorityUnknownIsAnError: a stored priority the schema lacks
// fails the read rather than showing a wrong one.
func TestTaskPriorityUnknownIsAnError(t *testing.T) {
	s := priorityStore()
	s.Views[0].Priority = "critical"
	wantError(t, run(t, s, `{ task(id: 1) { priority } }`), `task 1: unknown priority "critical"`, `{"task":null}`)
}

// TestSetPriority: every priority is stored as its lowercase value and
// answered as the enum.
func TestSetPriority(t *testing.T) {
	for _, c := range []struct {
		arg, want string
		stored    store.TaskPriority
	}{
		{"LOW", `"LOW"`, store.PriorityLow},
		{"NORMAL", `"NORMAL"`, store.PriorityNormal},
		{"HIGH", `"HIGH"`, store.PriorityHigh},
		{"URGENT", `"URGENT"`, store.PriorityUrgent},
	} {
		s := priorityStore()
		s.Views[0].Priority = store.PriorityLow
		if c.stored == store.PriorityLow {
			s.Views[0].Priority = store.PriorityHigh
		}
		wantData(t, run(t, s, `mutation { setPriority(id: 1, priority: `+c.arg+`) { id priority } }`),
			`{"setPriority":{"id":"1","priority":`+c.want+`}}`)
		if got := s.Views[0].Priority; got != c.stored {
			t.Errorf("%s: stored %q, want %q", c.arg, got, c.stored)
		}
	}
}

// TestSetPriorityNeverClears: a setPriority with a null or no priority
// is refused by the schema before the store, and the task keeps its
// priority.
func TestSetPriorityNeverClears(t *testing.T) {
	for args, want := range map[string]string{
		`id: 2, priority: null`: `Expected value of type "TaskPriority!", found null.`,
		`id: 2`:                 `Field "setPriority" argument "priority" of type "TaskPriority!" is required, but it was not provided.`,
	} {
		s := priorityStore()
		a := run(t, s, `mutation { setPriority(`+args+`) { priority } }`)
		if got := a.messages(); len(got) != 1 || got[0] != want {
			t.Errorf("%s: errors %q, want %q", args, got, want)
		}
		if s.Reads["SetTaskPriority"] > 0 || s.Views[1].Priority != store.PriorityHigh {
			t.Errorf("%s: store asked %d times, priority %q; want untouched high", args,
				s.Reads["SetTaskPriority"], s.Views[1].Priority)
		}
	}
}

// TestSetPriorityRefusals: a bad id, a missing task, an archived one and
// a priority the schema lacks are refused and change nothing.
func TestSetPriorityRefusals(t *testing.T) {
	for _, c := range []struct {
		name, args, msg string
		stored          bool
	}{
		{"bad id", `id: 0, priority: LOW`, graph.ErrBadID.Error(), false},
		{"no task", `id: 9, priority: LOW`, graph.ErrNoTask.Error(), true},
		{"archived", `id: 3, priority: LOW`, graph.ErrDescriptionArchived.Error(), true},
	} {
		s := priorityStore()
		wantError(t, run(t, s, `mutation { setPriority(`+c.args+`) { id } }`), c.msg, `null`)
		if got := s.Reads["SetTaskPriority"] > 0; got != c.stored {
			t.Errorf("%s: store asked = %v, want %v", c.name, got, c.stored)
		}
		if s.Views[2].Priority != store.PriorityNormal || s.Views[0].Priority != store.PriorityNormal {
			t.Errorf("%s: priorities changed: %q, %q", c.name, s.Views[0].Priority, s.Views[2].Priority)
		}
	}
	s := priorityStore()
	a := run(t, s, `mutation { setPriority(id: 1, priority: CRITICAL) { id } }`)
	if got := a.messages(); len(got) != 1 || got[0] != `Value "CRITICAL" does not exist in "TaskPriority!" enum.` {
		t.Fatalf("CRITICAL: errors %q, want the schema's refusal", got)
	}
	if s.Reads["SetTaskPriority"] > 0 {
		t.Fatal("CRITICAL reached the store")
	}
}

// TestSetPriorityFailureIsAnError: a store failure is the mutation's
// error.
func TestSetPriorityFailureIsAnError(t *testing.T) {
	s := priorityStore()
	s.Fail = map[string]error{"SetTaskPriority": errors.New("connection refused")}
	wantError(t, run(t, s, `mutation { setPriority(id: 1, priority: LOW) { id } }`), "connection refused", `null`)
}
