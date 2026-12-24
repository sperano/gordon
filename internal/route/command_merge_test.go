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

// mergeHead is the head the merge tests' pull request is on.
const mergeHead = "0123456789abcdef0123456789abcdef01234567"

// mergeReady is the ready-to-merge notice Gordon recorded on task 5
// for sperano/sillage#12 at head sha.
func mergeReady(sha string) event.TaskComment {
	h := notice.Head{Repo: "sperano/sillage", Number: 12, SHA: sha}
	return recordedNotice(7, action.Task(5), notice.Ready, h.Detail(), notice.ReadyText(h))
}

// TestCommandMerge: a merge merges the task's open pull request, pinned
// to its fresh head, once the task is ready to merge and that head was
// announced ready; it is refused on a task done, one whose auto merge is
// on, without an open, ready pull request, or on a head pushed since.
func TestCommandMerge(t *testing.T) {
	open := event.PullRequest{Repository: "sperano/sillage", Number: 12, State: "open", HeadRef: "kelos/task-5",
		HeadSHA: mergeHead, Author: "sperano"}
	closed, draft := open, open
	closed.State, draft.Draft = "closed", true
	autoMerge := openTask([]string{"auto-merge"}, "claude-opus")
	autoMerge.LabelCreators = map[string][]string{"auto-merge": {"eric"}}
	otherLabel := openTask([]string{"auto-merge"}, "claude-opus")
	otherLabel.LabelCreators = map[string][]string{"auto-merge": {"gordon"}}
	ready := []event.TaskComment{mergeReady(mergeHead)}
	status := func(s string) replay.Ledger {
		return replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 5, Status: s}}}
	}
	want := "merge-now:github/sperano/sillage/pull/12:" + mergeHead
	cases := []struct {
		name     string
		tk       *event.Task
		pr       *event.PullRequest
		comments []event.TaskComment
		led      replay.Ledger
		outcome  route.Outcome
		reason   string
		actions  []string
	}{
		{"merges the ready head", openTask(nil, "claude-opus"), &open, ready, status(route.StatusReadyToMerge), route.Act, "",
			[]string{want}},
		{"another creator's label is no auto merge", otherLabel, &open, ready, status(route.StatusReadyToMerge), route.Act, "",
			[]string{want}},
		{"done", &event.Task{ID: 5, ProjectID: 136, Done: true}, &open, ready, status(route.StatusReadyToMerge),
			route.Ignore, route.ReasonTaskDone, nil},
		{"auto merge on", autoMerge, &open, ready, status(route.StatusReadyToMerge), route.Ignore,
			route.ReasonAutoMergeSet, nil},
		{"no pull request", openTask(nil, "claude-opus"), nil, ready, status(route.StatusReadyToMerge), route.Ignore,
			route.ReasonNoPullRequest, nil},
		{"closed", openTask(nil, "claude-opus"), &closed, ready, status(route.StatusReadyToMerge), route.Ignore,
			route.ReasonPullRequestClosed, nil},
		{"draft", openTask(nil, "claude-opus"), &draft, ready, status(route.StatusReadyToMerge), route.Ignore,
			route.ReasonDraft, nil},
		{"in review", openTask(nil, "claude-opus"), &open, ready, status(route.StatusReview), route.Ignore,
			route.ReasonNotReadyToMerge, nil},
		{"no ready notice", openTask(nil, "claude-opus"), &open, nil, status(route.StatusReadyToMerge), route.Ignore,
			route.ReasonNotReadyToMerge, nil},
		{"pushed since the notice", openTask(nil, "claude-opus"), &open, []event.TaskComment{mergeReady("fedcba98")},
			status(route.StatusReadyToMerge), route.Ignore, route.ReasonNotReadyToMerge, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := route.State{Task: c.tk, PullRequest: c.pr, Comments: c.comments}
			_, fd := decideCmd(t, router(), event.Command{Name: event.CommandMerge}, st, c.led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if got := keys(fd.Actions); !slices.Equal(got, nonNil(c.actions)) {
				t.Errorf("actions %v, want %v", got, c.actions)
			}
			if len(fd.Actions) == 1 && fd.Actions[0].Detail != "5" {
				t.Errorf("detail %q, want the task a refusal is reported on", fd.Actions[0].Detail)
			}
		})
	}
}

// TestCommandMergeWithoutAutoMergeConfigured: with no auto-merge label
// configured, no task has auto merge on, so a ready task merges.
func TestCommandMergeWithoutAutoMergeConfigured(t *testing.T) {
	r := router()
	r.Config.Policy.AutoMergeLabelCreator = ""
	tk := openTask([]string{"auto-merge"}, "claude-opus")
	tk.LabelCreators = map[string][]string{"auto-merge": {"eric"}}
	pr := event.PullRequest{Repository: "sperano/sillage", Number: 12, State: "open", HeadRef: "kelos/task-5",
		HeadSHA: mergeHead, Author: "sperano"}
	st := route.State{Task: tk, PullRequest: &pr, Comments: []event.TaskComment{mergeReady(mergeHead)}}
	led := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 5, Status: route.StatusReadyToMerge}}}
	_, fd := decideCmd(t, r, event.Command{Name: event.CommandMerge}, st, led)
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if got := keys(fd.Actions); !slices.Equal(got, []string{"merge-now:github/sperano/sillage/pull/12:" + mergeHead}) {
		t.Errorf("actions %v", got)
	}
}
