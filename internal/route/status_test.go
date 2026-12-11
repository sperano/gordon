package route_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

func TestStatusLabel(t *testing.T) {
	if got := route.StatusLabel(route.StatusWaitingOnYou); got != "gordon:waiting_on_you" {
		t.Fatalf("StatusLabel = %q, want gordon:waiting_on_you", got)
	}
	for title, want := range map[string]bool{"gordon:running": true, "gordon:waiting_on_you": true,
		"gordon:ready_to_merge": true, "gordon:wont_do": true, "gordon:": false, "gordon:urgent": false,
		"gordon": false, "in progress": false, "kelos:gordon:running": false} {
		if got := route.IsStatusLabel(title); got != want {
			t.Errorf("IsStatusLabel(%q) = %v, want %v", title, got, want)
		}
	}
}

func TestProjected(t *testing.T) {
	for _, c := range []struct {
		name   string
		labels []string
		want   bool
	}{
		{"alone", []string{"gordon:running"}, true},
		{"beside other labels", []string{"in progress", "gordon:running", "chain"}, true},
		{"missing", []string{"in progress"}, false},
		{"none", nil, false},
		{"another status", []string{"gordon:backlog"}, false},
		{"beside another status", []string{"gordon:running", "gordon:backlog"}, false},
		{"beside a gordon: label of no status", []string{"gordon:running", "gordon:urgent"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := route.Projected(event.Task{Labels: c.labels}, route.StatusRunning); got != c.want {
				t.Fatalf("Projected = %v, want %v", got, c.want)
			}
		})
	}
}

func TestShown(t *testing.T) {
	for _, c := range []struct {
		name   string
		labels []string
		want   string
	}{
		{"none", []string{"in progress"}, ""},
		{"one", []string{"in progress", "gordon:review"}, route.StatusReview},
		{"beside a gordon: label of no status", []string{"gordon:urgent", "gordon:running"}, route.StatusRunning},
		{"several", []string{"gordon:running", "gordon:backlog"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := route.Shown(event.Task{Labels: c.labels}); got != c.want {
				t.Fatalf("Shown = %q, want %q", got, c.want)
			}
		})
	}
}

func expectChange(t *testing.T, got, want *route.StatusChange) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("status change %+v, want %+v", got, want)
	}
}

// sillageSeed is task 5's row seed, a task of project sillage (136).
var sillageSeed = &route.TaskSeed{Project: "sillage", Title: "T", Mode: profile.ModeImplement}

var (
	openStatuses      = []string{"backlog", "queued", "running", "waiting_on_you", "review", "ready_to_merge"}
	closeableStatuses = append(slices.Clone(openStatuses), "done")
)

// TestTaskUpdatedStatus: every update of a configured task carries its
// card; a done task closes, as won't do with the Won't Do label, seeding
// the row of a task the sync has not seen; an update that moves nothing
// changes no status.
func TestTaskUpdatedStatus(t *testing.T) {
	r := router()
	for _, c := range []struct {
		name   string
		fresh  *event.Task
		card   *route.Card
		change *route.StatusChange
	}{
		{"running, unshown", &event.Task{ID: 5, ProjectID: 136, Title: "T", Labels: []string{"in progress"}},
			&route.Card{TaskID: 5}, nil},
		{"shown", &event.Task{ID: 5, ProjectID: 136, Title: "T", Labels: []string{"in progress", "gordon:running"}},
			&route.Card{TaskID: 5, Shown: "running"}, nil},
		{"done", &event.Task{ID: 5, ProjectID: 136, Title: "T", Done: true, Labels: []string{"gordon:running"}},
			&route.Card{TaskID: 5, Shown: "running"},
			&route.StatusChange{TaskID: 5, Status: "done", From: openStatuses, Seed: sillageSeed}},
		{"won't do", &event.Task{ID: 5, ProjectID: 136, Title: "T", Done: true, Labels: []string{route.WontDoLabel}},
			&route.Card{TaskID: 5},
			&route.StatusChange{TaskID: 5, Status: "wont_do", From: closeableStatuses, Seed: sillageSeed}},
		// The label alone closes nothing: the task must be done too.
		{"won't do label, open", &event.Task{ID: 5, ProjectID: 136, Title: "T", Labels: []string{route.WontDoLabel}},
			&route.Card{TaskID: 5}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := r.Decide(updated(t, task(5, 136, nil, "claude-opus")), route.State{Task: c.fresh}, replay.Ledger{})
			if !reflect.DeepEqual(d.Card, c.card) {
				t.Fatalf("card %+v, want %+v", d.Card, c.card)
			}
			expectChange(t, d.StatusChange, c.change)
			if d.Projection != nil {
				t.Fatalf("router queued a projection %+v: the store does", *d.Projection)
			}
		})
	}
}

