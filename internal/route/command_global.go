package route

import (
	"encoding/json"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/run"
)

// ReasonGlobalChatOff refuses a chat command without a configured global Session.
const ReasonGlobalChatOff = "global-chat-off"

// ChatSpec is a global Session action's fixed message and runtime contract.
type ChatSpec struct {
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
	fd := r.family(run.TaskCommand, "")
	s := r.Config.GlobalSession
	if s == nil {
		refuse(&fd, ReasonGlobalChatOff)
		return Decision{Families: []FamilyDecision{fd}}
	}
	spec := ChatSpec{Text: ev.Command.Text, Variant: s.Variant,
		TurnTimeoutSeconds: int(s.TurnTimeout().Seconds())}
	detail, err := json.Marshal(spec)
	if err != nil {
		panic(err)
	}
	a := action.New(action.ChatSession, action.KelosSession(KelosNamespace, s.Name), ev.Command.Key)
	a.Detail = string(detail)
	fd.Outcome, fd.Actions = Act, []action.Action{a}
	return Decision{Families: []FamilyDecision{fd}}
}
