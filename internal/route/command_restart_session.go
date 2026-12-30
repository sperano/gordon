package route

import (
	"encoding/json"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
)

// ReasonNotChatTask refuses a restart-session on a task that is no
// chat task: only the global chat's and a project chat's tasks name a
// Session to restart.
const ReasonNotChatTask = "not-chat-task"

// RestartSpec is a restart-session action's detail, fixed when the
// command is decided.
type RestartSpec struct {
	// Task is the chat task's Gordon id, whose thread the restart's
	// notice joins.
	Task int64 `json:"task"`
	// RequestedAt is when the command was received: a Session pod
	// created after it is a restart's already (an earlier attempt's),
	// never deleted again. Zero when unknown: the pod is deleted.
	RequestedAt time.Time `json:"requested_at,omitzero"`
}

// restartSession restarts the Session s of the chat task: a
// restart-session action on the Session, valued like an ask (the task
// and the command's key).
func restartSession(fd *FamilyDecision, ev event.Event, task int64, s profile.AskSession) {
	spec := RestartSpec{Task: task, RequestedAt: ev.ReceivedAt.UTC()}
	detail, err := json.Marshal(spec)
	if err != nil {
		panic(err) // a plain struct always marshals
	}
	a := action.New(action.RestartSession, action.KelosSession(KelosNamespace, s.Name),
		AskValue(task, ev.Command.Key))
	a.Detail = string(detail)
	fd.Outcome, fd.Actions = Act, []action.Action{a}
}

// globalRestart restarts the global Session on the global chat task,
// refused without one.
func (r Router) globalRestart(fd *FamilyDecision, ev event.Event, task int64) {
	s := r.Config.GlobalSession
	if s == nil {
		refuse(fd, ReasonGlobalChatOff)
		return
	}
	restartSession(fd, ev, task, s.AskSession)
}

// projectChatRestart restarts the project's chat Session (the one its
// chat's asks go to: cmdAsk's), refused without an ask session.
func projectChatRestart(fd *FamilyDecision, ev event.Event, proj profile.Project, task int64, st State) {
	s := proj.AskSessionFor(st.AskAgents.chat()...)
	if s == nil {
		refuse(fd, ReasonAskOff)
		return
	}
	restartSession(fd, ev, task, *s)
}
