package route_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TestCommandStartChainParent: a chain parent's start makes its row
// running (queued while blocked) and requeues it so its chain steps, or,
// when the start assigns its agent, leaves that to the assignment's
// update; no card is moved.
func TestCommandStartChainParent(t *testing.T) {
	start := event.Command{Name: event.CommandStart}
	blocked := inBucket("To-Do", []string{"chain"}, "claude-opus")
	blocked.Relations.BlockedBy = []event.Related{{ID: 7, ProjectID: 136}}
	cases := []struct {
		name     string
		st       route.State
		outcome  route.Outcome
		reason   string
		actions  []string
		requeued bool
		status   string
	}{
		{"assigns, then starts without a requeue", route.State{Task: inBucket("To-Do", []string{"chain"}), DefaultAgent: "claude-opus"},
			route.Act, route.ReasonChainStart, []string{"assign:vikunja/task/5:claude-opus"}, false, route.StatusRunning},
		{"starts and requeues", route.State{Task: inBucket("To-Do", []string{"chain"}, "claude-opus")},
			route.Act, route.ReasonChainStart, nil, true, route.StatusRunning},
		{"its bucket is not read", route.State{Task: inBucket("Doing", []string{"chain"}, "claude-opus")},
			route.Act, route.ReasonChainStart, nil, true, route.StatusRunning},
		{"blocked waits queued", route.State{Task: blocked}, route.Act, route.ReasonBlocked, nil, false, route.StatusQueued},
		{"no agent", route.State{Task: inBucket("To-Do", []string{"chain"})}, route.Ignore, route.ReasonNoAgentAssignee, nil, false, ""},
		{"a discuss chain parent starts its discuss run", route.State{Task: inBucket("To-Do", []string{"chain", "discuss"}, "claude-opus")},
			route.Dispatch, "", []string{"submit-task:kelos/kelos-agents/vik-5-sillage-discuss-opus",
				"post-notice:vikunja/task/5:start:vik-5-sillage-discuss-opus"}, false, route.StatusRunning},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), start, c.st, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if got := keys(fd.Actions); !slices.Equal(got, nonNil(c.actions)) {
				t.Errorf("actions %v, want %v", got, c.actions)
			}
			var want []route.Requeue
			if c.requeued {
				want = []route.Requeue{{TaskID: 5, ProjectID: 136, Depth: 1}}
			}
			if !slices.Equal(d.Requeue, want) {
				t.Errorf("requeue %v, want %v", d.Requeue, want)
			}
			status := ""
			if d.StatusChange != nil {
				status = d.StatusChange.Status
				if d.StatusChange.From != nil {
					t.Errorf("status change from %v, want any status", d.StatusChange.From)
				}
			}
			if status != c.status {
				t.Errorf("status change %+v, want %q", d.StatusChange, c.status)
			}
		})
	}
}

// chainCmd is Gordon's own start of task 5 by chain parent 9, with the
// parent's agent: a synthetic command delivery.
func chainCmd(t *testing.T) event.Delivery {
	t.Helper()
	d := cmd(t, event.Command{Name: event.CommandStart, Agent: "claude-opus", Chain: 9})
	d.Headers = map[string]string{event.SyntheticHeader: "start"}
	return d
}

// chainStep is a fresh subtask 5 of chain parent 9.
func chainStep(labels []string, assignees ...string) *event.Task {
	tk := inBucket("To-Do", labels, assignees...)
	tk.Relations.Parents = []event.Related{{ID: 9, ProjectID: 136}}
	return tk
}

