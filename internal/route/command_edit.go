package route

import (
	"encoding/json"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
)

// TaskEdit is an edit-task action's detail (JSON): the fields of the
// task's row it writes, each nil left as it is, and By, the agent the
// edit is attributed to (the description's editor). Description is the
// edit's Markdown rendered to HTML, raw HTML dropped, as a create-task's
// is (notice.Markdown); Effort and Priority "" clear the row's.
type TaskEdit struct {
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Effort      *string `json:"effort,omitempty"`
	Priority    *string `json:"priority,omitempty"`
	By          string  `json:"by"`
}

// Empty reports an edit that writes no field.
func (e TaskEdit) Empty() bool {
	return e.Title == nil && e.Description == nil && e.Effort == nil && e.Priority == nil
}

// editTaskValue is an edit-task action's value: one action per command,
// its key ending with the command's.
const editTaskValue = "edit"

// cmdEdit decides an agent's edit of t's fields (c.Edit): a set-agent
// action for its agent, a set-mode for its mode and an edit-task for
// the rest, each keyed by the command, so every command is its own write
// and a redelivered one writes once. Only an edit of a run's fields
// (mode, agent, effort: event.CommandEditFields.RunFields) is checked
// against the task's runs (editRunRefusal); its title, description and
// priority are written whatever the task's state. An archived task is
// refused before (runCommand).
func (r Router) cmdEdit(fd *FamilyDecision, c event.Command, t event.Task, pr *event.PullRequest, led Ledger) {
	e := *c.Edit
	if e.RunFields() {
		if outcome, reason := r.editRunRefusal(e, t, pr, led); reason != "" {
			fd.Outcome, fd.Reason = outcome, reason
			return
		}
	}
	var actions []action.Action
	if e.Agent != nil {
		actions = append(actions, commandAction(action.SetAgent, t, *e.Agent, c.Key))
	}
	if e.Mode != nil {
		actions = append(actions, commandAction(action.SetMode, t, ModeValue(*e.Mode, ""), c.Key))
	}
	if edit := r.taskEdit(c, t); !edit.Empty() {
		a := commandAction(action.EditTask, t, editTaskValue, c.Key)
		detail, err := json.Marshal(edit)
		if err != nil {
			panic(err) // a plain struct always marshals
		}
		a.Detail = string(detail)
		actions = append(actions, a)
	}
	fd.Outcome, fd.Actions = Act, actions
}

// commandAction is the kind action on t of value, its key ending with
// the command's key.
func commandAction(kind action.Kind, t event.Task, value, key string) action.Action {
	a := action.New(kind, action.Task(t.ID), value)
	a.Key += ":" + key
	return a
}

// taskEdit is the edit-task detail of edit c on t: its title,
// description (rendered), effort and priority (PriorityNone clears it),
// attributed to c's author, else t's one agent (as a comment's reply).
func (r Router) taskEdit(c event.Command, t event.Task) TaskEdit {
	e := c.Edit
	out := TaskEdit{Title: e.Title, Effort: e.Effort, By: c.Author}
	if e.Description != nil {
		html := notice.Markdown(*e.Description)
		out.Description = &html
	}
	if e.Priority != nil {
		p := *e.Priority
		if p == event.PriorityNone {
			p = ""
		}
		out.Priority = &p
	}
	if out.By == "" {
		out.By = notice.UnnamedAgent
		if agents := r.agents(t); len(agents) == 1 {
			out.By = agents[0]
		}
	}
	return out
}

// editRunRefusal is why an edit of e's run fields on t is refused, ""
// when it is not: an agent that is none, or whose runner does not take
// the task's account or the effort it would run with, is rejected; it
// is refused on a done task, on one no agent may take (an agent edit),
// on a mode set-mode does not change, while an agent run of the task is
// live (it keeps what it started with) and while its pull request is
// open (in review, or the fresh linked one open).
func (r Router) editRunRefusal(e event.CommandEditFields, t event.Task, pr *event.PullRequest,
	led Ledger) (Outcome, string) {
	agent := r.editAgent(e, t)
	effort := t.Effort
	if e.Effort != nil {
		effort = *e.Effort
	}
	p := r.Config.Policy
	switch {
	case e.Agent != nil && !r.Config.IsAgent(*e.Agent):
		return Reject, ReasonUnknownAgent
	case e.Agent != nil && !r.runsAccount(*e.Agent, t.Account):
		return Reject, ReasonUnknownAccount
	case agent != "" && !r.runsEffort(agent, effort):
		return Reject, ReasonUnknownEffort
	case t.Done:
		return Ignore, ReasonTaskDone
	case e.Agent != nil && p.NoAgentLabel != "" && t.HasLabel(p.NoAgentLabel):
		return Ignore, ReasonNoAgentLabel
	case e.Mode != nil && t.Mode != event.SetModeDo && t.Mode != event.SetModeOps:
		return Ignore, ReasonModeNotSettable
	case len(liveRuns(t, led)) > 0:
		return Ignore, ReasonRunActive
	case inReview(led.TaskStatus(t.ID)) || pr != nil && pr.State == event.PullRequestOpen:
		return Ignore, ReasonPROpen
	}
	return "", ""
}

// editAgent is the agent an edit's effort is checked against: the
// edit's, else the task's one agent; "" for none (its run's dispatch
// checks the effort then).
func (r Router) editAgent(e event.CommandEditFields, t event.Task) string {
	if e.Agent != nil {
		return *e.Agent
	}
	if agents := r.agents(t); len(agents) == 1 {
		return agents[0]
	}
	return ""
}
