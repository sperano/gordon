package route

import (
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// closeableStatuses are the statuses a won't-do close takes a row from:
// every open one, and done (a task marked done before its Won't Do label
// is read as done first).
var closeableStatuses = append(slices.Clone(OpenStatuses), StatusDone)

// completableStatuses are the statuses a complete takes a row from: every
// open one, and won't do (complete refuses a task done in Vikunja, so a
// won't-do row is a reopened task's, its Won't Do label removed by
// cmdComplete).
var completableStatuses = append(slices.Clone(OpenStatuses), StatusWontDo)

// updateStatus is the status change a task.updated decision makes: a done
// task closes (won't do with the Won't Do label), an open one takes the
// change of the first of its families that moves it; nil when none
// does. chainStarted is a drag that starts a chain (chainStarted). An open task whose row is closed stays closed until Gordon
// starts a run on it: an update that reopened it cannot be told from the
// updates of Gordon's own close, which reach Vikunja one write at a time.
func (r Router) updateStatus(proj profile.Project, t event.Task, families []FamilyDecision, chainStarted bool) *StatusChange {
	var c *StatusChange
	switch {
	case t.Done && t.HasLabel(WontDoLabel):
		c = change(t.ID, StatusWontDo, closeableStatuses...)
	case t.Done:
		c = change(t.ID, StatusDone, OpenStatuses...)
	default:
		for _, fd := range families {
			if c = familyStatus(t.ID, fd, chainStarted); c != nil {
				break
			}
		}
	}
	if c != nil {
		c.Seed = r.seed(proj, t)
	}
	return c
}

// familyStatus is the status change a family of a task.updated decision
// makes, nil for none: a started run makes the task running (any
// status: a task Gordon starts is open again), a blocker wait queued, a
// chain as chainStatus says, an agent's subtasks as subtasksStatus says,
// and the post-merge steps running
// while a step runs, waiting on you for the owner's go or after a
// failure, and done once every step succeeded.
func familyStatus(task int64, fd FamilyDecision, chainStarted bool) *StatusChange {
	switch {
	case fd.Family == run.PostMergeSteps:
		return stepsStatus(task, fd)
	case fd.Family == run.VikunjaSubtasks:
		return subtasksStatus(task, fd)
	case fd.Outcome == Dispatch:
		return change(task, StatusRunning)
	case fd.Outcome != Act:
		return nil
	case fd.Family == run.VikunjaBlockerWait:
		return change(task, StatusQueued, OpenStatuses...)
	case fd.Family == run.VikunjaChain:
		return chainStatus(task, fd, chainStarted)
	}
	return nil
}

// chainHolds are the chain notices that hold a chain for the owner: a
// subtask the owner stopped, a no-agent subtask, a parent with no agent.
var chainHolds = []string{notice.ChainStopped, notice.ChainWaiting, notice.ChainNoAgent}

// chainStatus is the status change of a chain parent's acting family:
// waiting on the owner while a notice holds it and nothing starts or is
// in flight, or while only held or cycle subtasks keep it
// (ReasonChainStuck) or an archived open task does (ReasonChainArchived),
// back to the backlog once
// paused, queued while it waits for the tasks blocking it or its
// subtasks, in review once a top-level chain is complete (a nested one is
// marked done instead), running while it starts or waits for a subtask.
// A chain under way changes only from a status under way, so a decision
// that read it before a pause cannot undo the pause; one a drag just
// started changes from any status (a task Gordon starts is open again).
func chainStatus(task int64, fd FamilyDecision, started bool) *StatusChange {
	from := chainActiveStatuses
	if started {
		from = nil
	}
	held := slices.ContainsFunc(fd.Actions, func(a action.Action) bool {
		return a.Kind == action.PostNotice && slices.Contains(chainHolds, a.Value)
	}) && len(fd.Starts) == 0 && fd.Reason != ReasonChainWaiting
	closes := slices.ContainsFunc(fd.Actions, func(a action.Action) bool { return a.Kind == action.MarkDone })
	switch {
	case held || fd.Reason == ReasonChainStuck || fd.Reason == ReasonChainArchived:
		return change(task, StatusWaitingOnYou, from...)
	case fd.Reason == ReasonChainPaused:
		return change(task, StatusBacklog, chainActiveStatuses...)
	case fd.Reason == ReasonBlocked:
		return change(task, StatusQueued, from...)
	case fd.Reason == ReasonChainComplete && !closes:
		return change(task, StatusReview, from...)
	case fd.Reason == "" || fd.Reason == ReasonChainWaiting:
		return change(task, StatusRunning, from...)
	}
	return nil
}

// subtasksStatus is the status change of a parent's agent subtask
// scheduler: a parent idle (backlog, queued or waiting on the owner) is
// running once its approved subtasks start, as its work is under way;
// a closed one stays closed (the owner's go came after it closed), one
// running or in review stays as it is. A running parent whose subtasks
// all settled waits on the owner (ReasonSubtasksSettled).
func subtasksStatus(task int64, fd FamilyDecision) *StatusChange {
	switch {
	case fd.Outcome == Act && len(fd.Starts) > 0:
		return change(task, StatusRunning, idleStatuses...)
	case fd.Reason == ReasonSubtasksSettled:
		return change(task, StatusWaitingOnYou, StatusRunning)
	}
	return nil
}

// stepsStatus is the status change of a post-merge-steps family.
func stepsStatus(task int64, fd FamilyDecision) *StatusChange {
	switch {
	case fd.Outcome == Dispatch:
		return change(task, StatusRunning, OpenStatuses...)
	case fd.Outcome != Act:
		return nil
	case slices.ContainsFunc(fd.Actions, func(a action.Action) bool { return a.Kind == action.MarkDone }):
		return change(task, StatusDone, OpenStatuses...)
	default:
		return change(task, StatusWaitingOnYou, OpenStatuses...)
	}
}

// followUpStatuses are the statuses a follow-up's run makes running: the
// idle ones, the review ones (the owner asks for a change on a pull
// request in review or ready to merge; the run's end puts it back in
// review while the pull request is open: submit.RunStatus), and the
// closed ones of a task reopened in Vikunja, which Gordon's run opens
// again. A follow-up on a task still closed there changes no status
// (followUpStatus).
var followUpStatuses = slices.Concat(idleStatuses, reviewStatuses, []string{StatusDone, StatusWontDo})

// followUpStatus is the status change of a Vikunja follow-up's family: a
// run started on an idle, in-review or reopened task makes it running; a
// task already running stays as it is, and so does one closed (done or
// won't do) in Vikunja: its answer leaves it closed.
func (r Router) followUpStatus(proj profile.Project, t event.Task, fd FamilyDecision) *StatusChange {
	if fd.Outcome != Dispatch || t.Done {
		return nil
	}
	c := change(t.ID, StatusRunning, followUpStatuses...)
	c.Seed = r.seed(proj, t)
	return c
}

// commandStatus is the status change of a command's decision: a start
// that dispatched makes the task running from any status (a task Gordon
// starts is open again), one waiting for its blockers queued; a cancel
// puts it back in the backlog; a close makes it won't do at once, a
// complete done; a
// run-steps' step run makes it running from any status (run-steps
// refuses a task done in Vikunja, so a closed row is a reopened task's,
// open again); a chain's start makes it running from any status, its
// chain then stepping from that row.
func (r Router) commandStatus(c event.Command, proj profile.Project, t event.Task, res commanded) *StatusChange {
	var s *StatusChange
	switch {
	case c.Name == event.CommandWake:
		return res.status // the wake run's, from an idle status (cmdWake)
	case c.Name == event.CommandStart && res.fd.Outcome == Dispatch:
		s = change(t.ID, StatusRunning)
	case res.fd.Outcome != Act:
		return nil
	case c.Name == event.CommandStart && res.fd.Reason == ReasonBlocked:
		s = change(t.ID, StatusQueued)
	case c.Name == event.CommandStart && res.fd.Reason == ReasonChainStart:
		s = change(t.ID, StatusRunning)
	case c.Name == event.CommandCancel:
		s = change(t.ID, StatusBacklog, OpenStatuses...)
	case c.Name == event.CommandClose:
		s = change(t.ID, StatusWontDo, closeableStatuses...)
	case c.Name == event.CommandComplete:
		s = change(t.ID, StatusDone, completableStatuses...)
	case c.Name == event.CommandDelete:
		// An open task closes as won't do; a closed one keeps its status.
		s = change(t.ID, StatusWontDo, OpenStatuses...)
		s.Delete = true
	case c.Name == event.CommandRunSteps && res.steps != nil:
		s = change(t.ID, StatusRunning)
	default:
		return nil
	}
	s.Seed = r.seed(proj, t)
	return s
}

// linkStatus is the status change of an agent pull request's link to
// its task: opened or reopened, the task is in review; merged, it is done,
// or waits on the owner's go when it bound post-merge steps; closed
// unmerged, its review is over and it waits on the owner. The task is
// changed only while open, and has a row already: its run made it one.
func linkStatus(task int64, fd FamilyDecision, bind *StepBinding, merged bool) *StatusChange {
	switch {
	case fd.Outcome != Act:
		return nil
	case fd.Family == run.PROpen:
		return change(task, StatusReview, StatusBacklog, StatusQueued, StatusRunning, StatusWaitingOnYou)
	case bind != nil:
		return change(task, StatusWaitingOnYou, OpenStatuses...)
	case merged:
		return change(task, StatusDone, OpenStatuses...)
	default:
		return change(task, StatusWaitingOnYou, reviewStatuses...)
	}
}
