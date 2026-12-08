package route

import (
	"regexp"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Command refusal reasons, besides the shared ones (task-done,
// in-progress, no-agent-label, no-agent-assignee, multiple-agent-assignees,
// conflicting-label-modes, no-live-agent, pr-open, no-open-pull-request,
// pull-request-closed, draft) and the shared duplicate run-active.
const (
	// ReasonLabelModeStart refuses a start of a label-mode task (ops,
	// aws-apply, ansible-apply): such a run starts only on its owner's own
	// move into Doing, never on Gordon's.
	ReasonLabelModeStart = "label-mode-needs-owner"
	// ReasonUnknownAgent refuses a start naming a user that is no agent.
	ReasonUnknownAgent = "unknown-agent"
	// ReasonOtherAgent refuses a start naming an agent while another one
	// is assigned.
	ReasonOtherAgent = "other-agent-assigned"
	// ReasonAutoMergeOff refuses a merge-when-green without an auto-merge
	// label and its trusted creator configured.
	ReasonAutoMergeOff = "auto-merge-not-configured"
	// ReasonAutoMergeSet is a merge-when-green on a task that already
	// carries the trusted auto-merge label.
	ReasonAutoMergeSet = "auto-merge-set"
	// ReasonRelationSet is a set-relation whose relation is already as
	// asked.
	ReasonRelationSet = "relation-set"
	// ReasonRelationCycle refuses a set-relation that would close a
	// cycle: a task blocked by one that waits for it, or the parent of
	// one of its own ancestors.
	ReasonRelationCycle = "relation-cycle"
)

// DetailTrusted adds a label only as created by the trusted auto-merge
// label creator (profile.Policy.AutoMergeLabelCreator).
const DetailTrusted = "trusted-creator"

// ReviewRequest asks for a synthetic pull_request synchronize of
// PullRequest at its head: the review family decides it from fresh state
// as it decides GitHub's own. GUID names it (github/delivery/<guid>).
type ReviewRequest struct {
	PullRequest event.PullRequest `json:"pull_request"`
	GUID        string            `json:"guid"`
}

// reviewGUIDPrefix starts a re-review's synthetic delivery GUID; the
// command's request key follows, so each command queues its own.
const reviewGUIDPrefix = "gordon-command/"

// wordCommand matches a one-word `/gordon <command>` comment: the
// trigger, one word and nothing else, in Vikunja's HTML paragraph or bare.
var wordCommand = regexp.MustCompile(`^(?:<p>)?\s*(\S+)\s+([a-z-]+)\s*(?:</p>)?$`)

// WordCommand is the command a one-word `/gordon <command>` comment
// sends, false for any other comment (a follow-up).
func WordCommand(body, trigger string) (event.CommandName, bool) {
	m := wordCommand.FindStringSubmatch(strings.TrimSpace(body))
	if m == nil || m[1] != trigger {
		return "", false
	}
	name := event.CommandName(m[2])
	return name, slices.Contains(event.WordCommands, name)
}

// commandReads is what command c on task reads besides its task.
func commandReads(task int64, c event.Command) Reads {
	_, cycle := RelationEdge(c)
	name := c.Name
	subtasks := slices.Contains(event.SubtaskCommands, name) || name == event.CommandCreateSubtask
	return Reads{Task: task, OwnerRequest: true, TaskPullRequest: name == event.CommandReReview,
		ProjectDefaults: name == event.CommandStart, Steps: name == event.CommandRunSteps, RelationCycle: cycle,
		AgentSubtasks: subtasks && name != event.CommandWake || name == event.CommandStart, Wake: name == event.CommandWake,
		SubtaskDefaults: name == event.CommandCreateSubtasks || name == event.CommandCreateSubtask}
}

// commanded is a routed command: its family and what it asks the store
// to queue.
type commanded struct {
	fd FamilyDecision
	// task and project are the fresh task's ids, which a requeue names.
	task, project int64
	requeue       bool
	review        *event.PullRequest
	// steps is a run-steps' family: the step run it dispatches.
	steps *FamilyDecision
	// status is the task's status change.
	status *StatusChange
	// subtasks are an agent-created subtask command's writes.
	subtasks *SubtaskWrites
	// notice is a wake's family posting what happened to each subtask,
	// whatever its run's family becomes.
	notice *FamilyDecision
}

// command routes a /v2/ API command from the fresh task.
func (r Router) command(ev event.Event, st State, led Ledger) Decision {
	if led.HandledRequest(ev.RequestKey) {
		return Decision{Outcome: Duplicate, Reason: ReasonRequestHandled}
	}
	if st.Task == nil {
		return Decision{Outcome: Retry, Reason: ReasonStateUnavailable}
	}
	proj, ok := r.Config.Project(st.Task.ProjectID)
	if !ok {
		return Decision{Outcome: Ignore, Reason: ReasonProjectNotConfigured}
	}
	if ev.Command.Name == event.CommandDo {
		return r.cmdDo(ev, proj, *st.Task, led)
	}
	res := r.runCommand(*ev.Command, proj, *st.Task, st, led)
	res.status = r.commandStatus(*ev.Command, proj, *st.Task, res)
	return r.commandDecision(ev, res)
}

// commandComment routes a one-word `/gordon <command>` comment of the
// owner: the command with the comment's 👀, or the unanswered notice
// naming why it was refused.
func (r Router) commandComment(ev event.Event, st State, led Ledger, name event.CommandName) Decision {
	if led.HandledRequest(ev.RequestKey) {
		return Decision{Outcome: Duplicate, Reason: ReasonRequestHandled}
	}
	if _, known := r.Config.Project(ev.Vikunja.Task.ProjectID); known && st.Task == nil {
		return Decision{Outcome: Retry, Reason: ReasonStateUnavailable}
	}
	c, task := ev.Vikunja.Comment, ev.Vikunja.Task.ID
	react := action.New(action.React, action.VikunjaComment(c.ID), reactionEyes)
	proj, known, moved := r.projectOf(ev.Vikunja.Task.ProjectID, st.Task)
	if !known {
		fd, o := r.family(run.TaskCommand, ""), Ignore
		if moved {
			o = Stale
		}
		unanswered(&fd, o, ReasonProjectNotConfigured, task, c.ID, react)
		return Decision{Families: []FamilyDecision{fd}}
	}
	cmd := event.Command{Task: task, Name: name}
	res := r.runCommand(cmd, proj, *st.Task, st, led)
	res.status = r.commandStatus(cmd, proj, *st.Task, res)
	if res.fd.Outcome == Act || res.fd.Outcome == Dispatch {
		res.fd.Actions = append([]action.Action{react}, res.fd.Actions...)
	} else {
		res.fd.Actions = nil
		unanswered(&res.fd, res.fd.Outcome, res.fd.Reason, task, c.ID, react)
	}
	return r.commandDecision(ev, res)
}

// commandDecision is the decision of a routed command: its family, the
// task's requeue and the pull request's re-review it asks for.
func (r Router) commandDecision(ev event.Event, res commanded) Decision {
	dec := Decision{Families: []FamilyDecision{res.fd}, StatusChange: res.status, Subtasks: res.subtasks}
	if res.steps != nil {
		dec.Families = append(dec.Families, *res.steps)
	}
	if res.notice != nil {
		dec.Families = append(dec.Families, *res.notice)
	}
	if res.subtasks != nil && res.subtasks.Decide != nil {
		res.subtasks.Decide.By = ev.DeliveryKey
	}
	if res.requeue {
		dec.Requeue = []Requeue{{TaskID: res.task, ProjectID: res.project, Depth: 1}}
	}
	if res.review != nil {
		dec.Reviews = []ReviewRequest{{PullRequest: *res.review, GUID: reviewGUIDPrefix + ev.RequestKey}}
	}
	return dec
}

// runCommand decides command c on its fresh task t of project proj.
func (r Router) runCommand(c event.Command, proj profile.Project, t event.Task, st State, led Ledger) commanded {
	res := commanded{fd: r.family(run.TaskCommand, proj.Name), task: t.ID, project: t.ProjectID}
	fd := &res.fd
	if r.runAgentCommand(fd, c, t) || r.runSubtaskCommand(&res, c, proj, t, st, led) {
		return res
	}
	switch c.Name {
	case event.CommandStart:
		res.requeue = r.cmdStart(fd, proj, t, c, st, led)
	case event.CommandCancel:
		r.cmdCancel(fd, t, led)
	case event.CommandClose:
		r.cmdClose(fd, t, led)
	case event.CommandReReview:
		res.review = r.cmdReReview(fd, st.PullRequest)
	case event.CommandMergeWhenGreen:
		r.cmdMergeWhenGreen(fd, t)
	case event.CommandSetRelation:
		r.cmdSetRelation(fd, t, *c.Relation, st)
	case event.CommandRunSteps:
		res.steps = r.cmdRunSteps(fd, proj, t, st, led)
	case event.CommandRetract:
		r.cmdRetract(fd, t, c, led)
	case event.CommandAsk:
		r.cmdAsk(fd, proj, c, t)
	case event.CommandFanOut:
		r.cmdFanOut(fd, proj, c, t)
	}
	return res
}

// liveRuns are the task's active implementation and discuss runs.
func liveRuns(t event.Task, led Ledger) []string {
	var live []string
	for _, rec := range led.TaskRuns(t.ID, run.AgentFamilies) {
		if rec.Active {
			live = append(live, rec.Name)
		}
	}
	return live
}

// refuse sets a refusal: Ignore with its reason.
func refuse(fd *FamilyDecision, reason string) { fd.Outcome, fd.Reason = Ignore, reason }
