package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

func TestCommandReReview(t *testing.T) {
	open := event.PullRequest{Repository: "sperano/sillage", Number: 12, State: "open", HeadRef: "kelos/vikunja-5",
		HeadSHA: "0123456789abcdef0123456789abcdef01234567", Author: "sperano"}
	closed, draft := open, open
	closed.State, draft.Draft = "closed", true
	cases := []struct {
		name    string
		pr      *event.PullRequest
		outcome route.Outcome
		reason  string
	}{
		{"open", &open, route.Act, ""},
		{"no pull request", nil, route.Ignore, route.ReasonNoPullRequest},
		{"closed", &closed, route.Ignore, route.ReasonPullRequestClosed},
		{"draft", &draft, route.Ignore, route.ReasonDraft},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := route.State{Task: inBucket("Review", []string{"pr open"}, "claude-opus"), PullRequest: c.pr}
			d, fd := decideCmd(t, router(), event.Command{Name: event.CommandReReview}, st, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Actions) != 0 {
				t.Errorf("actions %v, want none: the review family decides the synthetic synchronize", keys(fd.Actions))
			}
			var want []route.ReviewRequest
			if c.outcome == route.Act {
				want = []route.ReviewRequest{{PullRequest: open, GUID: "gordon-command/command/task/5/" + cmdKey}}
			}
			if len(d.Reviews) != len(want) || (len(want) == 1 && (d.Reviews[0].GUID != want[0].GUID ||
				d.Reviews[0].PullRequest.Number != open.Number || d.Reviews[0].PullRequest.HeadSHA != open.HeadSHA)) {
				t.Errorf("reviews %+v, want %+v", d.Reviews, want)
			}
		})
	}
}

func TestCommandMergeWhenGreen(t *testing.T) {
	off := router()
	off.Config.Policy.AutoMergeLabelCreator = ""
	noLabel := router()
	noLabel.Config.Policy.AutoMergeLabel = ""
	byOwner := inBucket("Review", []string{"auto-merge"}, "claude-opus")
	byOwner.LabelCreators = map[string][]string{"auto-merge": {"eric"}}
	byOther := inBucket("Review", []string{"auto-merge"}, "claude-opus")
	byOther.LabelCreators = map[string][]string{"auto-merge": {"gordon"}}
	cases := []struct {
		name    string
		r       route.Router
		tk      *event.Task
		outcome route.Outcome
		reason  string
		actions []string
	}{
		{"adds the trusted label", router(), inBucket("Review", nil, "claude-opus"), route.Act, "", []string{"add-label:vikunja/task/5:auto-merge"}},
		{"another creator's label does not count", router(), byOther, route.Act, "", []string{"add-label:vikunja/task/5:auto-merge"}},
		{"already set", router(), byOwner, route.Duplicate, route.ReasonAutoMergeSet, nil},
		{"done", router(), &event.Task{ID: 5, ProjectID: 136, Done: true}, route.Ignore, route.ReasonTaskDone, nil},
		{"not configured", off, inBucket("Review", nil, "claude-opus"), route.Ignore, route.ReasonAutoMergeOff, nil},
		{"no label configured", noLabel, inBucket("Review", nil, "claude-opus"), route.Ignore, route.ReasonAutoMergeOff, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, fd := decideCmd(t, c.r, event.Command{Name: event.CommandMergeWhenGreen}, route.State{Task: c.tk}, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if got := keys(fd.Actions); !slices.Equal(got, nonNil(c.actions)) {
				t.Errorf("actions %v, want %v", got, c.actions)
			}
			if len(fd.Actions) == 1 && fd.Actions[0].Detail != route.DetailTrusted {
				t.Errorf("detail %q, want %q", fd.Actions[0].Detail, route.DetailTrusted)
			}
		})
	}
}

