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

func TestCommandReReviewFromAComment(t *testing.T) {
	open := event.PullRequest{Repository: "sperano/sillage", Number: 12, State: "open", HeadSHA: "0123456789abcdef0123456789abcdef01234567"}
	st := route.State{Task: inBucket("Review", nil, "claude-opus"), PullRequest: &open}
	d := router().Decide(comment(t, task(5, 136, nil), 9, "<p>/gordon re-review</p>", "eric"), st, replay.Ledger{})
	fd := family(t, d)
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if got, want := keys(fd.Actions), []string{"react:vikunja/comment/9:eyes"}; !slices.Equal(got, want) {
		t.Errorf("actions %v, want %v", got, want)
	}
	if len(d.Reviews) != 1 || d.Reviews[0].GUID != "gordon-command/vikunja/comment/9" {
		t.Errorf("reviews %+v, want one keyed by the comment's request", d.Reviews)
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
		{"adds a parent", event.CommandRelation{Kind: event.RelationParent, Other: 7}, related(event.Relations{Subtasks: seven}),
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
