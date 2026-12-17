package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// setAgentTarget is the task the set-agent tests write.
const setAgentTarget = "task/12"

// seedSetAgent queues a set-agent action of task 12 keyed by cmd in
// state, with last error lastError, and returns its key.
func seedSetAgent(t *testing.T, dbURL, cmd, state, lastError string) string {
	t.Helper()
	return seedAction(t, dbURL, action.SetAgent, setAgentTarget, cmd, state, lastError)
}

// seedAction queues an action of kind on target keyed by cmd in state,
// with last error lastError, and returns its key.
func seedAction(t *testing.T, dbURL string, kind action.Kind, target, cmd, state, lastError string) string {
	t.Helper()
	var inbox int64
	storetest.QueryRow(t, dbURL, `INSERT INTO inbox (source, delivery_key, kind, scope, headers, body)
		VALUES ('vikunja', $1, 'task.comment.created', 'vikunja/project/3', '{}', '{}') RETURNING id`, []any{"seed/" + cmd}, &inbox)
	a := action.New(kind, action.Target(target), "gpt-sol")
	a.Key += ":" + cmd
	storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, family, state, last_error)
		VALUES ($1, $2, $3, $4, 'web-command', $5, $6)`, inbox, a.Key, string(a.Kind), string(a.Target), state, lastError)
	return a.Key
}

// setAgent runs WithSetAgent for key with a swap that records its call.
func setAgent(t *testing.T, s *store.Store, key string, id int64, agent string) (superseded, swapped bool) {
	t.Helper()
	superseded, err := s.WithSetAgent(ctx, setAgentTarget, key, id, agent, func(context.Context) error {
		swapped = true
		return nil
	})
	if err != nil {
		t.Fatalf("WithSetAgent(%s) = %v", key, err)
	}
	return superseded, swapped
}

// TestWithSetAgent: the owner's set-agent writes a row's agent, once or
// again; a sync reading the same agent from Vikunja, or none, leaves it;
// a task without a row is swapped and has nothing written, and its read
// is refused (ErrNoTaskRow).
func TestWithSetAgent(t *testing.T) {
	s, dbURL := storetest.Open(t)
	row := store.TaskRow{Key: 12, Project: "vigie", Title: "c", Status: store.StatusBacklog, Mode: store.ModeDo,
		Agent: "claude-opus"}
	if _, err := s.SeedTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
	key := seedSetAgent(t, dbURL, "c1", store.ActionRunning, "")
	for _, sync := range []string{"gpt-sol", ""} {
		if superseded, swapped := setAgent(t, s, key, 12, "gpt-sol"); superseded || !swapped {
			t.Fatalf("superseded %v, swapped %v; want swapped", superseded, swapped)
		}
		if agent, err := s.TaskAgent(ctx, 12); err != nil || agent != "gpt-sol" {
			t.Fatalf("agent = %q, %v after the write; want gpt-sol", agent, err)
		}
		row.Agent, row.Title = sync, row.Title+"!"
		if _, err := s.SeedTasks(ctx, []store.TaskRow{row}, nil); err != nil {
			t.Fatal(err)
		}
		if agent, err := s.TaskAgent(ctx, 12); err != nil || agent != "gpt-sol" {
			t.Fatalf("agent = %q, %v after a sync reading %q; want gpt-sol", agent, err, sync)
		}
	}
	if superseded, swapped := setAgent(t, s, key, 98, "gpt-sol"); superseded || !swapped {
		t.Errorf("without a row: superseded %v, swapped %v; want swapped", superseded, swapped)
	}
	if _, err := s.TaskAgent(ctx, 98); !errors.Is(err, store.ErrNoTaskRow) {
		t.Errorf("read without a row = %v, want ErrNoTaskRow", err)
	}
}

// TestWithSetAgentSwapFails: a failed swap writes no row and returns
// its error.
func TestWithSetAgentSwapFails(t *testing.T) {
	s, dbURL := storetest.Open(t)
	row := store.TaskRow{Key: 12, Project: "vigie", Title: "c", Status: store.StatusBacklog, Mode: store.ModeDo,
		Agent: "claude-opus"}
	if _, err := s.SeedTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
	key := seedSetAgent(t, dbURL, "c1", store.ActionRunning, "")
	boom := errors.New("boom")
	_, err := s.WithSetAgent(ctx, setAgentTarget, key, 12, "gpt-sol", func(context.Context) error { return boom })
	if !errors.Is(err, boom) {
		t.Fatalf("WithSetAgent = %v, want boom", err)
	}
	if agent, err := s.TaskAgent(ctx, 12); err != nil || agent != "claude-opus" {
		t.Errorf("agent = %q, %v; want claude-opus kept", agent, err)
	}
}

// TestWithSetAgentSuperseded: a set-agent queued after this one that is
// pending, running, ambiguous or made supersedes it (no swap, no row
// write); one dead-lettered or cancelled, an earlier one, or this one
// missing from the outbox does not.
func TestWithSetAgentSuperseded(t *testing.T) {
	for _, tc := range []struct {
		name, state, lastError string
		want                   bool
	}{
		{"pending", store.ActionPending, "", true},
		{"running", store.ActionRunning, "", true},
		{"ambiguous", store.ActionAmbiguous, "", true},
		{"done", store.ActionDone, "", true},
		{"failed", store.ActionFailed, "boom", false},
		{"cancelled", store.ActionDone, "cancelled: run stopped", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, dbURL := storetest.Open(t)
			row := store.TaskRow{Key: 12, Project: "vigie", Title: "c", Status: store.StatusBacklog,
				Mode: store.ModeDo, Agent: "claude-opus"}
			if _, err := s.SeedTasks(ctx, []store.TaskRow{row}, nil); err != nil {
				t.Fatal(err)
			}
			seedSetAgent(t, dbURL, "c0", store.ActionDone, "")
			key := seedSetAgent(t, dbURL, "c1", store.ActionRunning, "")
			seedSetAgent(t, dbURL, "c2", tc.state, tc.lastError)
			superseded, swapped := setAgent(t, s, key, 12, "gpt-sol")
			if superseded != tc.want || swapped == tc.want {
				t.Errorf("superseded %v, swapped %v; want superseded %v", superseded, swapped, tc.want)
			}
			want := map[bool]string{true: "claude-opus", false: "gpt-sol"}[tc.want]
			if agent, err := s.TaskAgent(ctx, 12); err != nil || agent != want {
				t.Errorf("agent = %q, %v; want %s", agent, err, want)
			}
			if superseded, _ := setAgent(t, s, "set-agent:"+setAgentTarget+":gpt-sol:unknown", 12, "x"); superseded {
				t.Error("an action missing from the outbox is superseded, want not")
			}
		})
	}
}

// TestWithSetAgentNotSupersededByOthers: a later pending set-agent of
// another task, or a later pending action of another kind on this task,
// does not supersede it.
func TestWithSetAgentNotSupersededByOthers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		kind   action.Kind
		target string
	}{
		{"other task", action.SetAgent, "task/13"},
		{"other kind", action.SetFixSuggestions, setAgentTarget},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, dbURL := storetest.Open(t)
			key := seedSetAgent(t, dbURL, "c1", store.ActionRunning, "")
			seedAction(t, dbURL, tc.kind, tc.target, "c2", store.ActionPending, "")
			if superseded, swapped := setAgent(t, s, key, 12, "gpt-sol"); superseded || !swapped {
				t.Errorf("superseded %v, swapped %v; want swapped", superseded, swapped)
			}
		})
	}
}

// TestSeededTaskKeyIsNotItsID: a seeded row's task_key differs from its
// id, so the re-keyed queries (TestWithSetAgent's among them) find their
// row by id only.
func TestSeededTaskKeyIsNotItsID(t *testing.T) {
	s, dbURL := storetest.Open(t)
	row := store.TaskRow{Key: 12, Project: "vigie", Title: "c", Status: store.StatusBacklog, Mode: store.ModeDo}
	if _, err := s.SeedTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
	storetest.Task(t, dbURL, 13, "vigie")
	for _, id := range []int64{12, 13} {
		var key int64
		storetest.QueryRow(t, dbURL, `SELECT task_key FROM tasks WHERE id = $1`, []any{id}, &key)
		if want := id + storetest.StaleTaskKeyOffset; key != want {
			t.Errorf("task %d: task_key %d, want %d", id, key, want)
		}
	}
}