// TestUnconfiguredTaskHasNoStatus: a task of no configured project has
// no card nor status change, nor has a task the state could not read.
func TestUnconfiguredTaskHasNoStatus(t *testing.T) {
	r := router()
	other := r.Decide(updated(t, task(5, 999, nil)), route.State{Task: &event.Task{ID: 5, ProjectID: 999, Done: true}}, replay.Ledger{})
	unread := r.Decide(updated(t, task(5, 136, nil)), route.State{}, replay.Ledger{})
	for name, d := range map[string]route.Decision{"unconfigured": other, "unread": unread} {
		if d.Card != nil || d.StatusChange != nil {
			t.Errorf("%s: card %+v, change %+v, want none", name, d.Card, d.StatusChange)
		}
	}
}

// TestCommandStatus: a close makes the task won't do at once, a cancel
// puts it back in the backlog, a start that dispatched makes it running
// and one waiting for its blockers queued, a chain parent's start
// running; a refused command changes nothing.
func TestCommandStatus(t *testing.T) {
	r := router()
	open := inBucket("Doing", nil, "claude-opus")
	open.Title = "T"
	d, _ := decideCmd(t, r, event.Command{Name: event.CommandClose}, route.State{Task: open}, replay.Ledger{})
	expectChange(t, d.StatusChange, &route.StatusChange{TaskID: 5, Status: "wont_do", From: closeableStatuses, Seed: sillageSeed})
	done := inBucket("Done", nil, "claude-opus")
	done.Done = true
	d, _ = decideCmd(t, r, event.Command{Name: event.CommandClose}, route.State{Task: done}, replay.Ledger{})
	expectChange(t, d.StatusChange, nil)
	led := replay.Ledger{Runs: []route.RunRecord{liveRun}}
	d, fd := decideCmd(t, r, event.Command{Name: event.CommandCancel}, route.State{Task: open}, led)
	if fd.Outcome != route.Act {
		t.Fatalf("cancel %s %s, want act", fd.Outcome, fd.Reason)
	}
	expectChange(t, d.StatusChange, &route.StatusChange{TaskID: 5, Status: "backlog", From: route.OpenStatuses, Seed: sillageSeed})
	d, _ = decideCmd(t, r, event.Command{Name: event.CommandCancel}, route.State{Task: open}, replay.Ledger{})
	expectChange(t, d.StatusChange, nil)

	d, _ = decideCmd(t, r, event.Command{Name: event.CommandStart}, route.State{Task: open}, replay.Ledger{})
	expectChange(t, d.StatusChange, &route.StatusChange{TaskID: 5, Status: "running", Seed: sillageSeed})
	blocked := *open
	blocked.Relations.BlockedBy = []event.Related{{ID: 7, ProjectID: 136}}
	d, _ = decideCmd(t, r, event.Command{Name: event.CommandStart}, route.State{Task: &blocked}, replay.Ledger{})
	expectChange(t, d.StatusChange, &route.StatusChange{TaskID: 5, Status: "queued", Seed: sillageSeed})
	chain := inBucket("To-Do", []string{"chain"}, "claude-opus")
	chain.Title = "T"
	d, _ = decideCmd(t, r, event.Command{Name: event.CommandStart}, route.State{Task: chain}, replay.Ledger{})
	expectChange(t, d.StatusChange, &route.StatusChange{TaskID: 5, Status: "running", Seed: sillageSeed})
	d, _ = decideCmd(t, r, event.Command{Name: event.CommandStart}, route.State{Task: open}, rowStatus(route.StatusRunning))
	expectChange(t, d.StatusChange, nil)
}

