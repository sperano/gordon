package route_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// subtasksState is task 5 (its agent claude-opus) with the store's
// agent subtasks have and its project's defaults.
func subtasksState(have *route.AgentSubtasks) route.State {
	return route.State{Task: openTask(nil, "claude-opus"), AgentSubtasks: have,
		Defaults: &route.ProjectDefaults{}}
}

func createSubtasks(items ...event.CommandNewSubtask) event.Command {
	return event.Command{Name: event.CommandCreateSubtasks, Subtasks: &event.CommandSubtasks{Items: items, Wake: true}}
}

func specOf(t *testing.T, a action.Action) route.NewTaskSpec {
	t.Helper()
	var spec route.NewTaskSpec
	if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

// TestCreateSubtasks: each subtask goes through the owner's create-task
// path (Router.NewTask) in the task's project, as the task's subtask,
// each after the one before it; every subtask is a proposal (do, the
// one mode), listed on the parent's notice; the store records the
// proposals and the batch's wake.
func TestCreateSubtasks(t *testing.T) {
	c := createSubtasks(event.CommandNewSubtask{Title: "Look", Mode: event.SubtaskDo},
		event.CommandNewSubtask{Title: "Fix", Description: "Do *it*", Mode: event.SubtaskDo, BlockedBy: []int{0}})
	d, fd := decideCmd(t, router(), c, subtasksState(&route.AgentSubtasks{}), replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	batch := route.BatchKey(5, cmdKey)
	if len(fd.Actions) != 3 || fd.Actions[0].Kind != action.CreateTask || fd.Actions[1].Kind != action.CreateTask ||
		fd.Actions[1].After != fd.Actions[0].Key || fd.Actions[2].Value != notice.SubtasksProposed {
		t.Fatalf("actions %+v", fd.Actions)
	}
	if fd.Actions[0].Value != route.SubtaskKey(batch, 0) || fd.Actions[0].Target != action.TaskProject(136) {
		t.Errorf("first create %+v", fd.Actions[0])
	}
	look, fix := specOf(t, fd.Actions[0]), specOf(t, fd.Actions[1])
	parent := []route.NewTaskRelation{{Kind: event.RelationParent.ActionKind(), Other: 5}}
	if !look.Proposal || look.Mode != event.SubtaskDo || !slices.Equal(look.Relations, parent) || look.Then != "" {
		t.Errorf("first spec %+v", look)
	}
	if !fix.Proposal || fix.Mode != event.SubtaskDo || !slices.Equal(fix.SiblingBlockers, []string{route.SubtaskKey(batch, 0)}) {
		t.Errorf("second spec %+v", fix)
	}
	w := d.Subtasks
	if w == nil || w.Parent != 5 || w.Batch != batch || !w.WakeBatch || w.WakeKey != batch || len(w.Proposals) != 2 ||
		w.Proposals[0].State != route.ProposalProposed || w.Proposals[1].State != route.ProposalProposed {
		t.Fatalf("writes %+v", w)
	}
	if want := notice.ProposedText("claude-opus", "/gordon", []notice.Proposed{{Title: "Look", Mode: "do"},
		{Title: "Fix", Mode: "do"}}); fd.Actions[2].Detail != want {
		t.Errorf("notice %q, want %q", fd.Actions[2].Detail, want)
	}
}

// manyProposals is more proposals than a task held when Gordon capped
// them (24 per task): nothing caps them now.
const manyProposals = 100

// TestCreateSubtasksOnManyProposals: a task holding many proposals
// already, subtasks and standalone tasks, still proposes more.
func TestCreateSubtasksOnManyProposals(t *testing.T) {
	many := &route.AgentSubtasks{Items: make([]route.AgentSubtask, manyProposals),
		Tasks: make([]route.AgentSubtask, manyProposals)}
	c := createSubtasks(event.CommandNewSubtask{Title: "T", Mode: event.SubtaskDo})
	d, fd := decideCmd(t, router(), c, subtasksState(many), replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if d.Subtasks == nil || len(d.Subtasks.Proposals) != 1 {
		t.Errorf("writes %+v, want the one proposal", d.Subtasks)
	}
}

// TestCreateSubtasksRefusals: no subtask of an agent's subtask (depth
// one), none on an unread state, and a refused field refuses the whole
// batch.
func TestCreateSubtasksRefusals(t *testing.T) {
	one := createSubtasks(event.CommandNewSubtask{Title: "T", Mode: event.SubtaskDo})
	unknown := createSubtasks(event.CommandNewSubtask{Title: "A", Mode: event.SubtaskDo},
		event.CommandNewSubtask{Title: "B", Mode: event.SubtaskDo, Agent: "retired"})
	for _, c := range []struct {
		name    string
		c       event.Command
		st      route.State
		outcome route.Outcome
		reason  string
	}{
		{"nested", one, subtasksState(&route.AgentSubtasks{Nested: true}), route.Reject, route.ReasonSubtaskDepth},
		{"unread", one, subtasksState(nil), route.Retry, route.ReasonStateUnavailable},
		{"unknown agent", unknown, subtasksState(&route.AgentSubtasks{}), route.Reject, route.ReasonUnknownAgent},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), c.c, c.st, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Actions) != 0 || d.Subtasks != nil {
				t.Errorf("actions %+v, writes %+v, want none", fd.Actions, d.Subtasks)
			}
		})
	}
}

