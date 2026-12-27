package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// standaloneTasks is the standalone create-subtasks an ask's create_task
// sends: items, no wake.
func standaloneTasks(items ...event.CommandNewSubtask) event.Command {
	return event.Command{Name: event.CommandCreateSubtasks,
		Subtasks: &event.CommandSubtasks{Items: items, Standalone: true}}
}

// TestCreateStandaloneTasks: an ask's create_task proposes a task
// related to the asked task (not its subtask), in the project its item
// names with that project's defaults or in the task's own, recording its
// parent's project; the store records standalone proposals and no wake,
// and the notice lists them as tasks with their projects.
func TestCreateStandaloneTasks(t *testing.T) {
	r := router()
	puckdb, _ := r.Config.ProjectNamed("puckdb")
	c := standaloneTasks(event.CommandNewSubtask{Title: "Elsewhere", Mode: event.SubtaskDo, Project: "puckdb"},
		event.CommandNewSubtask{Title: "Here", Mode: event.SubtaskDo, Project: "sillage"})
	st := subtasksState(&route.AgentSubtasks{})
	st.Defaults = &route.ProjectDefaults{Agent: "gpt-sol"}
	st.ItemDefaults = map[string]route.ProjectDefaults{"puckdb": {Agent: "claude-sonnet", Effort: "high"}}
	d, fd := decideCmd(t, r, c, st, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if len(fd.Actions) != 3 || fd.Actions[2].Value != notice.TasksProposed || fd.Actions[1].After != fd.Actions[0].Key {
		t.Fatalf("actions %+v", fd.Actions)
	}
	if fd.Actions[0].Target != action.TaskProject(puckdb.ID) || fd.Actions[1].Target != action.TaskProject(136) {
		t.Errorf("targets %s %s, want puckdb's then the task's", fd.Actions[0].Target, fd.Actions[1].Target)
	}
	related := []route.NewTaskRelation{{Kind: event.RelationRelated.ActionKind(), Other: 5}}
	elsewhere, here := specOf(t, fd.Actions[0]), specOf(t, fd.Actions[1])
	if !elsewhere.Proposal || elsewhere.Project != "puckdb" || elsewhere.Agent != "claude-sonnet" || elsewhere.Effort != "high" ||
		elsewhere.ParentProject != 136 || !slices.Equal(elsewhere.Relations, related) || elsewhere.Then != "" {
		t.Errorf("first spec %+v", elsewhere)
	}
	if !here.Proposal || here.Project != "sillage" || here.Agent != "gpt-sol" || here.ParentProject != 136 ||
		!slices.Equal(here.Relations, related) {
		t.Errorf("second spec %+v", here)
	}
	w := d.Subtasks
	if w == nil || w.Parent != 5 || w.WakeKey != "" || len(w.Proposals) != 2 || !w.Proposals[0].Standalone ||
		!w.Proposals[1].Standalone || w.Proposals[0].State != route.ProposalProposed {
		t.Fatalf("writes %+v", w)
	}
	want := notice.TasksProposedText("claude-opus", "/gordon", []notice.Proposed{
		{Title: "Elsewhere", Mode: "do", Project: "puckdb"}, {Title: "Here", Mode: "do", Project: "sillage"}})
	if fd.Actions[2].Detail != want || fd.Actions[2].Key != action.New(action.PostNotice, action.Task(5),
		notice.TasksProposed).Key+":"+route.BatchKey(5, cmdKey) {
		t.Errorf("notice %q %q, want %q", fd.Actions[2].Key, fd.Actions[2].Detail, want)
	}
}

// TestCreateStandaloneTaskOwnProject: an item naming no project is in
// the task's own, with its defaults; subtask proposals record no parent
// project and are no standalone ones.
func TestCreateStandaloneTaskOwnProject(t *testing.T) {
	d, fd := decideCmd(t, router(), standaloneTasks(event.CommandNewSubtask{Title: "T", Mode: event.SubtaskDo}),
		subtasksState(&route.AgentSubtasks{}), replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if fd.Actions[0].Target != action.TaskProject(136) || specOf(t, fd.Actions[0]).Project != "sillage" {
		t.Errorf("create %+v", fd.Actions[0])
	}
	subD, sub := decideCmd(t, router(), createSubtasks(event.CommandNewSubtask{Title: "S", Mode: event.SubtaskDo}),
		subtasksState(&route.AgentSubtasks{}), replay.Ledger{})
	if spec := specOf(t, sub.Actions[0]); spec.ParentProject != 0 {
		t.Errorf("subtask spec %+v records a parent project", spec)
	}
	if !d.Subtasks.Proposals[0].Standalone {
		t.Errorf("standalone proposal %+v", d.Subtasks.Proposals[0])
	}
	if w := subD.Subtasks; w == nil || len(w.Proposals) != 1 || w.Proposals[0].Standalone {
		t.Errorf("subtask proposals %+v, want one not standalone", w)
	}
}

// TestCreateStandaloneTasksRefusals: the asked task being an agent's
// subtask refuses no standalone task; an unconfigured project, another
// project's unread defaults, the cap counting both kinds and an unread
// state refuse the batch, nothing written.
func TestCreateStandaloneTasksRefusals(t *testing.T) {
	in := func(project string) event.Command {
		return standaloneTasks(event.CommandNewSubtask{Title: "T", Mode: event.SubtaskDo, Project: project})
	}
	half := route.MaxAgentSubtasksPerTask / 2
	full := &route.AgentSubtasks{Items: make([]route.AgentSubtask, half),
		Tasks: make([]route.AgentSubtask, route.MaxAgentSubtasksPerTask-half)}
	nested := subtasksState(&route.AgentSubtasks{Nested: true, Own: route.ProposalApproved})
	for _, c := range []struct {
		name    string
		c       event.Command
		st      route.State
		outcome route.Outcome
		reason  string
	}{
		{"nested", in(""), nested, route.Act, ""},
		{"unconfigured", in("nowhere"), subtasksState(&route.AgentSubtasks{}), route.Reject,
			route.ReasonProjectNotConfigured},
		{"other defaults unread", in("puckdb"), subtasksState(&route.AgentSubtasks{}), route.Retry,
			route.ReasonStateUnavailable},
		{"cap", in(""), subtasksState(full), route.Reject, route.ReasonSubtaskCap},
		{"subtasks past the cap of both", createSubtasks(event.CommandNewSubtask{Title: "S", Mode: event.SubtaskDo}),
			subtasksState(full), route.Reject, route.ReasonSubtaskCap},
		{"unread", in(""), subtasksState(nil), route.Retry, route.ReasonStateUnavailable},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), c.c, c.st, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if c.outcome == route.Act {
				return
			}
			if len(fd.Actions) != 0 || d.Subtasks != nil {
				t.Errorf("actions %+v, writes %+v, want none", fd.Actions, d.Subtasks)
			}
		})
	}
}

