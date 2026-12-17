package route

import (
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
	// ReasonNoStartWaiting is an update of a task with no start waiting
	// for its blockers: only a start command starts a run.
	ReasonNoStartWaiting = "no-start-waiting"
	ReasonInProgress     = "in-progress"
	ReasonChain          = "chain-parent"
)

// Notice kinds, as the action keys name them.
const (
	NoticeUnanswered = notice.Unanswered
	NoticePROpen     = notice.PROpen
	NoticeMerged     = notice.Merged
	NoticeMergeSteps = notice.MergeSteps
)

// reactionEyes is the 👀 a GitHub follow-up request gets.
const reactionEyes = "eyes"

// blocked holds why a task cannot start a run.
type blocked struct {
	reason string
}

// assignment returns the task's agent variant: the agent of its row, the
// one assignee a fresh read gives it (KeyedTasks).
func (r Router) assignment(t event.Task) (string, *blocked) {
	agents := r.agents(t)
	if len(agents) == 0 {
		return "", &blocked{reason: ReasonNoAgentAssignee}
	}
	return agents[0], nil
}

// startedStatuses are the row statuses of a task whose start already
// happened: a run under way, its pull request in review, or the owner's
// answer awaited. A start refuses them as in progress; a queued task (a
// start waiting) and an idle or closed one start.
var startedStatuses = []string{StatusRunning, StatusReview, StatusReadyToMerge, StatusWaitingOnYou}

// startBlocker is why a fresh task cannot start the implementation or
// discuss run it waits to start (its row queued: waitingStart), from its
// labels and agent (taskspawners.yaml's filters), never from the
// in-progress label.
func (r Router) startBlocker(t event.Task) *blocked {
	p := r.Config.Policy
	switch {
	case t.Done:
		return &blocked{reason: ReasonTaskDone}
	case t.HasLabel(p.NoAgentLabel):
		return &blocked{reason: ReasonNoAgentLabel}
	case t.HasLabel(p.ChainLabel) && !t.HasLabel(p.DiscussLabel):
		return &blocked{reason: ReasonChain}
	}
	_, b := r.assignment(t)
	return b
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
	status := led.TaskStatus(fresh.ID)
	dec := Decision{Families: []FamilyDecision{r.agentStart(proj, ev, fresh, st.AgentSubtasks, led, status)}}
	for _, f := range []func() (FamilyDecision, bool){
		func() (FamilyDecision, bool) { return r.doneClose(proj, fresh, led) },
		func() (FamilyDecision, bool) { return r.chain(proj, st, led, status) },
		func() (FamilyDecision, bool) { return r.agentSubtasks(proj, st, led) },
		func() (FamilyDecision, bool) { return r.pushCatchUp(fresh, st.PushHead) },
		func() (FamilyDecision, bool) { return r.postMergeSteps(proj, fresh, st, led) },
	} {
		if fd, ok := f(); ok {
			dec.Families = append(dec.Families, fd)
		}
	}
	dec.Requeue = r.requeues(ev, fresh)
	dec.StatusChange = r.updateStatus(proj, fresh, dec.Families)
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

// agentStart decides a task's implementation or discuss run
// (taskspawners.yaml): the start a task waits to make for its blockers,
// decided again on each update (waitingStart); a start command decides
// every other start (cmdStart). Eligible from the task row's status and
// the fresh task, and waiting while a task blocking it is open; a
// dispatched run is announced once submitted. A label-mode run starts
// only on its mode owner's own update (ownerBlocker).
func (r Router) agentStart(proj profile.Project, ev event.Event, fresh event.Task, have *AgentSubtasks, led Ledger, status string) FamilyDecision {
	family, mode, refused := r.startMode(proj, fresh)
	fd := r.family(family, proj.Name)
	if !fresh.Done && !waitingStart(fresh, status) {
		fd.Outcome, fd.Reason = Ignore, ReasonNoStartWaiting
		return fd
	}
	if b := r.startBlocker(fresh); b != nil {
		fd.Outcome, fd.Reason = Ignore, b.reason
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
	id := r.keyed(led, proj, fresh, run.Identity{Family: family, Project: proj.Name, Variant: variant, TaskID: fresh.ID,
		Ops: mode == profile.ModeOps, AWSApply: mode == profile.ModeAWSApply, AnsibleApply: mode == profile.ModeAnsibleApply})
	if rn, submit, ok := r.submit(&fd, led, id, profile.Request{Project: proj.Name, Variant: variant, Mode: mode}); ok {
		r.announce(&fd, fresh, rn, submit)
	}
	return fd
}

// waitingStart reports a start still waiting for its blockers, which
// any update decides again: a queued row of a task with blockers. A
// limit stop also queues its task, but its restart starts it: without
// blockers, a queued row waits for that instead.
func waitingStart(t event.Task, status string) bool {
	return status == StatusQueued && len(t.Relations.BlockedBy) > 0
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
	if reason, _, dup := existing(led, id); dup {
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
