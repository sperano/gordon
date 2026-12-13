package route

import (
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// request is the owner's message a follow-up answers: a Gordon-owned
// message (a do command's inbox row).
type request struct {
	message int64
}

// followUp submits the follow-up run of the owner's request on task t,
// with its start notice.
func (r Router) followUp(fd *FamilyDecision, led Ledger, proj profile.Project, t event.Task, req request, mode profile.Mode) {
	variant, _ := r.assignment(t)
	id := r.keyed(led, proj, t, run.Identity{Family: fd.Family, Project: proj.Name, Variant: variant, TaskID: t.ID,
		MessageID: req.message})
	rn, submit, ok := r.submit(fd, led, id, profile.Request{Project: proj.Name, Variant: variant, Mode: mode})
	if !ok {
		return
	}
	r.announce(fd, t, rn, submit)
}

// followUpMode is the follow-up a message on t asks for: an answer on a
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

// followUpBlocker is why no agent answers a wake, in unanswered_notice.reasons()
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

// requestBlocker is why no agent answers an explicit request (a do
// message). Unlike followUpBlocker, a task closed (done or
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
