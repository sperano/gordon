package route

import (
	"slices"
	"strconv"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// WontDoLabel is the label a task closed without being implemented
// carries (the owner's convention); a done task's decision reads
// it as the won't-do status.
const WontDoLabel = "Won't Do"

// DetailRemove makes a set-relation action delete its relation.
const DetailRemove = "remove"

// cmdStart is a start, decided from the task row's status and the fresh
// task: the run dispatched at once, the agent assigned first when the
// task has none (the given one, else the project's default). A start waiting for
// its blockers queues the task, which their getting done starts
// (agentStart). A chain starts as startChain says. A chain step (c.Chain,
// a start its parent's chain queued) only fills a task with no agent with
// c.Agent, and starts as startRun and startChain say. An agent's subtask
// the owner has not approved is refused (ReasonProposalNotApproved),
// whoever starts it: only the owner's go approves it. It reports a
// requeue of the task.
func (r Router) cmdStart(fd *FamilyDecision, proj profile.Project, t event.Task, c event.Command, st State, led Ledger) bool {
	p, agent, fallback := r.Config.Policy, c.Agent, st.DefaultAgent
	if c.Chain != 0 {
		agent, fallback = "", c.Agent
	}
	switch _, _, refused := r.startMode(proj, t); {
	case t.Done:
		refuse(fd, ReasonTaskDone)
	case st.AgentSubtasks.Unapproved():
		refuse(fd, ReasonProposalNotApproved)
	case slices.Contains(startedStatuses, led.TaskStatus(t.ID)) && !planningHeldStart(t, proj.Name, st, led):
		refuse(fd, ReasonInProgress)
	case p.NoAgentLabel != "" && t.HasLabel(p.NoAgentLabel):
		refuse(fd, ReasonNoAgentLabel)
	case len(liveRuns(t, led)) > 0:
		fd.Outcome, fd.Reason = Duplicate, ReasonRunActive
	case refused != "":
		refuse(fd, refused)
	case r.opsTask(proj, t) && !opsStarter(c):
		refuse(fd, ReasonOpsNotOwner)
	case r.chainStart(t, c.Chain):
		return r.startChain(fd, t, agent, fallback, c.Chain)
	default:
		r.startRun(fd, proj, t, agent, fallback, c.Chain, led)
	}
	return false
}

// startAgent is the agent a start runs: the task's one agent, else the
// given one, else the fallback, which assign then gives the task (nil
// when it has one). ok is false when fd holds why none can run.
func (r Router) startAgent(fd *FamilyDecision, t event.Task, agent, fallback string) (variant string, assign *action.Action, ok bool) {
	switch agents := r.agents(t); {
	case len(agents) == 1 && agent != "" && agent != agents[0]:
		fd.Outcome, fd.Reason = Conflict, ReasonOtherAgent
	case len(agents) == 1:
		return agents[0], nil, true
	case agent == "" && fallback == "":
		refuse(fd, ReasonNoAgentAssignee)
	default:
		if agent == "" {
			agent = fallback
		}
		if !r.Config.IsAgent(agent) {
			fd.Outcome, fd.Reason = Reject, ReasonUnknownAgent
			return "", nil, false
		}
		a := action.New(action.Assign, action.Task(t.ID), agent)
		return agent, &a, true
	}
	return "", nil, false
}

// startRun dispatches the task's implementation run with its
// agent, after the assignment it needs; with a task blocking it open, it
// only assigns, and the start waits (ReasonBlocked). A chain step's run
// also waits for its parent's auto-merge label, and once submitted posts
// the parent's chain-started notice: queued in the decision that makes
// the task running (or queued, when its start waits for its blockers,
// which the chain counts in flight: inFlight), it never lands before the
// row says the chain started it.
func (r Router) startRun(fd *FamilyDecision, proj profile.Project, t event.Task, agent, fallback string, parent int64, led Ledger) {
	variant, assign, ok := r.startAgent(fd, t, agent, fallback)
	if !ok {
		return
	}
	var pre []action.Action
	if assign != nil {
		pre = append(pre, *assign)
	}
	pre = chained(append(pre, r.chainSync(t, parent)...))
	fd.Actions = append(fd.Actions, pre...)
	if len(t.OpenBlockers()) > 0 {
		fd.Outcome, fd.Reason = Act, ReasonBlocked
		if parent != 0 {
			note := chainStartedNotice(parent, t.ID)
			if len(pre) > 0 {
				note = note.WaitFor(pre[len(pre)-1])
			}
			fd.Actions = append(fd.Actions, note)
		}
		return
	}
	family, mode, _ := r.startMode(proj, t)
	id := taskLed(t, opsIdentity(run.Identity{Family: family, Project: proj.Name, Variant: variant,
		TaskID: t.ID}, mode))
	rn, submit, ok := r.submit(fd, led, id, profile.Request{Project: proj.Name, Variant: variant, Mode: mode, Effort: t.Effort})
	if !ok {
		fd.Actions = nil
		return
	}
	if len(pre) > 0 {
		// The run starts once its task is set up.
		i := slices.IndexFunc(fd.Actions, func(a action.Action) bool { return a.Key == submit.Key })
		fd.Actions[i] = submit.WaitFor(pre[len(pre)-1])
		submit = fd.Actions[i]
	}
	r.announce(fd, t, rn, submit)
	if parent != 0 {
		fd.Actions = append(fd.Actions, chainStartedNotice(parent, t.ID).WaitFor(submit))
	}
}

// cmdCancel is a cancel, decided from the task row's status and the
// ledger: the task's live runs stopped, under the cancel command's stop
// notice, or a start still waiting for its blockers dropped, or a chain
// under way paused (the task goes back to the backlog: commandStatus).
// Out of review it stops the task's agent runs with the pull-request
// runs it leads, and a dropped start or a paused chain stops them too
// (pause). In review, or with none of these, it stops only those
// pull-request runs (follow-ups, reviews, conflict runs), under the
// pull-request stop notice, leaving the task's status
// (ReasonPRRunsStopped). It is refused with no-live-agent when there is
// nothing to stop, and with pr-open in review.
func (r Router) cmdCancel(fd *FamilyDecision, t event.Task, led Ledger) {
	status := led.TaskStatus(t.ID)
	agents, prs := liveRuns(t, led), livePRRuns(t, led)
	switch {
	case t.Done:
		refuse(fd, ReasonTaskDone)
	case len(agents) > 0 && !inReview(status):
		r.stopRuns(fd, t, append(agents, prs...), notice.CancelStop)
		fd.Outcome = Act
	case r.chainStart(t, 0) && slices.Contains(chainActiveStatuses, status):
		r.pause(fd, t, prs, ReasonChainPaused)
	case status == StatusQueued:
		r.pause(fd, t, prs, ReasonBlocked)
	case len(prs) > 0:
		r.stopRuns(fd, t, prs, notice.PRRunsStop)
		fd.Outcome, fd.Reason = Act, ReasonPRRunsStopped
	case inReview(status):
		refuse(fd, ReasonPROpen)
	default:
		refuse(fd, ReasonNoLiveAgent)
	}
}

// pause is a cancel with no agent run live that drops a start waiting
// for its blockers or pauses a chain under way (reason): the live
// pull-request runs its task leads (prs) are stopped with it, under the
// cancel command's stop notice, as the task goes back to the backlog.
// No chain or queued status is in review, so none of them is left live.
func (r Router) pause(fd *FamilyDecision, t event.Task, prs []string, reason string) {
	if len(prs) > 0 {
		r.stopRuns(fd, t, prs, notice.CancelStop)
	}
	fd.Outcome, fd.Reason = Act, reason
}

// cmdClose is a close as won't do: the live runs cancelled, then the Won't Do label and the task marked done.
func (r Router) cmdClose(fd *FamilyDecision, t event.Task, led Ledger) {
	if t.Done {
		refuse(fd, ReasonTaskDone)
		return
	}
	target := action.Task(t.ID)
	label := action.New(action.AddLabel, target, WontDoLabel)
	if live := liveRuns(t, led); len(live) > 0 {
		label = label.WaitFor(r.cancelRuns(fd, t, live))
	}
	fd.Outcome = Act
	fd.Actions = append(fd.Actions, label, action.New(action.MarkDone, target, "").WaitFor(label))
}

// cmdComplete is a close as done: the live runs cancelled, then the task marked done, without the Won't Do label:
// one left from an earlier close as won't do is removed first, or the
// task would end as won't do.
func (r Router) cmdComplete(fd *FamilyDecision, t event.Task, led Ledger) {
	if t.Done {
		refuse(fd, ReasonTaskDone)
		return
	}
	target := action.Task(t.ID)
	var first *action.Action
	if live := liveRuns(t, led); len(live) > 0 {
		cancel := r.cancelRuns(fd, t, live)
		first = &cancel
	}
	if t.HasLabel(WontDoLabel) {
		unlabel := action.New(action.RemoveLabel, target, WontDoLabel)
		if first != nil {
			unlabel = unlabel.WaitFor(*first)
		}
		fd.Actions = append(fd.Actions, unlabel)
		first = &unlabel
	}
	done := action.New(action.MarkDone, target, "")
	if first != nil {
		done = done.WaitFor(*first)
	}
	fd.Outcome = Act
	fd.Actions = append(fd.Actions, done)
}

// cmdReReview is a re-review: the task's open pull request at its fresh
// head, which the review family decides as a synchronize (a review of a
// head already reviewed stays a duplicate there). It returns that pull
// request.
func (r Router) cmdReReview(fd *FamilyDecision, pr *event.PullRequest) *event.PullRequest {
	switch {
	case pr == nil:
		refuse(fd, ReasonNoPullRequest)
	case pr.State != event.PullRequestOpen:
		refuse(fd, ReasonPullRequestClosed)
	case pr.Draft:
		refuse(fd, ReasonDraft)
	default:
		fd.Outcome = Act
		return pr
	}
	return nil
}

// cmdMergeWhenGreen is a merge when green: the auto-merge label as its
// trusted creator made it, which the readiness family merges the task's
// pull request on once its head is ready.
func (r Router) cmdMergeWhenGreen(fd *FamilyDecision, t event.Task) {
	p := r.Config.Policy
	switch {
	case !r.autoMergeOn():
		refuse(fd, ReasonAutoMergeOff)
	case t.Done:
		refuse(fd, ReasonTaskDone)
	case t.LabelBy(p.AutoMergeLabel, p.AutoMergeLabelCreator):
		fd.Outcome, fd.Reason = Duplicate, ReasonAutoMergeSet
	default:
		label := action.New(action.AddLabel, action.Task(t.ID), p.AutoMergeLabel)
		label.Detail = DetailTrusted
		fd.Outcome, fd.Actions = Act, []action.Action{label}
	}
}

// cmdCancelMergeWhenGreen turns a merge when green off: the auto-merge
// label taken off, so the readiness family no longer merges the task's
// pull request. A task without the label as its trusted creator made it
// has auto merge off already.
func (r Router) cmdCancelMergeWhenGreen(fd *FamilyDecision, t event.Task) {
	p := r.Config.Policy
	switch {
	case !r.autoMergeOn():
		refuse(fd, ReasonAutoMergeOff)
	case t.Done:
		refuse(fd, ReasonTaskDone)
	case !t.LabelBy(p.AutoMergeLabel, p.AutoMergeLabelCreator):
		fd.Outcome, fd.Reason = Duplicate, ReasonAutoMergeUnset
	default:
		unlabel := action.New(action.RemoveLabel, action.Task(t.ID), p.AutoMergeLabel)
		fd.Outcome, fd.Actions = Act, []action.Action{unlabel}
	}
}

// autoMergeOn reports an auto-merge label and its trusted creator
// configured: without both, nothing sets auto-merge.
func (r Router) autoMergeOn() bool {
	p := r.Config.Policy
	return p.AutoMergeLabel != "" && p.AutoMergeLabelCreator != ""
}

// cmdSetRelation adds or removes a relation of the task, unless
// the fresh task already has it as asked. A parent or a blocker that
// would close a cycle is refused: the fresh task already stands the
// other way to the other task, or Gordon's stored relations lead back
// from it (st.RelationCycle). Any two tasks may be related, whatever
// their projects.
func (r Router) cmdSetRelation(fd *FamilyDecision, t event.Task, rel event.CommandRelation, st State) {
	if hasRelation(t, rel) != rel.Remove {
		fd.Outcome, fd.Reason = Duplicate, ReasonRelationSet
		return
	}
	if closesCycle(t, rel, st) {
		refuse(fd, ReasonRelationCycle)
		return
	}
	a := action.New(action.SetRelation, action.Task(t.ID),
		RelationValue(rel.Kind.ActionKind(), rel.Other))
	if rel.Remove {
		a.Key += ":" + DetailRemove
		a.Detail = DetailRemove
	}
	fd.Outcome, fd.Actions = Act, []action.Action{a}
}

// Edge is a directed relation as Gordon stores it: From's parent, or its
// blocker, is To.
type Edge struct {
	// Kind is event.RelationParent or event.RelationBlockedBy.
	Kind     event.RelationKind
	From, To int64
}

// RelationEdge is the edge a set-relation command adds, by task
// id; ok is false for any other command, a removal and a related
// relation, which close no cycle.
func RelationEdge(c event.Command) (e Edge, ok bool) {
	rel := c.Relation
	if c.Name != event.CommandSetRelation || rel == nil || rel.Remove {
		return Edge{}, false
	}
	switch rel.Kind {
	case event.RelationParent:
		return Edge{Kind: event.RelationParent, From: c.Task, To: rel.Other}, true
	case event.RelationSubtask:
		return Edge{Kind: event.RelationParent, From: rel.Other, To: c.Task}, true
	case event.RelationBlockedBy:
		return Edge{Kind: event.RelationBlockedBy, From: c.Task, To: rel.Other}, true
	case event.RelationBlocking:
		return Edge{Kind: event.RelationBlockedBy, From: rel.Other, To: c.Task}, true
	}
	return Edge{}, false
}

// inverseKinds are the kind that stands the other way of each directed
// kind.
var inverseKinds = map[event.RelationKind]event.RelationKind{
	event.RelationParent: event.RelationSubtask, event.RelationSubtask: event.RelationParent,
	event.RelationBlockedBy: event.RelationBlocking, event.RelationBlocking: event.RelationBlockedBy}

// closesCycle reports a parent or a blocker rel adds closing a cycle:
// the fresh task already stands the other way to rel's other task (its
// subtask asked as its parent, a task it blocks asked as its blocker),
// or the stored relations lead back from it.
func closesCycle(t event.Task, rel event.CommandRelation, st State) bool {
	inverse, directed := inverseKinds[rel.Kind]
	if !directed || rel.Remove {
		return false
	}
	return hasRelation(t, event.CommandRelation{Kind: inverse, Other: rel.Other}) ||
		st.RelationCycle != nil && *st.RelationCycle
}

// RelationValue is a set-relation action's value: the relation kind and the
// other task, "<kind>:<other>".
func RelationValue(kind string, other int64) string {
	return kind + ":" + strconv.FormatInt(other, 10)
}

// hasRelation reports whether the fresh task relates to rel's other task
// as rel's kind says.
func hasRelation(t event.Task, rel event.CommandRelation) bool {
	var rels []event.Related
	switch rel.Kind {
	case event.RelationParent:
		rels = t.Relations.Parents
	case event.RelationSubtask:
		rels = t.Relations.Subtasks
	case event.RelationBlockedBy:
		rels = t.Relations.BlockedBy
	case event.RelationBlocking:
		rels = t.Relations.Blocking
	case event.RelationRelated:
		rels = t.Relations.Related
	}
	return slices.ContainsFunc(rels, func(o event.Related) bool { return o.ID == rel.Other })
}