// TestFollowUpStatus: a follow-up run started on a task makes it running,
// in review or ready to merge included, unless it is running (a closed row is a reopened task's,
// opened again); an unanswered request changes nothing.
func TestFollowUpStatus(t *testing.T) {
	r := router()
	waiting := fresh(5, 136, []string{"action-needed"}, "claude-opus")
	waiting.Title = "T"
	d := r.Decide(comment(t, task(5, 136, nil, "claude-opus"), 9, "<p>/gordon fix it</p>", "eric"),
		route.State{Task: waiting}, replay.Ledger{})
	expect(t, d, route.Dispatch, "")
	expectChange(t, d.StatusChange, &route.StatusChange{TaskID: 5, Status: "running",
		From: []string{"backlog", "queued", "waiting_on_you", "review", "ready_to_merge", "done", "wont_do"},
		Seed: sillageSeed})
	d = r.Decide(comment(t, task(5, 136, nil, "claude-opus"), 9, "<p>/gordon fix it</p>", "eric"),
		route.State{Task: &event.Task{ID: 5, ProjectID: 136, Done: true}}, replay.Ledger{})
	if d.Outcome == route.Dispatch {
		t.Fatalf("follow-up on a done task dispatched")
	}
	expectChange(t, d.StatusChange, nil)
}

// TestTaskLinkStatus: an agent PR opened puts its task in review; merged
// (by the delivery or the fresh PR), done, or waiting on the owner's go
// when the task declared post-merge steps; closed unmerged, the review
// is over; a done task changes nothing.
func TestTaskLinkStatus(t *testing.T) {
	r := router()
	open := prOpts{action: "opened", author: "sperano", head: "kelos/vikunja-5"}
	closed := prOpts{action: "closed", author: "sperano", head: "kelos/vikunja-5"}
	mergedClose := prOpts{action: "closed", merged: true, author: "sperano", head: "kelos/vikunja-5"}
	shut := &event.PullRequest{Repository: repo, Number: 4, State: "closed"}
	merged := &event.PullRequest{Repository: repo, Number: 4, State: "closed", Merged: true,
		MergeSHA: "0123456789abcdef0123456789abcdef01234567"}
	tk := &event.Task{ID: 5, Labels: []string{"in progress"}}
	steps := &route.Steps{Declared: []profile.Step{{Recipe: "dns"}}}
	for _, c := range []struct {
		name string
		o    prOpts
		st   route.State
		want *route.StatusChange
	}{
		{"opened", open, route.State{PullRequest: openPR(), Task: tk},
			&route.StatusChange{TaskID: 5, Status: "review", From: []string{"backlog", "queued", "running", "waiting_on_you"}}},
		{"opened on a done task", open, route.State{PullRequest: openPR(), Task: &event.Task{ID: 5, Done: true}}, nil},
		{"closed unmerged", closed, route.State{PullRequest: shut, Task: tk},
			&route.StatusChange{TaskID: 5, Status: "waiting_on_you", From: []string{"review", "ready_to_merge"}}},
		{"merged since", closed, route.State{PullRequest: merged, Task: tk},
			&route.StatusChange{TaskID: 5, Status: "done", From: openStatuses}},
		// The delivery's merged flag alone is a merge, though the fresh
		// pull request read does not say merged yet.
		{"merged by the delivery", mergedClose, route.State{PullRequest: shut, Task: tk},
			&route.StatusChange{TaskID: 5, Status: "done", From: openStatuses}},
		{"merged with steps", closed, route.State{PullRequest: merged, Task: tk, Steps: steps},
			&route.StatusChange{TaskID: 5, Status: "waiting_on_you", From: openStatuses}},
		{"unread task", open, route.State{PullRequest: openPR()}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := r.Decide(prEvent(t, c.o), c.st, replay.Ledger{})
			expectChange(t, d.StatusChange, c.want)
		})
	}
}
