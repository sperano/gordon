package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// approveStart is the owner's go for proposal 1 of task 5 that also
// starts its chain.
var approveStart = event.Command{Name: event.CommandApproveSubtasks, Proposals: []int64{1}, Start: true}

// startState is task 5 with labels and assignees, the agent subtasks
// have and the project's default agent fallback.
func startState(labels []string, fallback string, assignees ...string) route.State {
	st := subtasksState(have)
	st.Task, st.DefaultAgent = openTask(labels, assignees...), fallback
	return st
}

// statusOf is the status d changes task 5's row to, "" for none.
func statusOf(t *testing.T, d route.Decision) string {
	t.Helper()
	if d.StatusChange == nil {
		return ""
	}
	if d.StatusChange.TaskID != 5 || d.StatusChange.From != nil {
		t.Errorf("status change %+v, want task 5's from any status", d.StatusChange)
	}
	return d.StatusChange.Status
}

// TestApproveSubtasksAndStart: a go with start approves the proposals
// and starts the parent's chain in the same decision: a chain parent not
// under way starts as a start command starts it (running, queued while
// blocked, its decision requeued unless the start assigns its agent or
// waits); a parent that is no chain parent, or a chain under way, starts
// its approved subtasks on the approval's requeue (the agent subtask
// scheduler, the chain stepping), its status left to them. A start that
// would be refused (a closed task, a run live on it, a chain with no
// agent or in review, an archived task) refuses the whole command, which
// approves nothing; proposals decided already are a duplicate.
func TestApproveSubtasksAndStart(t *testing.T) {
	chain := []string{"chain"}
	blocked := startState(chain, "", "claude-opus")
	blocked.Task.Relations.BlockedBy = []event.Related{{ID: 7, ProjectID: 136}}
	done := startState(nil, "", "claude-opus")
	done.Task.Done = true
	status := func(s string) replay.Ledger { return replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 5, Status: s}}} }
	cases := []struct {
		name     string
		c        event.Command
		st       route.State
		led      replay.Ledger
		outcome  route.Outcome
		reason   string
		actions  []string
		requeued bool
		status   string
	}{
		{"no chain parent: the scheduler starts them", approveStart, startState(nil, "", "claude-opus"),
			status(route.StatusWaitingOnYou), route.Act, "", nil, true, ""},
		{"chain parent starts", approveStart, startState(chain, "", "claude-opus"), status(route.StatusBacklog),
			route.Act, route.ReasonChainStart, nil, true, route.StatusRunning},
		{"chain parent assigns, then starts without a requeue", approveStart, startState(chain, "claude-opus"),
			replay.Ledger{}, route.Act, route.ReasonChainStart, []string{"assign:task/5:claude-opus"}, false,
			route.StatusRunning},
		{"blocked chain parent waits queued", approveStart, blocked, replay.Ledger{}, route.Act, route.ReasonBlocked,
			nil, false, route.StatusQueued},
		{"chain under way steps", approveStart, startState(chain, "", "claude-opus"), status(route.StatusWaitingOnYou),
			route.Act, "", nil, true, ""},
		{"chain parent without an agent", approveStart, startState(chain, ""), replay.Ledger{}, route.Ignore,
			route.ReasonNoAgentAssignee, nil, false, ""},
		{"chain parent in review", approveStart, startState(chain, "", "claude-opus"), status(route.StatusReview),
			route.Ignore, route.ReasonInProgress, nil, false, ""},
		{"closed task", approveStart, done, replay.Ledger{}, route.Ignore, route.ReasonTaskDone, nil, false, ""},
		{"run live", approveStart, startState(nil, "", "claude-opus"), replay.Ledger{Runs: []route.RunRecord{liveRun}},
			route.Duplicate, route.ReasonRunActive, nil, false, ""},
		{"archived task", approveStart, startState(chain, "", "claude-opus"), archived(route.StatusBacklog),
			route.Ignore, route.ReasonTaskArchived, nil, false, ""},
		{"archived no chain parent", approveStart, startState(nil, "", "claude-opus"), archived(route.StatusBacklog),
			route.Ignore, route.ReasonTaskArchived, nil, false, ""},
		{"decided already", event.Command{Name: event.CommandApproveSubtasks, Proposals: []int64{2}, Start: true},
			startState(chain, "", "claude-opus"), replay.Ledger{}, route.Duplicate, route.ReasonProposalsDecided, nil,
			false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), c.c, c.st, c.led)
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
			if got := statusOf(t, d); got != c.status {
				t.Errorf("status %q, want %q", got, c.status)
			}
			if c.outcome != route.Act {
				if d.Subtasks != nil {
					t.Errorf("writes %+v, want none", d.Subtasks)
				}
				return
			}
			if d.Subtasks == nil || d.Subtasks.Decide == nil || !d.Subtasks.Decide.Approve ||
				!slices.Equal(d.Subtasks.Decide.Proposals, []int64{1}) || d.Subtasks.Decide.By != "command/task/5/"+cmdKey {
				t.Errorf("writes %+v, want the go for proposal 1", d.Subtasks)
			}
		})
	}
}

// TestApproveSubtasksAndStartReads: a go with start also reads the
// project's default agent, which a chain start without an agent assigns;
// the go alone does not.
func TestApproveSubtasksAndStartReads(t *testing.T) {
	plain := approveStart
	plain.Start = false
	for _, c := range []struct {
		name string
		c    event.Command
		want route.Reads
	}{
		{"with start", approveStart, route.Reads{Task: 5, OwnerRequest: true, ProjectDefaults: true, AgentSubtasks: true}},
		{"without start", plain, route.Reads{Task: 5, OwnerRequest: true, AgentSubtasks: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ev, err := event.Parse(cmd(t, c.c))
			if err != nil {
				t.Fatal(err)
			}
			if got := router().Reads(ev); got != c.want {
				t.Errorf("reads %+v, want %+v", got, c.want)
			}
		})
	}
}

// TestApproveSubtasksAndStartFromAnAsk: an ask's go with start for the
// owner starts a chain parent's chain as the owner's does.
func TestApproveSubtasksAndStartFromAnAsk(t *testing.T) {
	c := approveStart
	c.Key = askDecideKey
	d := router().DecideAuthenticated(askCmd(t, c), startState([]string{"chain"}, "", "claude-opus"), replay.Ledger{})
	if len(d.Families) != 1 {
		t.Fatalf("families %+v, want the command's", d.Families)
	}
	expectFamily(t, d.Families[0], run.TaskCommand, route.Act, route.ReasonChainStart)
	if d.Subtasks == nil || d.Subtasks.Decide == nil || !d.Subtasks.Decide.Approve ||
		d.Subtasks.Decide.By != "command/task/5/"+askDecideKey || statusOf(t, d) != route.StatusRunning ||
		len(d.Requeue) != 1 {
		t.Errorf("writes %+v, status %+v, requeue %v", d.Subtasks, d.StatusChange, d.Requeue)
	}
}
