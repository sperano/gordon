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

// editKey is an agent's edit command key, as the MCP server stores it.
const editKey = "mcp-edit_task-r1"

// str is a pointer to s, an edit field's value.
func str(s string) *string { return &s }

// decideEdit decides the agent's edit e by author on task, from an
// agent's row (the MCP server's).
func decideEdit(t *testing.T, e event.CommandEditFields, author string, st route.State,
	led replay.Ledger) (route.Decision, route.FamilyDecision) {
	t.Helper()
	del := cmd(t, event.Command{Key: editKey, Name: event.CommandEdit, Edit: &e, Author: author})
	del.Headers = map[string]string{event.AgentCommandHeader: "mcp"}
	d := router().DecideAuthenticated(del, st, led)
	if len(d.Families) != 1 {
		t.Fatalf("families %+v, want one", d.Families)
	}
	return d, d.Families[0]
}

// editAction is the edit-task action of editKey on task 5 writing e.
func editAction(t *testing.T, e route.TaskEdit) action.Action {
	t.Helper()
	detail, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return action.Action{Key: "edit-task:task/5:edit:" + editKey, Kind: action.EditTask, Target: "task/5",
		Value: "edit", Detail: string(detail)}
}

// TestCommandEditFields: an edit writes only the fields it sets: its
// title, its description rendered as a create-task's (raw HTML dropped),
// its effort and its priority (none clears it) in one edit-task action,
// its agent through set-agent and its mode through set-mode, each keyed
// by the command.
func TestCommandEditFields(t *testing.T) {
	for _, c := range []struct {
		name string
		edit event.CommandEditFields
		want func(t *testing.T) []action.Action
	}{
		{"priority", event.CommandEditFields{Priority: str("urgent")}, func(t *testing.T) []action.Action {
			return []action.Action{editAction(t, route.TaskEdit{Priority: str("urgent"), By: "workstation-claude"})}
		}},
		{"priority cleared", event.CommandEditFields{Priority: str(event.PriorityNone)}, func(t *testing.T) []action.Action {
			return []action.Action{editAction(t, route.TaskEdit{Priority: str(""), By: "workstation-claude"})}
		}},
		{"title and description", event.CommandEditFields{Title: str("New"), Description: str("**b** <script>x</script>")},
			func(t *testing.T) []action.Action {
				return []action.Action{editAction(t, route.TaskEdit{Title: str("New"),
					Description: str("<p><strong>b</strong> <!-- raw HTML omitted -->x<!-- raw HTML omitted --></p>"),
					By:          "workstation-claude"})}
			}},
		{"effort cleared", event.CommandEditFields{Effort: str("")}, func(t *testing.T) []action.Action {
			return []action.Action{editAction(t, route.TaskEdit{Effort: str(""), By: "workstation-claude"})}
		}},
		{"agent and mode", event.CommandEditFields{Agent: str("claude-sonnet"), Mode: str(event.SetModeDo)},
			func(*testing.T) []action.Action {
				return []action.Action{
					{Key: "set-agent:task/5:claude-sonnet:" + editKey, Kind: action.SetAgent, Target: "task/5",
						Value: "claude-sonnet"},
					{Key: "set-mode:task/5:do:" + editKey, Kind: action.SetMode, Target: "task/5", Value: "do"},
				}
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			task := openTask(nil, "claude-opus")
			task.Mode = event.SetModeOps
			d, fd := decideEdit(t, c.edit, "workstation-claude", route.State{Task: task}, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			if want := c.want(t); !slices.Equal(fd.Actions, want) {
				t.Errorf("actions %+v, want %+v", fd.Actions, want)
			}
			if d.StatusChange != nil {
				t.Errorf("status change %+v, want none", d.StatusChange)
			}
		})
	}
}

// TestCommandEditAuthor: an edit without an author is the task's one
// agent's, and no agent's (notice.UnnamedAgent) without one or with two.
func TestCommandEditAuthor(t *testing.T) {
	for _, c := range []struct {
		name      string
		assignees []string
		by        string
	}{
		{"one agent", []string{"eric", "claude-opus"}, "claude-opus"},
		{"no agent", []string{"eric"}, notice.UnnamedAgent},
		{"two agents", []string{"claude-opus", "gpt-sol"}, notice.UnnamedAgent},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, fd := decideEdit(t, event.CommandEditFields{Title: str("T")}, "",
				route.State{Task: openTask(nil, c.assignees...)}, replay.Ledger{})
			want := []action.Action{editAction(t, route.TaskEdit{Title: str("T"), By: c.by})}
			if !slices.Equal(fd.Actions, want) {
				t.Errorf("actions %+v, want %+v", fd.Actions, want)
			}
		})
	}
}

// TestCommandEditUnderWay: while a run is live or the pull request open,
// on a done task too, the title, description and priority are still
// written.
func TestCommandEditUnderWay(t *testing.T) {
	open := &event.PullRequest{Number: 3, State: event.PullRequestOpen}
	done := &event.Task{ID: 5, ProjectID: 136, Done: true, Assignees: []string{"claude-opus"}}
	for _, c := range []struct {
		name string
		st   route.State
		led  replay.Ledger
	}{
		{"live run", route.State{Task: openTask(nil, "claude-opus")}, replay.Ledger{Runs: []route.RunRecord{liveRun}}},
		{"open pull request", route.State{Task: openTask(nil, "claude-opus"), PullRequest: open}, replay.Ledger{}},
		{"done", route.State{Task: done}, replay.Ledger{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := event.CommandEditFields{Title: str("T"), Description: str("d"), Priority: str("low")}
			_, fd := decideEdit(t, e, "", c.st, c.led)
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := []action.Action{editAction(t, route.TaskEdit{Title: str("T"), Description: str("<p>d</p>"),
				Priority: str("low"), By: "claude-opus"})}
			if !slices.Equal(fd.Actions, want) {
				t.Errorf("actions %+v, want %+v", fd.Actions, want)
			}
		})
	}
}

