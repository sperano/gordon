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

// moveTo is a move command to project.
func moveTo(project string) event.Command {
	return event.Command{Name: event.CommandMove, Project: project}
}

// TestCommandMove: a move to another configured project is one
// move-task action per command, naming the project's id and its
// name; it changes no status. A closed pull request does not hold it.
func TestCommandMove(t *testing.T) {
	for _, c := range []struct {
		name string
		pr   *event.PullRequest
	}{
		{"no pull request", nil},
		{"a closed pull request", &event.PullRequest{Number: 3, State: "closed"}},
		{"a merged pull request", &event.PullRequest{Number: 3, State: "closed", Merged: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), moveTo("dummy"),
				route.State{Task: openTask(nil, "claude-opus"), PullRequest: c.pr}, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := []action.Action{{Key: "move-task:task/5:142:" + cmdKey, Kind: action.MoveTask,
				Target: "task/5", Value: "142", Detail: "dummy"}}
			if !slices.Equal(fd.Actions, want) {
				t.Errorf("actions %+v, want %+v", fd.Actions, want)
			}
			if d.StatusChange != nil || len(d.Requeue) != 0 || len(d.Reviews) != 0 {
				t.Errorf("decision %+v does more than the move", d)
			}
		})
	}
}

// TestCommandMoveRefusals: a move writes nothing to a project the
// configuration does not name (rejected), to the task's own project, or
// while an agent run is live or a pull request open (in review, or the
// fresh linked one open even when the row lags).
func TestCommandMoveRefusals(t *testing.T) {
	live := replay.Ledger{Runs: []route.RunRecord{liveRun}}
	inReview := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 5, Status: route.StatusReview}}}
	open := &event.PullRequest{Number: 3, State: event.PullRequestOpen}
	for _, c := range []struct {
		name    string
		project string
		pr      *event.PullRequest
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"unknown project", "nowhere", nil, replay.Ledger{}, route.Reject, route.ReasonUnknownProject},
		{"same project", "sillage", nil, replay.Ledger{}, route.Duplicate, route.ReasonSameProject},
		{"live run", "dummy", nil, live, route.Ignore, route.ReasonRunActive},
		{"in review", "dummy", nil, inReview, route.Ignore, route.ReasonPROpen},
		{"open pull request", "dummy", open, replay.Ledger{}, route.Ignore, route.ReasonPROpen},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), moveTo(c.project),
				route.State{Task: openTask(nil, "claude-opus"), PullRequest: c.pr}, c.led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("decision %+v writes", d)
			}
		})
	}
}

// TestCommandMoveAgentRunLive: an agent's move (its MCP key) is not
// refused for a live run of the task, the agent's own: it queues the
// move-task, which waits for the run to end; an open pull request still
// refuses it.
func TestCommandMoveAgentRunLive(t *testing.T) {
	const key = event.AgentKeyPrefix + "move_task-r1"
	live := replay.Ledger{Runs: []route.RunRecord{liveRun}}
	agentMove := moveTo("dummy")
	agentMove.Key = key
	_, fd := decideCmd(t, router(), agentMove, route.State{Task: openTask(nil, "claude-opus")}, live)
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	want := []action.Action{{Key: "move-task:task/5:142:" + key, Kind: action.MoveTask,
		Target: "task/5", Value: "142", Detail: "dummy"}}
	if !slices.Equal(fd.Actions, want) {
		t.Errorf("actions %+v, want %+v", fd.Actions, want)
	}
	open := &event.PullRequest{Number: 3, State: event.PullRequestOpen}
	_, fd = decideCmd(t, router(), agentMove, route.State{Task: openTask(nil, "claude-opus"), PullRequest: open}, live)
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonPROpen)
	if len(fd.Actions) != 0 {
		t.Errorf("open pull request: actions %+v, want none", fd.Actions)
	}
}

// TestCommandMoveReads: a move reads the task's linked pull request,
// which an open one refuses, and its planning, which a planning
// Session's move links to.
func TestCommandMoveReads(t *testing.T) {
	ev, err := event.Parse(cmd(t, moveTo("dummy")))
	if err != nil {
		t.Fatal(err)
	}
	want := route.Reads{Task: 5, OwnerRequest: true, TaskPullRequest: true, Planning: true}
	if got := router().Reads(ev); got != want {
		t.Errorf("move reads %+v, want %+v", got, want)
	}
}
