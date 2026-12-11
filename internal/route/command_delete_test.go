package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// deleteCmd is a delete command.
var deleteCmd = event.Command{Name: event.CommandDelete}

// deletedPR is task 5's open agent pull request.
var deletedPR = &event.PullRequest{Repository: "sperano/sillage", Number: 3, State: event.PullRequestOpen}

// TestCommandDelete: a delete cancels the live runs, closes the open pull
// request once they are, closes an open task as won't do after them, and
// marks the row deleted; each write but the cancel is keyed by the command.
func TestCommandDelete(t *testing.T) {
	label, done := "add-label:vikunja/task/5:Won't Do:"+cmdKey, "mark-done:vikunja/task/5:"+cmdKey
	closePR := "close-pull-request:github/sperano/sillage/pull/3:" + cmdKey
	for _, c := range []struct {
		name  string
		task  *event.Task
		pr    *event.PullRequest
		led   replay.Ledger
		keys  []string
		after map[string]string
	}{
		{"an idle open task", inBucket("To-Do", nil), nil, replay.Ledger{}, []string{label, done},
			map[string]string{label: "", done: label}},
		{"a live run and an open pull request", inBucket("Doing", nil, "claude-opus"), deletedPR,
			replay.Ledger{Runs: []route.RunRecord{liveRun}}, []string{"cancel-run:vikunja/task/5", closePR, label, done},
			map[string]string{closePR: "cancel-run:vikunja/task/5", label: "cancel-run:vikunja/task/5", done: label}},
		{"an open pull request, no run", inBucket("Review", nil, "claude-opus"), deletedPR, replay.Ledger{},
			[]string{closePR, label, done}, map[string]string{closePR: "", label: "", done: label}},
		{"a closed pull request", inBucket("To-Do", nil), &event.PullRequest{Repository: "sperano/sillage", Number: 3,
			State: "closed"}, replay.Ledger{}, []string{label, done}, map[string]string{label: "", done: label}},
		{"a done task", &event.Task{ID: 5, ProjectID: 136, Done: true}, nil, replay.Ledger{}, nil, nil},
		{"a done task with an open pull request", &event.Task{ID: 5, ProjectID: 136, Done: true}, deletedPR,
			replay.Ledger{}, []string{closePR}, map[string]string{closePR: ""}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), deleteCmd, route.State{Task: c.task, PullRequest: c.pr}, c.led)
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			if got := keys(fd.Actions); !slices.Equal(got, c.keys) {
				t.Fatalf("actions %v, want %v", got, c.keys)
			}
			for _, a := range fd.Actions {
				if want, ok := c.after[a.Key]; ok && a.After != want {
					t.Errorf("%s waits for %q, want %q", a.Key, a.After, want)
				}
			}
			if d.StatusChange == nil || !d.StatusChange.Delete || d.StatusChange.Status != route.StatusWontDo ||
				!slices.Equal(d.StatusChange.From, route.OpenStatuses) {
				t.Errorf("status change %+v, want won't do from an open status, and deleted", d.StatusChange)
			}
		})
	}
}

// TestCommandDeleteTwice: a delete of a task deleted already writes
// nothing and changes no status.
func TestCommandDeleteTwice(t *testing.T) {
	d, fd := decideCmd(t, router(), deleteCmd, route.State{Task: inBucket("To-Do", nil), PullRequest: deletedPR},
		replay.Ledger{Deleted: []int64{5}, Runs: []route.RunRecord{liveRun}})
	expectFamily(t, fd, run.TaskCommand, route.Duplicate, route.ReasonTaskDeleted)
	if len(fd.Actions) != 0 || d.StatusChange != nil {
		t.Errorf("decision %+v writes", d)
	}
}

// TestCommandDeleteArchived: an archived task, read-only, is refused.
func TestCommandDeleteArchived(t *testing.T) {
	d, fd := decideCmd(t, router(), deleteCmd, route.State{Task: inBucket("To-Do", nil)}, replay.Ledger{Archived: []int64{5}})
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonTaskArchived)
	if len(fd.Actions) != 0 || d.StatusChange != nil {
		t.Errorf("decision %+v writes", d)
	}
}

// TestCommandDeleteReads: a delete reads the task's linked pull request,
// which it closes when open.
func TestCommandDeleteReads(t *testing.T) {
	ev, err := event.Parse(cmd(t, deleteCmd))
	if err != nil {
		t.Fatal(err)
	}
	want := route.Reads{Task: 5, OwnerRequest: true, TaskPullRequest: true}
	if got := router().Reads(ev); got != want {
		t.Errorf("delete reads %+v, want %+v", got, want)
	}
}
