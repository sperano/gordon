package route

import (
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
// with its start notice: run.TaskFollowUp on the task's branch, in the
// follow-up mode (the implementation profile).
func (r Router) followUp(fd *FamilyDecision, led Ledger, proj profile.Project, t event.Task, req request) {
	variant, _ := r.assignment(t)
	id := r.keyed(led, proj, t, run.Identity{Family: fd.Family, Project: proj.Name, Variant: variant, TaskID: t.ID,
		MessageID: req.message})
	rn, submit, ok := r.submit(fd, led, id, profile.Request{Project: proj.Name, Variant: variant, Mode: profile.ModeFollowUp})
	if !ok {
		return
	}
	r.announce(fd, t, rn, submit)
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

// agentBlocker is why no agent answers on task t whatever its done
// state: the no-agent label, or no agent assignee.
func (r Router) agentBlocker(t event.Task) *followUpBlock {
	if t.HasLabel(r.Config.Policy.NoAgentLabel) {
		return &followUpBlock{Ignore, ReasonNoAgentLabel}
	}
	if _, b := r.assignment(t); b != nil {
		return &followUpBlock{Ignore, b.reason}
	}
	return nil
}