// standaloneHave is task 5's proposals: subtask 1 approved and done,
// standalone task 4 (task 40) proposed.
var standaloneHave = &route.AgentSubtasks{
	Items: []route.AgentSubtask{{ID: 1, Title: "A", Mode: "do", State: route.ProposalApproved, Subtask: 11,
		Status: route.StatusDone}},
	Tasks: []route.AgentSubtask{{ID: 4, Title: "T", Mode: "do", State: route.ProposalProposed, Subtask: 40}},
}

// TestDecideStandaloneTasks: the owner decides a standalone task with
// the subtasks, by its id.
func TestDecideStandaloneTasks(t *testing.T) {
	for _, c := range []event.Command{
		{Name: event.CommandApproveSubtasks, Proposals: []int64{4}},
		{Name: event.CommandRejectSubtasks, Proposals: []int64{4}},
	} {
		d, fd := decideCmd(t, router(), c, subtasksState(standaloneHave), replay.Ledger{})
		expectFamily(t, fd, run.TaskCommand, route.Act, "")
		if d.Subtasks == nil || d.Subtasks.Decide == nil || !slices.Equal(d.Subtasks.Decide.Proposals, c.Proposals) {
			t.Errorf("%s %v: writes %+v", c.Name, c.Proposals, d.Subtasks)
		}
	}
}

// TestStandaloneProposalHelpers: Proposals, Proposal and Waiting reach
// the standalone tasks; BySubtask, which the chain and the wake read,
// does not; a standalone task not approved is Unapproved though not
// Nested.
func TestStandaloneProposalHelpers(t *testing.T) {
	if got := standaloneHave.Proposals(); len(got) != 2 || got[0].ID != 1 || got[1].ID != 4 {
		t.Errorf("proposals %+v", got)
	}
	if p, ok := standaloneHave.Proposal(4); !ok || p.Subtask != 40 {
		t.Errorf("proposal 4 %+v %v", p, ok)
	}
	if w := standaloneHave.Waiting(); len(w) != 1 || w[0].ID != 4 {
		t.Errorf("waiting %+v", w)
	}
	if _, ok := standaloneHave.BySubtask(40); ok {
		t.Error("BySubtask finds a standalone task")
	}
	for own, want := range map[string]bool{route.ProposalProposed: true, route.ProposalRejected: true,
		route.ProposalApproved: false, "": false} {
		if got := (&route.AgentSubtasks{Own: own}).Unapproved(); got != want {
			t.Errorf("own %q: unapproved %v, want %v", own, got, want)
		}
	}
}
