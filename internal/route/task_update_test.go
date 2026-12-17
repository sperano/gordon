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
	return &event.Task{ID: id, GordonID: id, ProjectID: project, Labels: labels, Assignees: assignees}
}

// waitingStart is tk whose start waited for a blocker now done: with its
// row queued, an update starts it.
func waitingStart(tk *event.Task) *event.Task {
	tk.Relations.BlockedBy = append(tk.Relations.BlockedBy, event.Related{ID: 7, ProjectID: tk.ProjectID, Done: true})
	return tk
}

func updated(t *testing.T, tk map[string]any) event.Delivery {
	return signed(t, event.SourceTask, nil, map[string]any{"event_name": "task.updated", "data": map[string]any{"task": tk}})
}

func created(t *testing.T, tk map[string]any) event.Delivery {
	return signed(t, event.SourceTask, nil, map[string]any{"event_name": "task.created", "data": map[string]any{"task": tk}})
}

func comment(t *testing.T, tk map[string]any, id int64, text, doer string) event.Delivery {
	return signed(t, event.SourceTask, nil, map[string]any{"event_name": "task.comment.created",
		"data": map[string]any{"task": tk, "comment": map[string]any{"id": id, "comment": text}, "doer": map[string]any{"username": doer}}})
}

// TestTaskUpdatedEligibility pins what a start waiting for its blockers
// (its row queued, its blocker done) is judged by once they are done:
// the fresh task's labels and agent, never the in-progress label.
func TestTaskUpdatedEligibility(t *testing.T) {
	r := router()
	cases := []struct {
		name    string
		tk      *event.Task
		family  run.Family
		outcome route.Outcome
		reason  string
	}{
		{"chain parent", fresh(5, 136, []string{"chain"}, "claude-opus"), run.TaskImplement, route.Ignore, route.ReasonChain},
		{"chain discuss", fresh(5, 136, []string{"chain", "discuss"}, "claude-opus"), run.TaskDiscuss, route.Dispatch, ""},
		{"the in-progress label is not read", fresh(5, 136, []string{"in progress"}, "claude-opus"), run.TaskImplement,
			route.Dispatch, ""},
		{"no-agent", fresh(5, 136, []string{"no-agent"}, "claude-opus"), run.TaskImplement, route.Ignore, route.ReasonNoAgentLabel},
		{"no agent assigned", fresh(5, 136, nil), run.TaskImplement, route.Ignore, route.ReasonNoAgentAssignee},
		{"an assignee that is no agent", fresh(5, 136, nil, "eric"), run.TaskImplement, route.Ignore, route.ReasonNoAgentAssignee},
	}
	for _, c := range cases {
		d := r.DecideAuthenticated(updated(t, task(5, 136, nil)), route.State{Task: waitingStart(c.tk)}, rowStatus(route.StatusQueued))
		// The agent family comes first; a chain parent adds its chain's.
		t.Run(c.name, func(t *testing.T) {
			if len(d.Families) == 0 {
				t.Fatalf("no family decided: %+v", d)
			}
			expectFamily(t, d.Families[0], c.family, c.outcome, c.reason)
		})
	}
	done := waitingStart(fresh(5, 136, nil, "claude-opus"))
	done.Done = true
	expectFamily(t, family(t, r.DecideAuthenticated(updated(t, task(5, 136, nil)), route.State{Task: done}, replay.Ledger{})),
		run.TaskImplement, route.Ignore, route.ReasonTaskDone)
	retry := r.DecideAuthenticated(updated(t, task(5, 136, nil, "claude-opus")), route.State{}, replay.Ledger{})
	expect(t, retry, route.Retry, route.ReasonStateUnavailable)
}

// TestOnlyAWaitingStartStarts: an update starts a task's run only while
// its row is queued with blockers, all done now (a start waiting for
// them); a queued task without blockers waits for its limit restart, and
// a task whose row is not queued starts only by a start command.
func TestOnlyAWaitingStartStarts(t *testing.T) {
	r := router()
	waiting := fresh(5, 136, nil, "claude-opus")
	waiting.Relations = event.Relations{BlockedBy: []event.Related{{ID: 7, ProjectID: 136, Done: true}}}
	stillBlocked := fresh(5, 136, nil, "claude-opus")
	stillBlocked.Relations = event.Relations{BlockedBy: []event.Related{{ID: 7, ProjectID: 136}}}
	row := func(status string) replay.Ledger {
		return replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 5, Status: status}}}
	}
	cases := []struct {
		name    string
		tk      *event.Task
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"queued, its blockers done", waiting, row(route.StatusQueued), route.Dispatch, ""},
		{"queued, still blocked", stillBlocked, row(route.StatusQueued), route.Ignore, route.ReasonBlocked},
		{"queued without blockers", fresh(5, 136, nil, "claude-opus"), row(route.StatusQueued),
			route.Ignore, route.ReasonNoStartWaiting},
		{"in the backlog, its blockers done", waiting, row(route.StatusBacklog), route.Ignore, route.ReasonNoStartWaiting},
		{"no row", fresh(5, 136, nil, "claude-opus"), replay.Ledger{}, route.Ignore, route.ReasonNoStartWaiting},
		{"running", waiting, row(route.StatusRunning), route.Ignore, route.ReasonNoStartWaiting},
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
	moved := r.DecideAuthenticated(updated(t, task(5, 136, nil, "claude-opus")),
		route.State{Task: waitingStart(fresh(5, 139, nil, "claude-opus"))}, rowStatus(route.StatusQueued))
	fd := family(t, moved)
	if fd.Project != "lucarne" || len(fd.Runs) != 1 || fd.Runs[0].Name != "grdn-5-lucarne-impl-opus" {
		t.Errorf("moved task: project %q runs %+v", fd.Project, fd.Runs)
	}
	gone := r.DecideAuthenticated(updated(t, task(5, 136, nil, "claude-opus")), route.State{Task: fresh(5, 99, nil, "claude-opus")}, replay.Ledger{})
	expect(t, gone, route.Stale, route.ReasonProjectNotConfigured)
	_, fd = decideDo(t, r, messageID, fresh(5, 139, nil, "claude-opus"), replay.Ledger{})
	if fd.Project != "lucarne" || len(fd.Runs) != 1 || fd.Runs[0].Name != "grdn-5-lucarne-followup-msg42" {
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
		led := rowStatus(route.StatusQueued, route.RunRecord{Name: name, Exists: true, Family: run.TaskDiscuss, TaskID: 5})
		return family(t, r.DecideAuthenticated(updated(t, task(5, 136, discuss, "claude-opus")),
			route.State{Task: waitingStart(fresh(5, 136, discuss, "claude-opus"))}, led))
	}
	expectFamily(t, decide("grdn-5-sillage-discuss-opus"), run.TaskDiscuss, route.Duplicate, route.ReasonRunExists)
	fd := decide("grdn-5-sillage-impl-opus")
	expectFamily(t, fd, run.TaskDiscuss, route.Dispatch, "")
	if len(fd.Runs) != 1 || fd.Runs[0].Name != "grdn-5-sillage-discuss-opus" {
		t.Fatalf("discuss runs %+v", fd.Runs)
	}
}
