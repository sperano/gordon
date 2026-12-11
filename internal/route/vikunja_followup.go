package route

import (
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// taskComment routes a Vikunja `/gordon` comment, or an implicit one
// (implicitTaskComment): an owner follow-up on a task
// (commentspawners.yaml). The mode follows the task's done state, the
// discuss label and the task row (followUpMode): a closed task (done or
// won't do) and anything not started answer without a branch, discuss
// answers read-only, a started task works on its branch.
func (r Router) taskComment(ev event.Event, st State, led Ledger) Decision {
	p, c := r.Config.Policy, ev.Vikunja.Comment
	// A word command may start with blanks a follow-up may not
	// (WordCommand), so it is told apart before the request gate.
	name, word := WordCommand(c.Body, p.Trigger)
	if !word && !isRequest(c.Body, p.Trigger, true) {
		return r.implicitTaskComment(ev, st, led)
	}
	if ev.Actor != p.VikunjaOwner {
		return Decision{Outcome: Reject, Reason: ReasonNotOwner}
	}
	if word {
		return r.commandComment(ev, st, led, name)
	}
	if led.HandledRequest(ev.RequestKey) {
		return Decision{Outcome: Duplicate, Reason: ReasonRequestHandled}
	}
	if _, known := r.Config.Project(ev.Vikunja.Task.ProjectID); known && st.Task == nil {
		return Decision{Outcome: Retry, Reason: ReasonStateUnavailable}
	}
	proj, known, moved := r.projectOf(ev.Vikunja.Task.ProjectID, st.Task)
	family, mode := run.TaskFollowUpAnswer, profile.ModeAnswer
	if known {
		family, mode = r.followUpMode(*st.Task, led)
	}
	fd := r.family(family, proj.Name)
	react := action.New(action.React, action.VikunjaComment(c.ID), reactionEyes)
	if !known {
		o := Ignore
		if moved {
			o = Stale
		}
		unanswered(&fd, o, ReasonProjectNotConfigured, ev.Vikunja.Task.ID, c.ID, react)
		return Decision{Families: []FamilyDecision{fd}}
	}
	if b := r.requestBlocker(ev.Vikunja.Task, *st.Task); b != nil {
		unanswered(&fd, b.outcome, b.reason, st.Task.ID, c.ID, react)
		return Decision{Families: []FamilyDecision{fd}}
	}
	r.followUp(&fd, led, proj, *st.Task, request{comment: c.ID}, mode)
	return Decision{Families: []FamilyDecision{fd}, StatusChange: r.followUpStatus(proj, *st.Task, fd)}
}

// implicitTaskComment routes an owner comment without the trigger
// (ImplicitVikunjaRequest). One that is no request is ignored silently:
// no 👀 and no unanswered notice, unlike a `/gordon` comment.
func (r Router) implicitTaskComment(ev event.Event, st State, led Ledger) Decision {
	p, c := r.Config.Policy, ev.Vikunja.Comment
	if _, known := r.Config.Project(ev.Vikunja.Task.ProjectID); !known || !p.ImplicitRequests || ev.Actor != p.VikunjaOwner {
		return Decision{Outcome: Ignore, Reason: ReasonNotARequest}
	}
	if led.HandledRequest(ev.RequestKey) {
		return Decision{Outcome: Duplicate, Reason: ReasonRequestHandled}
	}
	if st.Task == nil {
		return Decision{Outcome: Retry, Reason: ReasonStateUnavailable}
	}
	proj, known, _ := r.projectOf(ev.Vikunja.Task.ProjectID, st.Task)
	if !known {
		return Decision{Outcome: Ignore, Reason: ReasonProjectNotConfigured}
	}
	if b := r.followUpBlocker(*st.Task, *st.Task); b != nil {
		return Decision{Outcome: Ignore, Reason: b.reason}
	}
	family, mode := r.followUpMode(*st.Task, led)
	fd := r.family(family, proj.Name)
	r.followUp(&fd, led, proj, *st.Task, request{comment: c.ID}, mode)
	return Decision{Families: []FamilyDecision{fd}, StatusChange: r.followUpStatus(proj, *st.Task, fd)}
}

// request is the owner's message a follow-up answers: a Vikunja comment,
// or a Gordon-owned message (a do command's inbox row), never both.
type request struct {
	comment, message int64
}

// followUp submits the follow-up run of the owner's request on task t,
// with its start notice and, for a comment, its 👀 (and 💬 for a discuss
// answer): a Gordon-owned message has no comment to react to.
func (r Router) followUp(fd *FamilyDecision, led Ledger, proj profile.Project, t event.Task, req request, mode profile.Mode) {
	variant, _ := r.assignment(t)
	id := run.Identity{Family: fd.Family, Project: proj.Name, Variant: variant, TaskID: t.ID,
		GordonTaskID: led.RunTask(t.ID), CommentID: req.comment, MessageID: req.message}
	rn, submit, ok := r.submit(fd, led, id, profile.Request{Project: proj.Name, Variant: variant, Mode: mode})
	if !ok {
		return
	}
	if req.comment != 0 {
		fd.Actions = append(fd.Actions, action.New(action.React, action.VikunjaComment(req.comment), reactionEyes))
		if fd.Family == run.TaskFollowUpDiscuss {
			fd.Actions = append(fd.Actions, action.New(action.React, action.VikunjaComment(req.comment), reactionTalk))
		}
	}
	r.announce(fd, t, rn, submit)
}

// followUpMode is the follow-up a comment on t asks for: an answer on a
// closed task (done or won't do: its branch merged or abandoned), a
// discuss answer on a discuss task, a follow-up of the task's work once its
// start happened (its row running, in review or waiting on the owner) or
// its pull request is open, else an answer.
func (r Router) followUpMode(t event.Task, led Ledger) (run.Family, profile.Mode) {
	p := r.Config.Policy
	switch {
	case t.Done:
		return run.TaskFollowUpAnswer, profile.ModeAnswer
	case t.HasLabel(p.DiscussLabel):
		return run.TaskFollowUpDiscuss, profile.ModeDiscuss
	case slices.Contains(startedStatuses, led.TaskStatus(t.ID)) || t.HasLabel(p.PROpenLabel):
		return run.TaskFollowUp, profile.ModeFollowUp
	default:
		return run.TaskFollowUpAnswer, profile.ModeAnswer
	}
}

type followUpBlock struct {
	outcome Outcome
	reason  string
}

// followUpBlocker is why no agent answers an implicit request (an owner
// comment without the trigger) or a wake, in unanswered_notice.reasons()
// order: a closed task (done or won't do) gets none, and a task done
// since the comment was sent is stale.
func (r Router) followUpBlocker(sent, fresh event.Task) *followUpBlock {
	switch {
	case fresh.Done && !sent.Done:
		return &followUpBlock{Stale, ReasonTaskDone}
	case fresh.Done:
		return &followUpBlock{Ignore, ReasonTaskDone}
	}
	return r.agentBlocker(fresh)
}

// requestBlocker is why no agent answers an explicit request (a `/gordon`
// comment, a do message). Unlike followUpBlocker, a task closed (done or
// won't do) when the request was sent is answered (followUpMode answers
// it read-only, followUpStatus leaves it closed); one closed since is
// still stale.
func (r Router) requestBlocker(sent, fresh event.Task) *followUpBlock {
	if fresh.Done && !sent.Done {
		return &followUpBlock{Stale, ReasonTaskDone}
	}
	return r.agentBlocker(fresh)
}

// agentBlocker is why no agent answers on task t whatever its done
// state: the no-agent label, or not exactly one agent assignee.
func (r Router) agentBlocker(t event.Task) *followUpBlock {
	if t.HasLabel(r.Config.Policy.NoAgentLabel) {
		return &followUpBlock{Ignore, ReasonNoAgentLabel}
	}
	if _, b := r.assignment(t); b != nil {
		if b.conflict {
			return &followUpBlock{Conflict, b.reason}
		}
		return &followUpBlock{Ignore, b.reason}
	}
	return nil
}

// unanswered records why no agent answers: the owner's request still gets
// its 👀 and an unanswered notice on its task, as legacy does. The
// notice's detail is "<comment id>:<reason>": the comment it links and
// the reason it gives.
func unanswered(fd *FamilyDecision, o Outcome, reason string, task, comment int64, react action.Action) {
	fd.Outcome, fd.Reason = o, reason
	fd.Actions = append(fd.Actions, react,
		action.Notice(action.VikunjaTask(task), NoticeUnanswered, itoa(comment)+":"+reason))
}