// TestCommandChainStep: a start its parent's chain queued sets the
// subtask up in order (the chain label when it has subtasks of its own,
// the parent's agent when it has none, the parent's auto-merge label),
// then starts its run or its own chain, and posts the parent's
// chain-started notice in the decision that makes the subtask running,
// or queued while it waits for its blockers; a refused start posts none.
func TestCommandChainStep(t *testing.T) {
	assign, sync := "assign:vikunja/task/5:claude-opus", "sync-label:vikunja/task/5:auto-merge"
	submitOpus, started := "submit-task:kelos/kelos-agents/vik-5-sillage-impl-opus", "post-notice:vikunja/task/9:chain-started:5"
	nested := chainStep(nil)
	nested.Relations.Subtasks = []event.Related{{ID: 6, ProjectID: 136}}
	nestedReady := chainStep([]string{"chain"}, "claude-opus")
	nestedReady.Relations.Subtasks = nested.Relations.Subtasks
	blocked := chainStep(nil)
	blocked.Relations.BlockedBy = []event.Related{{ID: 7, ProjectID: 136}}
	nestedBlocked := chainStep(nil)
	nestedBlocked.Relations.Subtasks = nested.Relations.Subtasks
	nestedBlocked.Relations.BlockedBy = blocked.Relations.BlockedBy
	cases := []struct {
		name    string
		tk      *event.Task
		led     replay.Ledger
		outcome route.Outcome
		reason  string
		// actions are the keys, each waiting for the one before (but
		// the start notice and the chain-started notice, which both
		// wait for the submission).
		actions  []string
		requeued bool
		status   string
	}{
		{"assigns the parent's agent, syncs, starts, then announces", chainStep(nil), replay.Ledger{}, route.Dispatch, "",
			[]string{assign, sync, submitOpus, "post-notice:vikunja/task/5:start:vik-5-sillage-impl-opus", started},
			false, route.StatusRunning},
		{"keeps its own agent", chainStep(nil, "gpt-sol"), replay.Ledger{}, route.Dispatch, "",
			[]string{sync, "submit-task:kelos/kelos-agents/vik-5-sillage-impl-sol",
				"post-notice:vikunja/task/5:start:vik-5-sillage-impl-sol", started}, false, route.StatusRunning},
		{"with subtasks of its own, starts as a chain", nested, replay.Ledger{}, route.Act, route.ReasonChainStart,
			[]string{"add-label:vikunja/task/5:chain", assign, sync, started}, false, route.StatusRunning},
		{"a nested chain set up already is requeued", nestedReady, replay.Ledger{}, route.Act, route.ReasonChainStart,
			[]string{sync, started}, true, route.StatusRunning},
		{"blocked: set up, queued, then announced", blocked, replay.Ledger{}, route.Act, route.ReasonBlocked,
			[]string{assign, sync, started}, false, route.StatusQueued},
		{"a blocked nested chain: set up, queued, then announced", nestedBlocked, replay.Ledger{}, route.Act, route.ReasonBlocked,
			[]string{"add-label:vikunja/task/5:chain", assign, sync, started}, false, route.StatusQueued},
		{"already started: refused, no notice", chainStep(nil, "claude-opus"), rowStatus(route.StatusRunning),
			route.Ignore, route.ReasonInProgress, nil, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := router().DecideAuthenticated(chainCmd(t), route.State{Task: c.tk}, c.led)
			if len(d.Families) != 1 {
				t.Fatalf("families %+v, want the command's", d.Families)
			}
			fd := d.Families[0]
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if got := keys(fd.Actions); !slices.Equal(got, nonNil(c.actions)) {
				t.Fatalf("actions %v, want %v", got, c.actions)
			}
			for i, a := range fd.Actions {
				wait := ""
				switch {
				case strings.HasPrefix(a.Key, "post-notice:") && c.outcome == route.Dispatch:
					wait = fd.Actions[slices.IndexFunc(fd.Actions, func(a action.Action) bool { return a.Kind == action.SubmitTask })].Key
				case i > 0:
					wait = fd.Actions[i-1].Key
				}
				if a.After != wait {
					t.Errorf("%s waits for %q, want %q", a.Key, a.After, wait)
				}
			}
			if i := slices.Index(keys(fd.Actions), sync); i >= 0 && fd.Actions[i].Detail != "9" {
				t.Errorf("sync detail %q, want the parent 9", fd.Actions[i].Detail)
			}
			var want []route.Requeue
			if c.requeued {
				want = []route.Requeue{{TaskID: 5, ProjectID: 136, Depth: 1}}
			}
			if !slices.Equal(d.Requeue, want) {
				t.Errorf("requeue %v, want %v", d.Requeue, want)
			}
			status := ""
			if d.StatusChange != nil {
				status = d.StatusChange.Status
			}
			if status != c.status {
				t.Errorf("status change %+v, want %q", d.StatusChange, c.status)
			}
		})
	}
}

// TestCommandChainNeedsGordon: a start naming a chain is refused unless
// Gordon queued it (the synthetic header).
func TestCommandChainNeedsGordon(t *testing.T) {
	d := chainCmd(t)
	d.Headers = nil
	got := router().DecideAuthenticated(d, route.State{Task: chainStep(nil)}, replay.Ledger{})
	if got.Outcome != route.Reject || len(got.Families) != 0 {
		t.Fatalf("decision %+v, want a rejected delivery", got)
	}
}