// TestCreateSubtaskIsAProposal: the single create-subtask (an older MCP
// tool's) is a one-subtask batch proposed in do mode, on the same path.
func TestCreateSubtaskIsAProposal(t *testing.T) {
	c := event.Command{Name: event.CommandCreateSubtask, Subtask: &event.CommandSubtask{Title: "Split"}}
	d, fd := decideCmd(t, router(), c, subtasksState(&route.AgentSubtasks{}), replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if len(fd.Actions) != 2 || fd.Actions[0].Kind != action.CreateTask || d.Subtasks == nil ||
		d.Subtasks.Proposals[0].State != route.ProposalProposed || d.Subtasks.WakeKey != "" {
		t.Errorf("decision %+v / %+v", fd.Actions, d.Subtasks)
	}
}

// have is task 5's agent subtasks: proposal 1 (task 11) proposed,
// proposal 2 (task 12) approved and done.
var have = &route.AgentSubtasks{Items: []route.AgentSubtask{
	{ID: 1, Title: "A", Mode: "do", State: route.ProposalProposed, Subtask: 11},
	{ID: 2, Title: "B", Mode: "do", State: route.ProposalApproved, Subtask: 12, Status: route.StatusDone,
		Reported: true},
}}

// uncreated is have with proposal 3 approved and not created yet, and
// proposal 4 failed (its create-task dead-lettered).
var uncreated = &route.AgentSubtasks{Items: append(slices.Clone(have.Items),
	route.AgentSubtask{ID: 3, Title: "C", Mode: "do", State: route.ProposalApproved},
	route.AgentSubtask{ID: 4, Title: "D", Mode: "do", State: route.ProposalFailed, Failure: "boom"})}

// TestDecideSubtasks: only the owner decides, once: an agent's or
// Gordon's own key is refused, an unknown proposal is refused, decided
// ones are a duplicate; a go names its proposals and requeues the
// parent, with the delivery's key as who decided. A command body names
// its proposals (Parse refuses one that names none: the one-word
// comment alone decides them all, TestDecideSubtasksWord).
func TestDecideSubtasks(t *testing.T) {
	one := []int64{1}
	for _, c := range []struct {
		name    string
		c       event.Command
		have    *route.AgentSubtasks
		outcome route.Outcome
		reason  string
	}{
		{"named", event.Command{Name: event.CommandRejectSubtasks, Proposals: one}, have, route.Act, ""},
		{"agent key", event.Command{Key: event.AgentKeyPrefix + "x", Name: event.CommandApproveSubtasks, Proposals: one},
			have, route.Reject, route.ReasonOwnerOnly},
		{"Gordon's key", event.Command{Key: event.SyntheticKeyPrefix + "x", Name: event.CommandApproveSubtasks,
			Proposals: one}, have, route.Reject, route.ReasonOwnerOnly},
		{"unknown", event.Command{Name: event.CommandApproveSubtasks, Proposals: []int64{9}}, have,
			route.Reject, route.ReasonUnknownProposal},
		{"decided", event.Command{Name: event.CommandApproveSubtasks, Proposals: []int64{2}}, have,
			route.Duplicate, route.ReasonProposalsDecided},
		{"no-go on an approved one created", event.Command{Name: event.CommandRejectSubtasks, Proposals: []int64{2}},
			have, route.Duplicate, route.ReasonProposalsDecided},
		{"no-go on an approved one not created", event.Command{Name: event.CommandRejectSubtasks, Proposals: []int64{3}},
			uncreated, route.Act, ""},
		{"go on an approved one not created", event.Command{Name: event.CommandApproveSubtasks, Proposals: []int64{3}},
			uncreated, route.Duplicate, route.ReasonProposalsDecided},
		{"no-go on a failed one", event.Command{Name: event.CommandRejectSubtasks, Proposals: []int64{4}},
			uncreated, route.Duplicate, route.ReasonProposalsDecided},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), c.c, subtasksState(c.have), replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if c.outcome != route.Act {
				if d.Subtasks != nil || len(d.Requeue) != 0 {
					t.Errorf("writes %+v, requeue %+v, want none", d.Subtasks, d.Requeue)
				}
				return
			}
			key := c.c.Key
			if key == "" {
				key = cmdKey
			}
			if d.Subtasks == nil || d.Subtasks.Decide == nil || d.Subtasks.Decide.By != "command/task/5/"+key ||
				d.Subtasks.Decide.Approve != (c.c.Name == event.CommandApproveSubtasks) || len(d.Requeue) != 1 {
				t.Errorf("writes %+v, requeue %+v", d.Subtasks, d.Requeue)
			}
		})
	}
}