// TestCommandEditRefusals: an edit of mode, agent or effort writes
// nothing, its other fields included, while an agent run of the task is
// live or its pull request open (in review, or the fresh linked one
// open), on a done task, on a no-agent task (agent), on a task of a mode
// set-mode does not change (mode); an agent that is none, or an effort
// the agent (the edit's, else the task's) does not take, is rejected.
func TestCommandEditRefusals(t *testing.T) {
	live := replay.Ledger{Runs: []route.RunRecord{liveRun}}
	inReview := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 5, Status: route.StatusReview}}}
	open := &event.PullRequest{Number: 3, State: event.PullRequestOpen}
	done := &event.Task{ID: 5, ProjectID: 136, Done: true, Assignees: []string{"claude-opus"}}
	ask := openTask(nil, "claude-opus")
	ask.Mode = event.NewTaskAsk
	do := openTask(nil, "claude-opus")
	do.Mode = event.SetModeDo
	for _, c := range []struct {
		name    string
		edit    event.CommandEditFields
		st      route.State
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"effort, live run", event.CommandEditFields{Effort: str("high"), Priority: str("low")},
			route.State{Task: openTask(nil, "claude-opus")}, live, route.Ignore, route.ReasonRunActive},
		{"agent, live run", event.CommandEditFields{Agent: str("claude-sonnet")},
			route.State{Task: openTask(nil, "claude-opus")}, live, route.Ignore, route.ReasonRunActive},
		{"mode, in review", event.CommandEditFields{Mode: str("do")},
			route.State{Task: do}, inReview, route.Ignore, route.ReasonPROpen},
		{"agent, open pull request", event.CommandEditFields{Agent: str("claude-sonnet"), Title: str("T")},
			route.State{Task: openTask(nil, "claude-opus"), PullRequest: open}, replay.Ledger{}, route.Ignore,
			route.ReasonPROpen},
		{"effort, done", event.CommandEditFields{Effort: str("high")}, route.State{Task: done}, replay.Ledger{},
			route.Ignore, route.ReasonTaskDone},
		{"agent, no-agent label", event.CommandEditFields{Agent: str("claude-sonnet")},
			route.State{Task: openTask([]string{"no-agent"})}, replay.Ledger{}, route.Ignore, route.ReasonNoAgentLabel},
		{"mode of an ask task", event.CommandEditFields{Mode: str("do")}, route.State{Task: ask}, replay.Ledger{},
			route.Ignore, route.ReasonModeNotSettable},
		{"unknown agent", event.CommandEditFields{Agent: str("eric")},
			route.State{Task: openTask(nil, "claude-opus")}, replay.Ledger{}, route.Reject, route.ReasonUnknownAgent},
		{"effort the new agent does not take", event.CommandEditFields{Agent: str("gpt-sol"), Effort: str("max")},
			route.State{Task: openTask(nil, "claude-opus")}, replay.Ledger{}, route.Reject, route.ReasonUnknownEffort},
		{"effort the task's agent does not take", event.CommandEditFields{Effort: str("max")},
			route.State{Task: openTask(nil, "gpt-sol")}, replay.Ledger{}, route.Reject, route.ReasonUnknownEffort},
		{"row effort the new agent does not take", event.CommandEditFields{Agent: str("gpt-sol")},
			route.State{Task: withEffort("claude-opus", "max")}, replay.Ledger{}, route.Reject, route.ReasonUnknownEffort},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideEdit(t, c.edit, "", c.st, c.led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("decision %+v writes", d)
			}
		})
	}
}

// TestCommandEditArchived: an archived task is read-only: an edit of
// its priority is refused.
func TestCommandEditArchived(t *testing.T) {
	led := replay.Ledger{Archived: []int64{5}}
	d, fd := decideEdit(t, event.CommandEditFields{Priority: str("high")}, "", route.State{Task: openTask(nil)}, led)
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonTaskArchived)
	if len(fd.Actions) != 0 || d.StatusChange != nil {
		t.Errorf("decision %+v writes", d)
	}
}

// TestCommandEditUnknownAccount: an agent edit to an agent whose runner
// does not list the task's account is rejected, nothing written.
func TestCommandEditUnknownAccount(t *testing.T) {
	e := event.CommandEditFields{Agent: str("claude-sonnet"), Title: str("T")}
	del := cmd(t, event.Command{Key: editKey, Name: event.CommandEdit, Edit: &e})
	del.Headers = map[string]string{event.AgentCommandHeader: "mcp"}
	d := accountsRouter().DecideAuthenticated(del, route.State{Task: withAccount("gpt-sol", "tertiary")}, replay.Ledger{})
	if len(d.Families) != 1 {
		t.Fatalf("families %+v, want one", d.Families)
	}
	fd := d.Families[0]
	expectFamily(t, fd, run.TaskCommand, route.Reject, route.ReasonUnknownAccount)
	if len(fd.Actions) != 0 || d.StatusChange != nil {
		t.Errorf("decision %+v writes", d)
	}
}
