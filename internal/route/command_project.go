package route

import (
	"encoding/json"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/run"
)

// projectCommand routes a command on a project (event.CommandProject):
// a create-task, decided from the trusted configuration alone (no
// upstream read: the task does not exist yet). The task sync adds the
// created task's row.
func (r Router) projectCommand(ev event.Event, led Ledger) Decision {
	if led.HandledRequest(ev.RequestKey) {
		return Decision{Outcome: Duplicate, Reason: ReasonRequestHandled}
	}
	c := *ev.Command
	proj, ok := r.Config.ProjectNamed(c.Project)
	if !ok {
		return Decision{Outcome: Ignore, Reason: ReasonProjectNotConfigured}
	}
	fd := r.family(run.TaskCommand, proj.Name)
	fd.Outcome, fd.Actions = Act, []action.Action{createTask(proj.VikunjaID, c)}
	return Decision{Families: []FamilyDecision{fd}}
}

// createTask is the create-task action of command c in the Vikunja
// project: its value is the command's key (the task's mark) and its
// detail the title and rendered description, as a subtask's.
func createTask(project int64, c event.Command) action.Action {
	spec := SubtaskSpec{Title: c.NewTask.Title, Description: notice.Markdown(c.NewTask.Description)}
	detail, err := json.Marshal(spec)
	if err != nil {
		panic(err) // a plain struct always marshals
	}
	a := action.New(action.CreateTask, action.VikunjaProject(project), c.Key)
	a.Detail = string(detail)
	return a
}
