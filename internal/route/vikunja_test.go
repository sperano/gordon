package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

func task(id, project int64, labels []string, assignees ...string) map[string]any {
	ls, as := []map[string]any{}, []map[string]any{}
	for _, l := range labels {
		ls = append(ls, map[string]any{"title": l})
	}
	for _, a := range assignees {
		as = append(as, map[string]any{"username": a})
	}
	return map[string]any{"id": id, "project_id": project, "labels": ls, "assignees": as}
}

func fresh(id, project int64, labels []string, assignees ...string) *event.Task {
	return &event.Task{ID: id, ProjectID: project, Labels: labels, Assignees: assignees, Buckets: []string{"Doing"}}
}

func updated(t *testing.T, tk map[string]any) event.Delivery {
	return signed(t, event.SourceVikunja, nil, map[string]any{"event_name": "task.updated", "data": map[string]any{"task": tk}})
}

func created(t *testing.T, tk map[string]any) event.Delivery {
	return signed(t, event.SourceVikunja, nil, map[string]any{"event_name": "task.created", "data": map[string]any{"task": tk}})
}

func comment(t *testing.T, tk map[string]any, id int64, text, doer string) event.Delivery {
	return signed(t, event.SourceVikunja, nil, map[string]any{"event_name": "task.comment.created",
		"data": map[string]any{"task": tk, "comment": map[string]any{"id": id, "comment": text}, "doer": map[string]any{"username": doer}}})
}

func TestTaskUpdatedEligibility(t *testing.T) {
	r := router()
	cases := []struct {
		name    string
		sent    []string
		now     []string
		status  string
		family  run.Family
		outcome route.Outcome
		reason  string
	}{
		{"chain parent", []string{"chain"}, []string{"chain"}, "", run.TaskImplement, route.Ignore, route.ReasonChain},
		{"chain discuss", []string{"chain", "discuss"}, []string{"chain", "discuss"}, "", run.TaskDiscuss, route.Dispatch, ""},
		{"the in-progress label is not read", []string{"in progress"}, []string{"in progress"}, route.StatusBacklog,
			run.TaskImplement, route.Dispatch, ""},
		{"running", nil, nil, route.StatusRunning, run.TaskImplement, route.Ignore, route.ReasonInProgress},
		{"in review", nil, nil, route.StatusReview, run.TaskImplement, route.Ignore, route.ReasonInProgress},
		{"waiting on the owner", nil, nil, route.StatusWaitingOnYou, run.TaskImplement, route.Ignore, route.ReasonInProgress},
		{"queued", nil, nil, route.StatusQueued, run.TaskImplement, route.Dispatch, ""},
		{"reopened", nil, nil, route.StatusDone, run.TaskImplement, route.Dispatch, ""},
		{"no-agent", []string{"no-agent"}, []string{"no-agent"}, "", run.TaskImplement, route.Ignore, route.ReasonNoAgentLabel},
		{"no-agent since", nil, []string{"no-agent"}, "", run.TaskImplement, route.Stale, route.ReasonNoAgentLabel},
	}
	for _, c := range cases {
		led := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 5, Status: c.status}}}
		d := r.DecideAuthenticated(updated(t, task(5, 136, c.sent, "claude-opus")), route.State{Task: fresh(5, 136, c.now, "claude-opus")}, led)
		// The agent family comes first; a chain parent adds its chain's.
		t.Run(c.name, func(t *testing.T) {
			if len(d.Families) == 0 {
				t.Fatalf("no family decided: %+v", d)
			}
			expectFamily(t, d.Families[0], c.family, c.outcome, c.reason)
		})
	}
	retry := r.DecideAuthenticated(updated(t, task(5, 136, nil, "claude-opus")), route.State{}, replay.Ledger{})
	expect(t, retry, route.Retry, route.ReasonStateUnavailable)
}