// TestDecideSubtasksDoneParent: the owner decides the proposals of a
// done parent (its pull request merged before the owner read them), go
// and no-go, requeuing it; an agent still creates none on it.
func TestDecideSubtasksDoneParent(t *testing.T) {
	for _, name := range []event.CommandName{event.CommandApproveSubtasks, event.CommandRejectSubtasks} {
		t.Run(string(name), func(t *testing.T) {
			st := subtasksState(have)
			st.Task.Done = true
			d, fd := decideCmd(t, router(), event.Command{Name: name, Proposals: []int64{1}}, st, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			if d.Subtasks == nil || d.Subtasks.Decide == nil || !slices.Equal(d.Subtasks.Decide.Proposals, []int64{1}) ||
				d.Subtasks.Decide.Approve != (name == event.CommandApproveSubtasks) || len(d.Requeue) != 1 ||
				d.Requeue[0].TaskID != 5 {
				t.Errorf("writes %+v, requeue %+v", d.Subtasks, d.Requeue)
			}
		})
	}
	st := subtasksState(&route.AgentSubtasks{})
	st.Task.Done = true
	one := createSubtasks(event.CommandNewSubtask{Title: "T", Mode: event.SubtaskDo})
	d, fd := decideCmd(t, router(), one, st, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonTaskDone)
	if d.Subtasks != nil {
		t.Errorf("writes %+v, want none", d.Subtasks)
	}
}

// TestDecideSubtasksUnread: a go or no-go retries while the store's
// subtasks are unread.
func TestDecideSubtasksUnread(t *testing.T) {
	c := event.Command{Name: event.CommandApproveSubtasks, Proposals: []int64{1}}
	d, fd := decideCmd(t, router(), c, subtasksState(nil), replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Retry, route.ReasonStateUnavailable)
	if d.Subtasks != nil {
		t.Errorf("writes %+v, want none", d.Subtasks)
	}
}

// TestWaitSubtasks: a wait names the task's own agent subtasks, or every
// one no wake reported yet.
func TestWaitSubtasks(t *testing.T) {
	reported := &route.AgentSubtasks{Items: have.Items[1:]}
	for _, c := range []struct {
		name    string
		wait    []int64
		have    *route.AgentSubtasks
		outcome route.Outcome
		reason  string
	}{
		{"named", []int64{11}, have, route.Act, ""},
		{"all", nil, have, route.Act, ""},
		{"another task", []int64{99}, have, route.Reject, route.ReasonNotAgentSubtask},
		{"all reported", nil, reported, route.Ignore, route.ReasonNothingToWaitFor},
	} {
		t.Run(c.name, func(t *testing.T) {
			cmd := event.Command{Name: event.CommandWaitSubtasks, WaitFor: c.wait}
			d, fd := decideCmd(t, router(), cmd, subtasksState(c.have), replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if c.outcome == route.Act && (d.Subtasks == nil || !slices.Equal(d.Subtasks.WaitFor, c.wait) ||
				d.Subtasks.WakeKey != route.BatchKey(5, cmdKey)) {
				t.Errorf("writes %+v", d.Subtasks)
			}
		})
	}
}
