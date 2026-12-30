package route

import (
	"encoding/json"
	"strconv"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
)

// ReasonAskOff refuses an ask on a task whose project has no ask
// session configured.
const ReasonAskOff = "ask-lane-off"

// AskSpec is an ask-session action's detail: what the executor posts to
// the Session and records in the transcript, fixed when the ask is
// decided.
type AskSpec struct {
	// Task is the asking task's Gordon id; Project its project's name and
	// Title its title, which the posted message names.
	Task    int64  `json:"task"`
	Project string `json:"project"`
	Title   string `json:"title"`
	// Text is the owner's message (Markdown).
	Text string `json:"text"`
	// Variant is the Session's agent variant, the reply's author.
	Variant string `json:"variant"`
	// TurnTimeoutSeconds bounds the turn answering it.
	TurnTimeoutSeconds int `json:"turn_timeout_seconds"`
	// Chat is set when Task is the project's chat task: the message is
	// the owner's conversation with the Session, about no task.
	Chat bool `json:"chat,omitempty"`
	// AskFirst is set on an ask-first task's first ask (the command's key
	// event.AskFirstKey, which only Gordon sends): the message asks the
	// Session to answer the text or propose a plan as subtasks.
	AskFirst bool `json:"ask_first,omitempty"`
	// PlanRequest is a planning request's key (a plan-now's): the
	// message asks the Session for the task's plan, under a planning
	// token that only reads, moves a misfiled task and proposes it; ""
	// for any other ask.
	PlanRequest string `json:"plan_request,omitempty"`
}

// AskValue is an ask-session action's value: the task and the command's
// key, so two tasks' asks sent under one key stay two writes.
func AskValue(task int64, key string) string { return strconv.FormatInt(task, 10) + "/" + key }

// cmdAsk posts the owner's message to the project's chat Session (the
// ask-first ask, to its planning Session: AskAgents): an ask-session
// action on the Session, refused on a project without an ask session. A
// closed task (done or won't do) is asked too: the Session answers
// read-only and the task's status is left alone.
func (r Router) cmdAsk(fd *FamilyDecision, proj profile.Project, c event.Command, t event.Task, st State) {
	levels := st.AskAgents.chat()
	if c.Key == event.AskFirstKey {
		levels = st.AskAgents.plan()
	}
	s := proj.AskSessionFor(levels...)
	if s == nil {
		refuse(fd, ReasonAskOff)
		return
	}
	fd.Outcome, fd.Actions = Act, []action.Action{askAction(proj, c, t, *s)}
}

// askAction is the ask-session action posting the command's text to the
// Session s: its target the Session, its value the task and the
// command's key, so each Session's ask is a write of its own.
func askAction(proj profile.Project, c event.Command, t event.Task, s profile.AskSession) action.Action {
	spec := AskSpec{Task: t.ID, Project: proj.Name, Title: t.Title, Text: c.Text, Variant: s.Variant,
		TurnTimeoutSeconds: int(s.TurnTimeout().Seconds()), Chat: t.Origin == event.OriginProjectChat,
		AskFirst: c.Name == event.CommandAsk && c.Key == event.AskFirstKey}
	if c.Name == event.CommandPlanNow {
		spec.PlanRequest = c.Key
	}
	detail, err := json.Marshal(spec)
	if err != nil {
		panic(err) // a plain struct always marshals
	}
	a := action.New(action.AskSession, action.KelosSession(KelosNamespace, s.Name), AskValue(t.ID, c.Key))
	a.Detail = string(detail)
	return a
}

// ReasonFanOutOff refuses a fan-out on a task whose project has fewer
// than two ask Sessions (an ask_session and a fan_out_sessions entry).
const ReasonFanOutOff = "fan-out-off"

// cmdFanOut posts the owner's message to every ask Session of the
// project side by side: one ask-session action per Session, the ask
// session's first, refused on a project with fewer than two Sessions; a
// closed task is asked as cmdAsk asks it. The asks go to the Sessions,
// never to the task's own agent run, so the task keeps its one responder.
func (r Router) cmdFanOut(fd *FamilyDecision, proj profile.Project, c event.Command, t event.Task) {
	sessions := proj.FanOut()
	if !proj.FansOut() {
		refuse(fd, ReasonFanOutOff)
		return
	}
	fd.Outcome = Act
	for _, s := range sessions {
		fd.Actions = append(fd.Actions, askAction(proj, c, t, s))
	}
}
