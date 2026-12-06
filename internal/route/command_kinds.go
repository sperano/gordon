package route

import (
	"slices"
	"strconv"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// WontDoLabel is the label a task closed without being implemented
// carries (the owner's Vikunja convention); a done task's decision reads
// it as the won't-do status.
const WontDoLabel = "Won't Do"

// DetailRemove makes a set-relation action delete its relation.
const DetailRemove = "remove"

// cmdStart is a start, decided from the task row's status and the fresh
// task: the run dispatched at once, the agent assigned first when the
// task has none (the given one, else the project's default). Its claim
// moves the card into Doing once the Task is submitted; a start waiting
// for its blockers queues the task, which their getting done starts
// (agentStart). A chain parent is still started by its move into Doing,
// which its chain acts on: a card already there is requeued instead,
// since a move to where it is changes nothing. It reports that requeue.
func (r Router) cmdStart(fd *FamilyDecision, proj profile.Project, t event.Task, agent, fallback string, led Ledger) bool {
	p := r.Config.Policy
	switch _, _, refused := r.startMode(proj, t); {
	case t.Done:
		refuse(fd, ReasonTaskDone)
	case slices.Contains(startedStatuses, led.TaskStatus(t.ID)):
		refuse(fd, ReasonInProgress)
	case p.NoAgentLabel != "" && t.HasLabel(p.NoAgentLabel):
		refuse(fd, ReasonNoAgentLabel)
	case len(liveRuns(t, led)) > 0:
		fd.Outcome, fd.Reason = Duplicate, ReasonRunActive
	case refused != "":
		refuse(fd, refused)
	case r.labelMode(proj, t):
		refuse(fd, ReasonLabelModeStart)
	case p.ChainLabel != "" && t.HasLabel(p.ChainLabel) && !t.HasLabel(p.DiscussLabel):
		return r.startChain(fd, t, agent, fallback)
	default:
		r.startRun(fd, proj, t, agent, fallback, led)
	}
	return false
}

// labelMode reports a task whose start runs in a label mode.
func (r Router) labelMode(proj profile.Project, t event.Task) bool {
	_, ok := r.Config.LabelMode(r.TaskMode(proj, t))
	return ok
}

// startAgent is the agent a start runs: the task's one agent, else the
// given one, else the fallback, which assign then gives the task (nil
// when it has one). ok is false when fd holds why none can run.
func (r Router) startAgent(fd *FamilyDecision, t event.Task, agent, fallback string) (variant string, assign *action.Action, ok bool) {
	switch agents := r.agents(t); {
	case len(agents) > 1:
		fd.Outcome, fd.Reason = Conflict, ReasonMultipleAgents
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
		a := action.New(action.Assign, action.VikunjaTask(t.ID), agent)
		return agent, &a, true
	}
	return "", nil, false
}

// startRun dispatches the task's implementation or discuss run with its
// agent, after the assignment it needs; with a task blocking it open, it
// only assigns, and the start waits (ReasonBlocked).
func (r Router) startRun(fd *FamilyDecision, proj profile.Project, t event.Task, agent, fallback string, led Ledger) {
	variant, assign, ok := r.startAgent(fd, t, agent, fallback)
	if !ok {
		return
	}
	if assign != nil {
		fd.Actions = append(fd.Actions, *assign)
	}
	if len(t.OpenBlockers()) > 0 {
		fd.Outcome, fd.Reason = Act, ReasonBlocked
		return
	}
	family, mode, _ := r.startMode(proj, t)
	id := run.Identity{Family: family, Project: proj.Name, Variant: variant, TaskID: t.ID}
	rn, submit, ok := r.submit(fd, led, id, profile.Request{Project: proj.Name, Variant: variant, Mode: mode})
	if !ok {
		fd.Actions = nil
		return
	}
	if assign != nil {
		// The run starts once its task is assigned to its agent.
		i := slices.IndexFunc(fd.Actions, func(a action.Action) bool { return a.Key == submit.Key })
		fd.Actions[i] = submit.WaitFor(*assign)
		submit = fd.Actions[i]
	}
	r.claim(fd, t, rn, submit, DetailUnlessDone)
}

// startChain assigns the agent when the chain parent has none, then
// moves its card into Doing; a card already there with its one agent is
// requeued instead, and one there with no agent gets the agent assigned
// and the move like any other.
func (r Router) startChain(fd *FamilyDecision, t event.Task, agent, fallback string) bool {
	assigned := len(r.agents(t)) == 1
	_, assign, ok := r.startAgent(fd, t, agent, fallback)
	switch {
	case !ok:
	case assigned && r.inDoing(t):
		fd.Outcome, fd.Reason = Act, ReasonRequeued
		return true
	default:
		move := action.New(action.MoveBucket, action.VikunjaTask(t.ID), r.Config.Policy.DoingBucket)
		if assign != nil {
			fd.Actions = append(fd.Actions, *assign)
			move = move.WaitFor(*assign)
		}
		fd.Outcome = Act
		fd.Actions = append(fd.Actions, move)
	}
	return false
}

// cmdCancel is a cancel, decided from the task row's status and the
// ledger: the task's live runs stopped as a drag back to the backlog
// stops them, or a start still waiting for its blockers dropped (the
// task goes back to the backlog: commandStatus). A card in Doing is
// then moved to the backlog, so the board shows the row's status and a
// later drag into Doing starts it again. It is refused with
// no-live-agent when there is neither, and with pr-open in review.
func (r Router) cmdCancel(fd *FamilyDecision, t event.Task, led Ledger) {
	status := led.TaskStatus(t.ID)
	var cancel *action.Action
	switch live := liveRuns(t, led); {
	case t.Done:
		refuse(fd, ReasonTaskDone)
		return
	case status == StatusReview:
		refuse(fd, ReasonPROpen)
		return
	case len(live) > 0:
		c := r.stopRuns(fd, t, live)
		cancel = &c
		fd.Outcome = Act
	case status == StatusQueued:
		fd.Outcome, fd.Reason = Act, ReasonBlocked
	default:
		refuse(fd, ReasonNoLiveAgent)
		return
	}
	r.leaveDoing(fd, t, cancel)
}

// leaveDoing moves a cancelled task's card from Doing to the backlog,
// after the runs' cancellation when there is one: the update it causes
// is then a drag back with no live run left. A card elsewhere, or a
// policy with no backlog bucket, gets no move.
func (r Router) leaveDoing(fd *FamilyDecision, t event.Task, cancel *action.Action) {
	backlog := r.Config.Policy.BacklogBucket
	if backlog == "" || !r.inDoing(t) {
		return
	}
	move := action.New(action.MoveBucket, action.VikunjaTask(t.ID), backlog)
	if cancel != nil {
		move = move.WaitFor(*cancel)
	}
	fd.Actions = append(fd.Actions, move)
}

// cmdClose is a close as won't do: the live runs cancelled as a drag
// cancels them, then the Won't Do label and the task marked done, whose
// update takes the in-progress label off (doneClose).
func (r Router) cmdClose(fd *FamilyDecision, t event.Task, led Ledger) {
	if t.Done {
		refuse(fd, ReasonTaskDone)
		return
	}
	target := action.VikunjaTask(t.ID)
	label := action.New(action.AddLabel, target, WontDoLabel)
	if live := liveRuns(t, led); len(live) > 0 {
		label = label.WaitFor(r.cancelRuns(fd, t, live))
	}
	fd.Outcome = Act
	fd.Actions = append(fd.Actions, label, action.New(action.MarkDone, target, "").WaitFor(label))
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
	case p.AutoMergeLabel == "" || p.AutoMergeLabelCreator == "":
		refuse(fd, ReasonAutoMergeOff)
	case t.Done:
		refuse(fd, ReasonTaskDone)
	case t.LabelBy(p.AutoMergeLabel, p.AutoMergeLabelCreator):
		fd.Outcome, fd.Reason = Duplicate, ReasonAutoMergeSet
	default:
		label := action.New(action.AddLabel, action.VikunjaTask(t.ID), p.AutoMergeLabel)
		label.Detail = DetailTrusted
		fd.Outcome, fd.Actions = Act, []action.Action{label}
	}
}

// cmdSetRelation adds or removes a relation of the task in Vikunja, unless
// the fresh task already has it as asked.
func (r Router) cmdSetRelation(fd *FamilyDecision, t event.Task, rel event.CommandRelation) {
	if hasRelation(t, rel) != rel.Remove {
		fd.Outcome, fd.Reason = Duplicate, ReasonRelationSet
		return
	}
	a := action.New(action.SetRelation, action.VikunjaTask(t.ID),
		RelationValue(rel.Kind.VikunjaKind(), rel.Other))
	if rel.Remove {
		a.Key += ":" + DetailRemove
		a.Detail = DetailRemove
	}
	fd.Outcome, fd.Actions = Act, []action.Action{a}
}

// RelationValue is a set-relation action's value: Vikunja's relation
// kind and the other task, "<kind>:<other>".
func RelationValue(vikunjaKind string, other int64) string {
	return vikunjaKind + ":" + strconv.FormatInt(other, 10)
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
