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
	spec := AskSpec{Task: t.ID, Project: proj.Name, Title: t.Title, Text: c.Text, Variant: s.Variant,
		TurnTimeoutSeconds: int(s.TurnTimeout().Seconds())}
	detail, err := json.Marshal(spec)
	if err != nil {
		panic(err) // a plain struct always marshals
	}
	a := action.New(action.AskSession, action.KelosSession(KelosNamespace, s.Name), AskValue(t.ID, c.Key))
	a.Detail = string(detail)
	fd.Outcome, fd.Actions = Act, []action.Action{a}
}