// TestCommandCancelMergeWhenGreen: a cancel-merge-when-green takes the
// auto-merge label off a task carrying it as its trusted creator made it,
// and changes nothing on one without it.
func TestCommandCancelMergeWhenGreen(t *testing.T) {
	off := router()
	off.Config.Policy.AutoMergeLabelCreator = ""
	noLabel := router()
	noLabel.Config.Policy.AutoMergeLabel = ""
	byOwner := func() *event.Task {
		tk := inBucket("Review", []string{"auto-merge"}, "claude-opus")
		tk.LabelCreators = map[string][]string{"auto-merge": {"eric"}}
		return tk
	}
	byOther := inBucket("Review", []string{"auto-merge"}, "claude-opus")
	byOther.LabelCreators = map[string][]string{"auto-merge": {"gordon"}}
	done := byOwner()
	done.Done = true
	cases := []struct {
		name    string
		r       route.Router
		tk      *event.Task
		outcome route.Outcome
		reason  string
		actions []string
	}{
		{"removes the trusted label", router(), byOwner(), route.Act, "", []string{"remove-label:vikunja/task/5:auto-merge"}},
		{"another creator's label is off already", router(), byOther, route.Duplicate, route.ReasonAutoMergeUnset, nil},
		{"already off", router(), inBucket("Review", nil, "claude-opus"), route.Duplicate, route.ReasonAutoMergeUnset, nil},
		{"done", router(), done, route.Ignore, route.ReasonTaskDone, nil},
		{"not configured", off, byOwner(), route.Ignore, route.ReasonAutoMergeOff, nil},
		{"no label configured", noLabel, byOwner(), route.Ignore, route.ReasonAutoMergeOff, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, fd := decideCmd(t, c.r, event.Command{Name: event.CommandCancelMergeWhenGreen}, route.State{Task: c.tk}, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if got := keys(fd.Actions); !slices.Equal(got, nonNil(c.actions)) {
				t.Errorf("actions %v, want %v", got, c.actions)
			}
		})
	}
}

