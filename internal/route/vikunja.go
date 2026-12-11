package route

import (
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Vikunja eligibility reasons. The ones a follow-up shares are also the
// legacy unanswered-notice reasons (unanswered_notice.reasons()).
const (
	ReasonProjectNotConfigured = "project-not-configured"
	ReasonTaskDone             = "task-done"
	ReasonNoAgentLabel         = "no-agent-label"
	ReasonNoAgentAssignee      = "no-agent-assignee"
	ReasonMultipleAgents       = "multiple-agent-assignees"
	ReasonNotInDoing           = "not-in-doing"
	// ReasonStayedInDoing is an update of a card already in Doing: only
	// its move into Doing starts a run.
	ReasonStayedInDoing = "stayed-in-doing"
	ReasonInProgress    = "in-progress"
	ReasonChain         = "chain-parent"
)

// Notice kinds, as the action keys name them.
const (
	NoticeUnanswered = notice.Unanswered
	NoticePROpen     = notice.PROpen
	NoticeMerged     = notice.Merged
	NoticeMergeSteps = notice.MergeSteps
)

// reactionEyes is the 👀 a follow-up request gets.
const reactionEyes = "eyes"

// reactionTalk is the 💬 a discuss follow-up request also gets: it says
// the agent answers read-only, in place of a comment saying so.
const reactionTalk = "speech_balloon"

// blocked holds why a task cannot start a run, and whether that is a
// conflict rather than plain ineligibility.
type blocked struct {
	reason   string
	conflict bool
}

// assignment returns the task's single agent variant.
func (r Router) assignment(t event.Task) (string, *blocked) {
	switch agents := r.agents(t); len(agents) {
	case 0:
		return "", &blocked{reason: ReasonNoAgentAssignee}
	case 1:
		return agents[0], nil
	default:
		return "", &blocked{reason: ReasonMultipleAgents, conflict: true}
	}
}

// startedStatuses are the row statuses of a task whose start already
// happened: a run under way, its pull request in review, or the owner's
// answer awaited. A start refuses them as in progress; a queued task (a
// start waiting) and an idle or closed one start.
var startedStatuses = []string{StatusRunning, StatusReview, StatusReadyToMerge, StatusWaitingOnYou}

// startBlocker is why a task cannot start an implementation or discuss
// run, from its row's status and its fresh labels and assignees
// (taskspawners.yaml's filters), never from its bucket or the in-progress
// label.
func (r Router) startBlocker(t event.Task, status string) *blocked {
	p := r.Config.Policy
	switch {
	case t.Done:
		return &blocked{reason: ReasonTaskDone}
	case slices.Contains(startedStatuses, status):
		return &blocked{reason: ReasonInProgress}
	case t.HasLabel(p.NoAgentLabel):
		return &blocked{reason: ReasonNoAgentLabel}
	case t.HasLabel(p.ChainLabel) && !t.HasLabel(p.DiscussLabel):
		return &blocked{reason: ReasonChain}
	}
	_, b := r.assignment(t)
	return b
}

// judge turns the blockers of the event's snapshot and of the fresh state
// into an outcome: blocked now but not when sent is stale.
func judge(fd *FamilyDecision, sent, now *blocked) bool {
	if now == nil {
		return true
	}
	fd.Reason = now.reason
	switch {
	case now.conflict:
		fd.Outcome = Conflict
	case sent == nil:
		fd.Outcome = Stale
	default:
		fd.Outcome = Ignore
	}
	return false
}

func (r Router) taskUpdated(ev event.Event, st State, led Ledger) Decision {
	proj, ok := r.Config.Project(ev.Vikunja.Task.ProjectID)
	if !ok {
		return r.unconfiguredDone(ev, st)
	}
	if st.Task == nil {
		return Decision{Outcome: Retry, Reason: ReasonStateUnavailable}
	}
	if proj, ok, _ = r.projectOf(ev.Vikunja.Task.ProjectID, st.Task); !ok {
		return Decision{Outcome: Stale, Reason: ReasonProjectNotConfigured}
	}
	fresh := *st.Task
	mv := r.move(fresh, led)
	start := r.agentStart(proj, ev, fresh, st.AgentSubtasks, led, mv)
	dec := Decision{Families: []FamilyDecision{start}, Doing: &mv.mark}
	for _, f := range []func() (FamilyDecision, bool){
		func() (FamilyDecision, bool) { return r.blockerWait(proj, fresh, start, mv.mark) },
		func() (FamilyDecision, bool) { return r.doingUnassigned(proj, fresh, mv) },
		func() (FamilyDecision, bool) { return r.dragCancel(proj, fresh, led, mv) },
		func() (FamilyDecision, bool) { return r.doneClose(proj, fresh, led) },
		func() (FamilyDecision, bool) { return r.chain(proj, st, led, mv) },
		func() (FamilyDecision, bool) { return r.agentSubtasks(proj, st) },
		func() (FamilyDecision, bool) { return r.pushCatchUp(fresh, st.PushHead) },
		func() (FamilyDecision, bool) { return r.postMergeSteps(proj, fresh, st, led) },
	} {
		if fd, ok := f(); ok {
			dec.Families = append(dec.Families, fd)
		}
	}
	dec.Requeue = r.requeues(ev, fresh)
	dec.StatusChange = r.updateStatus(proj, fresh, dec.Families, chainStarted(mv))
	dec.Card = card(fresh)
	return dec
}

// unconfiguredDone ignores a task of an unconfigured project, but a done
// one still requeues the configured tasks it blocked (blockers count in
// any project) and its configured parents. An unread one requeues
// nothing.
func (r Router) unconfiguredDone(ev event.Event, st State) Decision {
	dec := Decision{Outcome: Ignore, Reason: ReasonProjectNotConfigured}
	if st.Task != nil && st.Task.Done {
		dec.Requeue = r.requeues(ev, *st.Task)
	}
	return dec
}

// agentStart decides a task's implementation, discuss or label-mode run
// (taskspawners.yaml): the start command a card moved into Doing sends,
// or the start a task still waits to make for its blockers, decided again
// on each update (waitingStart); a card dragged back to the backlog
// starts nothing. Eligible
// from the task row's status and the fresh task, and waiting while a task
// blocking it is open; a dispatched run is announced once submitted.
func (r Router) agentStart(proj profile.Project, ev event.Event, fresh event.Task, have *AgentSubtasks, led Ledger, mv move) FamilyDecision {
	family, mode, refused := r.startMode(proj, fresh)
	fd := r.family(family, proj.Name)
	if !fresh.Done && !mv.entered && !waitingStart(fresh, mv) {
		fd.Outcome, fd.Reason = Ignore, ReasonNotInDoing
		if mv.mark.InDoing {
			fd.Reason = ReasonStayedInDoing
		}
		return fd
	}
	if !judge(&fd, r.startBlocker(ev.Vikunja.Task, mv.status), r.startBlocker(fresh, mv.status)) {
		return fd
	}
	if have.Unapproved() {
		fd.Outcome, fd.Reason = Ignore, ReasonProposalNotApproved
		return fd
	}
	lm, labelMode := r.Config.LabelMode(mode)
	if refused == "" && labelMode {
		refused = ownerBlocker(lm, ev.Actor, fresh)
	}
	if refused != "" {
		fd.Outcome, fd.Reason = Ignore, refused
		return fd
	}
	// A label-mode run starts on the owner's event or never (a requeue
	// has no doer), so it does not wait in Gordon: its pod waits for the
	// blockers (its template's wait-for-blockers), as legacy's ops run did.
	if !labelMode && len(fresh.OpenBlockers()) > 0 {
		fd.Outcome, fd.Reason = Ignore, ReasonBlocked
		return fd
	}
	variant, _ := r.assignment(fresh)
	id := run.Identity{Family: family, Project: proj.Name, Variant: variant, TaskID: fresh.ID,
		GordonTaskID: led.RunTask(fresh.ID), Ops: mode == profile.ModeOps, AWSApply: mode == profile.ModeAWSApply, AnsibleApply: mode == profile.ModeAnsibleApply}
	if rn, submit, ok := r.submit(&fd, led, id, profile.Request{Project: proj.Name, Variant: variant, Mode: mode}); ok {
		r.announce(&fd, fresh, rn, submit)
	}
	return fd
}

// waitingStart reports a start still waiting for its blockers, which
// any update but the drag back decides again: a queued row of a task
// with blockers. A limit stop also queues its task, but its restart
// starts it: without blockers, a queued row waits for that instead.
func waitingStart(t event.Task, mv move) bool {
	return mv.status == StatusQueued && !mv.left && len(t.Relations.BlockedBy) > 0
}

// projectOf is the task's configured project: the fresh task's when it
// moved since the delivery (into a configured project too), so a run
// takes its new project's profile and Task name. moved reports a move
// from a configured project out of the configured projects.
func (r Router) projectOf(sent int64, fresh *event.Task) (p profile.Project, ok, moved bool) {
	p, ok = r.Config.Project(sent)
	if fresh == nil || fresh.ProjectID == sent {
		return p, ok, false
	}
	wasConfigured := ok
	p, ok = r.Config.Project(fresh.ProjectID)
	return p, ok, wasConfigured && !ok
}

// submit resolves and deduplicates one run; on success fd dispatches it
// and submit is its submission, which the run's start notice waits for.
func (r Router) submit(fd *FamilyDecision, led Ledger, id run.Identity, req profile.Request) (Run, action.Action, bool) {
	if reason, dup := existing(led, id.Name()); dup {
		fd.Outcome, fd.Reason = Duplicate, reason
		return Run{}, action.Action{}, false
	}
	rn, ok := r.resolved(fd, id, req)
	if !ok {
		return Run{}, action.Action{}, false
	}
	submit := action.New(action.SubmitTask, action.KelosTask(KelosNamespace, rn.Name), "")
	fd.Outcome = Dispatch
	fd.Runs = append(fd.Runs, rn)
	fd.Actions = append(fd.Actions, submit)
	return rn, submit, true
}
