package route

import (
	"encoding/json"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// ReasonGlobalChatOff refuses an ask on the global chat task without a
// configured global Session.
const ReasonGlobalChatOff = "global-chat-off"

// ReasonGlobalTask refuses every command on the global chat task but an
// ask and a restart-session: the task holds the global conversation,
// nothing runs on it.
const ReasonGlobalTask = "global-task"

// ChatSpec is a global Session action's fixed message and runtime contract.
type ChatSpec struct {
	// Task is the global chat task's Gordon id (its owner message is the
	// command's transcript entry); 0 only in a chat-session action the
	// retired taskless chat command queued, whose owner message the
	// executor records.
	Task               int64  `json:"task,omitempty"`
	Text               string `json:"text"`
	Variant            string `json:"variant"`
	TurnTimeoutSeconds int    `json:"turn_timeout_seconds"`
}

// globalCommand routes a command on no task: a cancel-build, the only
// one.
func (r Router) globalCommand(ev event.Event, st State) Decision {
	return r.cancelBuild(ev, st)
}

// globalTaskCommand routes a command on the global chat task t: an ask
// goes to the global Session, a restart-session restarts it, any other
// command is refused.
func (r Router) globalTaskCommand(ev event.Event, t event.Task) Decision {
	switch ev.Command.Name {
	case event.CommandAsk:
		return r.chat(ev, t.ID, AskValue(t.ID, ev.Command.Key))
	case event.CommandRestartSession:
		fd := r.family(run.TaskCommand, "")
		r.globalRestart(&fd, ev, t.ID)
		return Decision{Families: []FamilyDecision{fd}}
	}
	fd := r.family(run.TaskCommand, "")
	refuse(&fd, ReasonGlobalTask)
	return Decision{Families: []FamilyDecision{fd}}
}

// chat posts the command's text to the global Session: a chat-session
// action valued value, for the global chat task of Gordon id task, refused
// without a global Session.
func (r Router) chat(ev event.Event, task int64, value string) Decision {
	fd := r.family(run.TaskCommand, "")
	s := r.Config.GlobalSession
	if s == nil {
		refuse(&fd, ReasonGlobalChatOff)
		return Decision{Families: []FamilyDecision{fd}}
	}
	a := s.AskSession
	a.Variant = s.DefaultVariant()
	fd.Outcome, fd.Actions = Act, []action.Action{chatAction(a, task, ev.Command.Text, value)}
	return Decision{Families: []FamilyDecision{fd}}
}

// chatAction is the chat-session action posting text to the global
// Session s; its variant is the one replies are authored by when the
// executor cannot tell the running Session's template.
func chatAction(s profile.AskSession, task int64, text, value string) action.Action {
	spec := ChatSpec{Task: task, Text: text, Variant: s.Variant, TurnTimeoutSeconds: int(s.TurnTimeout().Seconds())}
	detail, err := json.Marshal(spec)
	if err != nil {
		panic(err) // a plain struct always marshals
	}
	a := action.New(action.ChatSession, action.KelosSession(KelosNamespace, s.Name), value)
	a.Detail = string(detail)
	return a
}

// ReasonProjectChatTask refuses every command on a project's chat task
// but an ask and a restart-session: the task holds the conversation
// with the project's ask Session, nothing runs on it.
const ReasonProjectChatTask = "project-chat-task"

// projectChatCommand routes a command on project proj's chat task t: an
// ask goes to the project's chat Session as a chat (AskSpec.Chat), and a
// restart-session restarts that Session, each refused ask-lane-off
// without one; any other command is refused. None changes the task's
// status.
func (r Router) projectChatCommand(ev event.Event, proj profile.Project, t event.Task, st State) Decision {
	fd := r.family(run.TaskCommand, proj.Name)
	switch ev.Command.Name {
	case event.CommandAsk:
		r.cmdAsk(&fd, proj, *ev.Command, t, st)
	case event.CommandRestartSession:
		projectChatRestart(&fd, ev, proj, t.ID, st)
	default:
		refuse(&fd, ReasonProjectChatTask)
	}
	return Decision{Families: []FamilyDecision{fd}}
}