func TestCommandSetRelation(t *testing.T) {
	related := func(rels event.Relations) *event.Task {
		tk := inBucket("To-Do", nil)
		tk.Relations = rels
		return tk
	}
	seven := []event.Related{{ID: 7}}
	cases := []struct {
		name    string
		rel     event.CommandRelation
		tk      *event.Task
		outcome route.Outcome
		reason  string
		want    action.Action
	}{
		{"adds a blocker", event.CommandRelation{Kind: event.RelationBlockedBy, Other: 7}, related(event.Relations{}),
			route.Act, "", action.Action{Key: "set-relation:vikunja/task/5:blocked:7", Kind: action.SetRelation,
				Target: "vikunja/task/5", Value: "blocked:7"}},
		{"adds a parent", event.CommandRelation{Kind: event.RelationParent, Other: 7}, related(event.Relations{Related: seven}),
			route.Act, "", action.Action{Key: "set-relation:vikunja/task/5:parenttask:7", Kind: action.SetRelation,
				Target: "vikunja/task/5", Value: "parenttask:7"}},
		{"removes a related task", event.CommandRelation{Kind: event.RelationRelated, Other: 7, Remove: true},
			related(event.Relations{Related: seven}), route.Act, "", action.Action{Key: "set-relation:vikunja/task/5:related:7:remove",
				Kind: action.SetRelation, Target: "vikunja/task/5", Value: "related:7", Detail: route.DetailRemove}},
		{"parent set", event.CommandRelation{Kind: event.RelationParent, Other: 7}, related(event.Relations{Parents: seven}),
			route.Duplicate, route.ReasonRelationSet, action.Action{}},
		{"subtask set", event.CommandRelation{Kind: event.RelationSubtask, Other: 7}, related(event.Relations{Subtasks: seven}),
			route.Duplicate, route.ReasonRelationSet, action.Action{}},
		{"blocker set", event.CommandRelation{Kind: event.RelationBlockedBy, Other: 7}, related(event.Relations{BlockedBy: seven}),
			route.Duplicate, route.ReasonRelationSet, action.Action{}},
		{"blocking set", event.CommandRelation{Kind: event.RelationBlocking, Other: 7}, related(event.Relations{Blocking: seven}),
			route.Duplicate, route.ReasonRelationSet, action.Action{}},
		{"related set", event.CommandRelation{Kind: event.RelationRelated, Other: 7}, related(event.Relations{Related: seven}),
			route.Duplicate, route.ReasonRelationSet, action.Action{}},
		{"removal of an absent relation", event.CommandRelation{Kind: event.RelationBlocking, Other: 7, Remove: true},
			related(event.Relations{BlockedBy: seven}), route.Duplicate, route.ReasonRelationSet, action.Action{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rel := c.rel
			_, fd := decideCmd(t, router(), event.Command{Name: event.CommandSetRelation, Relation: &rel},
				route.State{Task: c.tk}, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			var want []action.Action
			if c.want.Key != "" {
				want = []action.Action{c.want}
			}
			if !slices.Equal(fd.Actions, want) {
				t.Errorf("actions %+v, want %+v", fd.Actions, want)
			}
		})
	}
}

// TestCommandSetRelationRefusesACycle: a parent or a blocker that would
// close a cycle is refused, from the fresh task's own relations (it
// already stands the other way) or from Gordon's stored ones; a related
// task and a removal close none.
func TestCommandSetRelationRefusesACycle(t *testing.T) {
	seven := []event.Related{{ID: 7}}
	yes, no := true, false
	cases := []struct {
		name    string
		rel     event.CommandRelation
		rels    event.Relations
		stored  *bool
		outcome route.Outcome
		reason  string
	}{
		{"its subtask as its parent", event.CommandRelation{Kind: event.RelationParent, Other: 7},
			event.Relations{Subtasks: seven}, &no, route.Ignore, route.ReasonRelationCycle},
		{"its parent as its subtask", event.CommandRelation{Kind: event.RelationSubtask, Other: 7},
			event.Relations{Parents: seven}, &no, route.Ignore, route.ReasonRelationCycle},
		{"a task it blocks as its blocker", event.CommandRelation{Kind: event.RelationBlockedBy, Other: 7},
			event.Relations{Blocking: seven}, &no, route.Ignore, route.ReasonRelationCycle},
		{"its blocker as a task it blocks", event.CommandRelation{Kind: event.RelationBlocking, Other: 7},
			event.Relations{BlockedBy: seven}, &no, route.Ignore, route.ReasonRelationCycle},
		{"a blocker that waits for it further away", event.CommandRelation{Kind: event.RelationBlockedBy, Other: 7},
			event.Relations{}, &yes, route.Ignore, route.ReasonRelationCycle},
		{"a parent among its descendants", event.CommandRelation{Kind: event.RelationParent, Other: 7},
			event.Relations{}, &yes, route.Ignore, route.ReasonRelationCycle},
		{"no path back", event.CommandRelation{Kind: event.RelationBlockedBy, Other: 7}, event.Relations{}, &no, route.Act, ""},
		{"paths unread", event.CommandRelation{Kind: event.RelationBlockedBy, Other: 7}, event.Relations{}, nil, route.Act, ""},
		{"a related task it blocks", event.CommandRelation{Kind: event.RelationRelated, Other: 7},
			event.Relations{Blocking: seven}, &yes, route.Act, ""},
		{"a removal", event.CommandRelation{Kind: event.RelationBlockedBy, Other: 7, Remove: true},
			event.Relations{BlockedBy: seven, Blocking: seven}, &yes, route.Act, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tk, rel := inBucket("To-Do", nil), c.rel
			tk.Relations = c.rels
			_, fd := decideCmd(t, router(), event.Command{Name: event.CommandSetRelation, Relation: &rel},
				route.State{Task: tk, RelationCycle: c.stored}, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if (len(fd.Actions) == 1) != (c.outcome == route.Act) {
				t.Errorf("actions %+v for outcome %s", fd.Actions, c.outcome)
			}
		})
	}
}

// TestRelationEdge: the edge a set-relation adds, as Gordon stores it,
// and the cycle read only such a command asks for.
func TestRelationEdge(t *testing.T) {
	rel := func(kind event.RelationKind, remove bool) event.Command {
		return event.Command{Key: "k", Task: 5, Name: event.CommandSetRelation,
			Relation: &event.CommandRelation{Kind: kind, Other: 7, Remove: remove}}
	}
	cases := []struct {
		name string
		c    event.Command
		want route.Edge
		ok   bool
	}{
		{"parent", rel(event.RelationParent, false), route.Edge{Kind: event.RelationParent, From: 5, To: 7}, true},
		{"subtask", rel(event.RelationSubtask, false), route.Edge{Kind: event.RelationParent, From: 7, To: 5}, true},
		{"blocked by", rel(event.RelationBlockedBy, false), route.Edge{Kind: event.RelationBlockedBy, From: 5, To: 7}, true},
		{"blocking", rel(event.RelationBlocking, false), route.Edge{Kind: event.RelationBlockedBy, From: 7, To: 5}, true},
		{"related", rel(event.RelationRelated, false), route.Edge{}, false},
		{"a removal", rel(event.RelationBlockedBy, true), route.Edge{}, false},
		{"another command", event.Command{Key: "k", Task: 5, Name: event.CommandClose}, route.Edge{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := route.RelationEdge(c.c)
			if got != c.want || ok != c.ok {
				t.Errorf("edge %+v, %v; want %+v, %v", got, ok, c.want, c.ok)
			}
			ev := event.Event{Source: event.SourceCommand, Kind: event.CommandTask, Command: &c.c,
				Vikunja: &event.Vikunja{Task: event.Task{ID: 5}}}
			if reads := router().Reads(ev); reads.RelationCycle != c.ok || reads.Task != 5 {
				t.Errorf("reads %+v, want the task and the cycle read %v", reads, c.ok)
			}
		})
	}
}
