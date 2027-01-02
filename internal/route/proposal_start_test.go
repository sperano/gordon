package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// own is the agent subtasks of a task that is itself an agent's
// subtask whose proposal is in state.
func own(state string) *route.AgentSubtasks {
	return &route.AgentSubtasks{Nested: true, Own: state}
}

// TestStartRefusesUnapprovedProposal: the owner's start command (as the
// web app's or a /gordon comment's), an agent's start for the owner (an
// ask's, a workstation agent's, a run's), a chain's start step and a start
// waiting for its blockers all refuse an agent's subtask the owner has not
// approved (proposed or rejected): only the owner's go approves it. An
// approved one, or a task no agent proposed, starts.
func TestStartRefusesUnapprovedProposal(t *testing.T) {
	for _, c := range []struct {
		name    string
		have    *route.AgentSubtasks
		outcome route.Outcome
		reason  string
	}{
		{"proposed", own(route.ProposalProposed), route.Ignore, route.ReasonProposalNotApproved},
		{"rejected", own(route.ProposalRejected), route.Ignore, route.ReasonProposalNotApproved},
		{"approved", own(route.ProposalApproved), route.Dispatch, ""},
		{"no proposal", &route.AgentSubtasks{}, route.Dispatch, ""},
		{"unread", nil, route.Dispatch, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := route.State{Task: openTask(nil, "claude-opus"), AgentSubtasks: c.have}
			owner := cmd(t, event.Command{Name: event.CommandStart})
			// An agent's start for the owner: an ask's, a workstation
			// agent's or a run's start_task.
			forOwner := askCmd(t, event.Command{Name: event.CommandStart, Key: event.AskKeyPrefix + "start_task-r1"})
			for name, del := range map[string]event.Delivery{"owner": owner, "chain": chainCmd(t), "for the owner": forOwner} {
				d := router().DecideAuthenticated(del, st, replay.Ledger{})
				if len(d.Families) != 1 {
					t.Fatalf("%s: families %+v", name, d.Families)
				}
				fd := d.Families[0]
				expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
				if c.outcome != route.Dispatch && (len(fd.Actions) != 0 || len(fd.Runs) != 0 || d.StatusChange != nil) {
					t.Errorf("%s: refused start wrote %v, runs %+v, status %+v", name, keys(fd.Actions),
						fd.Runs, d.StatusChange)
				}
			}
			st.Task = waitingStart(fresh(5, 136, nil, "claude-opus"))
			d := router().DecideAuthenticated(updated(t, task(5, 136, nil, "claude-opus")), st, rowStatus(route.StatusQueued))
			expectFamily(t, d.Families[0], run.TaskImplement, c.outcome, c.reason)
			if c.outcome != route.Dispatch && len(d.Families[0].Runs) != 0 {
				t.Errorf("a waiting start started %+v", d.Families[0].Runs)
			}
		})
	}
}