// TestOnlyAMoveIntoDoingStarts: a card's update starts its run only when
// the card moved into Doing, or while its row is queued with blockers (a
// start waiting for them; a queued task without blockers waits for its
// limit restart); a card dragged back to the backlog starts nothing.
func TestOnlyAMoveIntoDoingStarts(t *testing.T) {
	r := router()
	inDoing := []route.DoingMark{{TaskID: 5, Entry: 1, InDoing: true}}
	out := []route.DoingMark{{TaskID: 5, Entry: 1}}
	backlog := &event.Task{ID: 5, ProjectID: 136, Assignees: []string{"claude-opus"}, Buckets: []string{"To-Do"}}
	doneBlocker := event.Relations{BlockedBy: []event.Related{{ID: 7, ProjectID: 136, Done: true}}}
	waitingInDoing := fresh(5, 136, nil, "claude-opus")
	waitingInDoing.Relations = doneBlocker
	waitingInBacklog := *backlog
	waitingInBacklog.Relations = doneBlocker
	queued := []replay.TaskStatus{{TaskID: 5, Status: route.StatusQueued}}
	cases := []struct {
		name    string
		tk      *event.Task
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"entered", fresh(5, 136, nil, "claude-opus"), replay.Ledger{Doing: out}, route.Dispatch, ""},
		{"stayed in Doing", fresh(5, 136, nil, "claude-opus"), replay.Ledger{Doing: inDoing}, route.Ignore, route.ReasonStayedInDoing},
		{"stayed in Doing without an agent", fresh(5, 136, nil), replay.Ledger{Doing: inDoing}, route.Ignore, route.ReasonStayedInDoing},
		{"stayed in Doing, waiting for its blockers", waitingInDoing, replay.Ledger{Doing: inDoing, Tasks: queued}, route.Dispatch, ""},
		{"stayed in Doing, queued without blockers", fresh(5, 136, nil, "claude-opus"), replay.Ledger{Doing: inDoing, Tasks: queued},
			route.Ignore, route.ReasonStayedInDoing},
		{"in the backlog", backlog, replay.Ledger{}, route.Ignore, route.ReasonNotInDoing},
		{"in the backlog, waiting for its blockers", &waitingInBacklog, replay.Ledger{Doing: out, Tasks: queued}, route.Dispatch, ""},
		{"dragged back, waiting for its blockers", &waitingInBacklog, replay.Ledger{Doing: inDoing, Tasks: queued},
			route.Ignore, route.ReasonNotInDoing},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := r.DecideAuthenticated(updated(t, task(5, 136, nil, c.tk.Assignees...)), route.State{Task: c.tk}, c.led)
			expectFamily(t, d.Families[0], run.TaskImplement, c.outcome, c.reason)
		})
	}
}

// TestFreshProjectWins pins that a task moved since the delivery runs
// under its new project, and one moved out of the configured projects is
// stale; a do message runs under the fresh task's project, and is ignored
// on one moved out of them.
func TestFreshProjectWins(t *testing.T) {
	r := router()
	moved := r.DecideAuthenticated(updated(t, task(5, 136, nil, "claude-opus")), route.State{Task: fresh(5, 139, nil, "claude-opus")}, replay.Ledger{})
	fd := family(t, moved)
	if fd.Project != "lucarne" || len(fd.Runs) != 1 || fd.Runs[0].Name != "vik-5-lucarne-impl-opus" {
		t.Errorf("moved task: project %q runs %+v", fd.Project, fd.Runs)
	}
	gone := r.DecideAuthenticated(updated(t, task(5, 136, nil, "claude-opus")), route.State{Task: fresh(5, 99, nil, "claude-opus")}, replay.Ledger{})
	expect(t, gone, route.Stale, route.ReasonProjectNotConfigured)
	_, fd = decideDo(t, r, messageID, fresh(5, 139, nil, "claude-opus"), replay.Ledger{})
	if fd.Project != "lucarne" || len(fd.Runs) != 1 || fd.Runs[0].Name != "vik-5-lucarne-followup-msg42" {
		t.Errorf("do on a moved task: project %q runs %+v", fd.Project, fd.Runs)
	}
	do := cmd(t, event.Command{Name: event.CommandDo, Text: "go"})
	do.InboxID = messageID
	out := r.DecideAuthenticated(do, route.State{Task: fresh(5, 98, nil, "claude-opus")}, replay.Ledger{})
	expect(t, out, route.Ignore, route.ReasonProjectNotConfigured)
}

// TestDiscussRunDeduplicatesByItsOwnName: a discuss run that exists is
// not submitted again, and the task's implementation run does not hold
// it back.
func TestDiscussRunDeduplicatesByItsOwnName(t *testing.T) {
	r := router()
	discuss := []string{"discuss"}
	decide := func(name string) route.FamilyDecision {
		led := replay.Ledger{Runs: []route.RunRecord{{Name: name, Exists: true, Family: run.TaskDiscuss, TaskID: 5}}}
		return family(t, r.DecideAuthenticated(updated(t, task(5, 136, discuss, "claude-opus")),
			route.State{Task: fresh(5, 136, discuss, "claude-opus")}, led))
	}
	expectFamily(t, decide("vik-5-sillage-discuss-opus"), run.TaskDiscuss, route.Duplicate, route.ReasonRunExists)
	fd := decide("vik-5-sillage-impl-opus")
	expectFamily(t, fd, run.TaskDiscuss, route.Dispatch, "")
	if len(fd.Runs) != 1 || fd.Runs[0].Name != "vik-5-sillage-discuss-opus" {
		t.Fatalf("discuss runs %+v", fd.Runs)
	}
}
