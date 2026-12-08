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
	// Task is the asking task's Vikunja id; Project its project's name and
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
}

// AskValue is an ask-session action's value: the task and the command's
// key, so two tasks' asks sent under one key stay two writes.
func AskValue(task int64, key string) string { return strconv.FormatInt(task, 10) + "/" + key }

// cmdAsk posts the owner's message to the project's ask session: an
// ask-session action on the Session, refused on a done task or a
// project without an ask session.
func (r Router) cmdAsk(fd *FamilyDecision, proj profile.Project, c event.Command, t event.Task) {
	s := proj.AskSession
	switch {
	case t.Done:
		refuse(fd, ReasonTaskDone)
		return
	case s == nil:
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
		TurnTimeoutSeconds: int(s.TurnTimeout().Seconds())}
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

// minFanOut is the fewest Sessions a fan-out asks: fewer is an ask.
const minFanOut = 2

// cmdFanOut posts the owner's message to every ask Session of the
// project side by side: one ask-session action per Session, the ask
// session's first, refused on a done task or a project with fewer than
// two Sessions. The asks go to the Sessions, never to the task's own
// agent run, so the task keeps its one responder.
func (r Router) cmdFanOut(fd *FamilyDecision, proj profile.Project, c event.Command, t event.Task) {
	sessions := proj.FanOut()
	switch {
	case t.Done:
		refuse(fd, ReasonTaskDone)
		return
	case len(sessions) < minFanOut:
		refuse(fd, ReasonFanOutOff)
		return
	}
	fd.Outcome = Act
	for _, s := range sessions {
		fd.Actions = append(fd.Actions, askAction(proj, c, t, s))
	}
}
