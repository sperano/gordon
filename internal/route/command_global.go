package route

import (
	"encoding/json"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// ReasonGlobalChatOff refuses a chat command without a configured global Session.
const ReasonGlobalChatOff = "global-chat-off"

// ReasonGlobalTask refuses every command on the global chat task but an
// ask: the task holds the global conversation, nothing runs on it.
const ReasonGlobalTask = "global-task"

// ChatSpec is a global Session action's fixed message and runtime contract.
type ChatSpec struct {
	// Task is the global chat task's task key when the ask was sent on
	// it (its owner message is the command's transcript entry); 0 for a
	// chat command on no task, whose owner message the executor records.
	Task               int64  `json:"task,omitempty"`
	Text               string `json:"text"`
	Variant            string `json:"variant"`
	TurnTimeoutSeconds int    `json:"turn_timeout_seconds"`
}

// globalCommand routes a command on no task: a cancel-build, or a chat
// to the global Session.
func (r Router) globalCommand(ev event.Event, st State) Decision {
	if ev.Command.Name == event.CommandCancelBuild {
		return r.cancelBuild(ev, st)
	}
	return r.chat(ev, 0, ev.Command.Key)
}

// globalTaskCommand routes a command on the global chat task t: an ask
// goes to the global Session, any other command is refused.
func (r Router) globalTaskCommand(ev event.Event, t event.Task) Decision {
	if ev.Command.Name != event.CommandAsk {
		fd := r.family(run.TaskCommand, "")
		refuse(&fd, ReasonGlobalTask)
		return Decision{Families: []FamilyDecision{fd}}
	}
	return r.chat(ev, t.ID, AskValue(t.ID, ev.Command.Key))
}

// chat posts the command's text to the global Session: a chat-session
// action valued value, for the global chat task keyed task (0 for none),
// refused without a global Session.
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
