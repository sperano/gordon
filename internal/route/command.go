package route

import (
	"regexp"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Command refusal reasons, besides the shared ones (task-done,
// in-progress, no-agent-label, no-agent-assignee, the ops-mode ones
// (opsmode.go), no-live-agent, pr-open, no-open-pull-request,
// pull-request-closed, draft) and the shared duplicate run-active.
const (
	// ReasonUnknownAgent refuses a start naming a user that is no agent.
	ReasonUnknownAgent = "unknown-agent"
	// ReasonOtherAgent refuses a start naming an agent while another one
	// is assigned.
	ReasonOtherAgent = "other-agent-assigned"
	// ReasonAutoMergeOff refuses a merge-when-green, a
	// cancel-merge-when-green, or a create-task
	// setting auto-merge, without an auto-merge label and its trusted
	// creator configured.
	ReasonAutoMergeOff = "auto-merge-not-configured"
	// ReasonAutoMergeSet is a merge-when-green on a task that already
	// carries the trusted auto-merge label, and refuses a merge on one:
	// its auto merge merges the pull request.
	ReasonAutoMergeSet = "auto-merge-set"
	// ReasonAutoMergeUnset is a cancel-merge-when-green on a task that
	// does not carry the trusted auto-merge label.
	ReasonAutoMergeUnset = "auto-merge-unset"
	// ReasonRelationSet is a set-relation whose relation is already as
	// asked.
	ReasonRelationSet = "relation-set"
	// ReasonRelationCycle refuses a set-relation that would close a
	// cycle: a task blocked by one that waits for it, or the parent of
	// one of its own ancestors.
	ReasonRelationCycle = "relation-cycle"
	// ReasonTaskArchived refuses every command on an archived task but a
	// cancel of a run still live on it: one the Vikunja import archived
	// (closed, or of a project Gordon does not route), which is read-only.
	ReasonTaskArchived = "task-archived"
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
// trigger, one word and nothing else, in an imported comment's HTML paragraph or bare.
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
	return Reads{Task: task, OwnerRequest: true, TaskPullRequest: name == event.CommandReReview || name == event.CommandMove ||
		name == event.CommandDelete || name == event.CommandMerge || name == event.CommandEdit,
		Thread: name == event.CommandMerge,
		// A set-account checks its account against the agent a start would run.
		ProjectDefaults: name == event.CommandStart || name == event.CommandSetAccount || name == event.CommandPlanRun ||
			c.Start, Steps: name == event.CommandRunSteps, RelationCycle: cycle,
		AskAgents: name == event.CommandAsk || name == event.CommandPlanNow || name == event.CommandRestartSession,
		AgentSubtasks: subtasks && name != event.CommandWake || name == event.CommandStart || name == event.CommandRestart ||
			name == event.CommandApprovePlan,
		Wake:      name == event.CommandWake,
		LatestRun: name == event.CommandRestart,
		SubtaskDefaults: name == event.CommandCreateSubtasks || name == event.CommandCreateSubtask ||
			name == event.CommandApprovePlan,
		Plan: c.Revision, Planning: slices.Contains(planningReads, name)}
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
	// plan is an approve-plan's approval.
	plan *PlanApproval
	// kept is a keep-plan's keep.
	kept *PlanKeep
	// planning is the task's planning write: a plan-now's new request,
	// the supersede of its open one, or a plan run's.
	planning *PlanningChange
	// planStop is the family stopping the plan run of a superseded
	// request (planRunStop).
	planStop *FamilyDecision
}

// command routes a /v2/ API command from the fresh task; on the global
// chat task, only an ask (globalTaskCommand), and on a project's chat
// task likewise (projectChatCommand).
func (r Router) command(ev event.Event, st State, led Ledger) Decision {
	if led.HandledRequest(ev.RequestKey) {
		return Decision{Outcome: Duplicate, Reason: ReasonRequestHandled}
	}
	if st.Task == nil {
		return Decision{Outcome: Retry, Reason: ReasonStateUnavailable}
	}
	if st.Task.Origin == event.OriginGlobalChat {
		// Before the project: the global chat task's is no configured one.
		return r.globalTaskCommand(ev, *st.Task)
	}
	proj, ok := r.Config.Project(st.Task.ProjectID)
	if !ok {
		return Decision{Outcome: Ignore, Reason: ReasonProjectNotConfigured}
	}
	if st.Task.Origin == event.OriginProjectChat {
		return r.projectChatCommand(ev, proj, *st.Task, st)
	}
	if ev.Command.Name == event.CommandDo && !led.TaskArchived(st.Task.ID) {
		// runCommand refuses a do on an archived task.
		return r.cmdDo(ev, proj, *st.Task, led)
	}
	res := r.runCommand(*ev.Command, proj, *st.Task, st, led)
	if res.planning == nil {
		res.planning = planningSuperseded(*ev.Command, *st.Task, st, res)
	}
	res.planStop = r.planRunStop(proj, *st.Task, res.planning, led)
	res.status = commandStatus(*ev.Command, *st.Task, res)
	return r.commandDecision(ev, res)
}

// commandDecision is the decision of a routed command: its family, the
// task's requeue and the pull request's re-review it asks for.
func (r Router) commandDecision(ev event.Event, res commanded) Decision {
	dec := Decision{Families: []FamilyDecision{res.fd}, StatusChange: res.status, Subtasks: res.subtasks,
		Planning: res.planning}
	if res.steps != nil {
		dec.Families = append(dec.Families, *res.steps)
	}
	if res.notice != nil {
		dec.Families = append(dec.Families, *res.notice)
	}
	if res.planStop != nil {
		dec.Families = append(dec.Families, *res.planStop)
	}
	if res.subtasks != nil && res.subtasks.Decide != nil {
		res.subtasks.Decide.By = ev.DeliveryKey
	}
	if res.plan != nil {
		res.plan.By = ev.DeliveryKey
		dec.Plan = res.plan
	}
	if res.kept != nil {
		res.kept.By = ev.DeliveryKey
		dec.PlanKept = res.kept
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
	if touchesArchived(c, t, led) {
		r.runArchived(fd, c, t, led)
		return res
	}
	if r.runAgentCommand(fd, c, t) || r.runSubtaskCommand(&res, c, proj, t, st, led) ||
		r.runPlanCommand(&res, c, proj, t, st, led) || r.runPlanningCommand(&res, c, proj, t, st, led) {
		return res
	}
	r.runTaskCommand(&res, c, proj, t, st, led)
	return res
}

// runArchived decides command c on archived task t: a cancel still stops
// the task's live runs; any other command is refused.
func (r Router) runArchived(fd *FamilyDecision, c event.Command, t event.Task, led Ledger) {
	if live := liveRuns(t, led); c.Name == event.CommandCancel && led.TaskArchived(t.ID) && len(live) > 0 {
		// A run live on an archived task can still be stopped.
		r.stopRuns(fd, t, live, notice.CancelStop)
		fd.Outcome = Act
		return
	}
	refuse(fd, ReasonTaskArchived)
}

// runTaskCommand decides a task command c on t (a run, review, lifecycle,
// merge-when-green, merge, relation, steps, retract or move command), or hands any
// other to runSettingCommand.
func (r Router) runTaskCommand(res *commanded, c event.Command, proj profile.Project, t event.Task, st State, led Ledger) {
	fd := &res.fd
	switch c.Name {
	case event.CommandStart:
		res.requeue = r.cmdStart(fd, proj, t, c, st, led)
	case event.CommandCancel:
		r.cmdCancel(fd, t, led)
	case event.CommandRestart:
		r.cmdRestart(fd, proj, t, c, st, led)
	case event.CommandClose:
		r.cmdClose(fd, t, led)
	case event.CommandComplete:
		r.cmdComplete(fd, t, led)
	case event.CommandReReview:
		res.review = r.cmdReReview(fd, st.PullRequest)
	case event.CommandMergeWhenGreen:
		r.cmdMergeWhenGreen(fd, t)
	case event.CommandCancelMergeWhenGreen:
		r.cmdCancelMergeWhenGreen(fd, t)
	case event.CommandMerge:
		r.cmdMerge(fd, t, st, led)
	case event.CommandSetRelation:
		r.cmdSetRelation(fd, t, *c.Relation, st)
	case event.CommandRunSteps:
		res.steps = r.cmdRunSteps(fd, proj, t, st, led)
	case event.CommandRetract:
		r.cmdRetract(fd, t, c, led)
	case event.CommandMove:
		r.cmdMove(res, c, t, st, led)
	default:
		r.runSettingCommand(fd, c, proj, t, st, led)
	}
}

// runSettingCommand decides an owner message or a setting command c on t.
func (r Router) runSettingCommand(fd *FamilyDecision, c event.Command, proj profile.Project, t event.Task, st State, led Ledger) {
	switch c.Name {
	case event.CommandAsk:
		r.cmdAsk(fd, proj, c, t, st)
	case event.CommandFanOut:
		r.cmdFanOut(fd, proj, c, t)
	case event.CommandNote:
		fd.Outcome = Act // the note's transcript entry is all it does
	case event.CommandSetFixSuggestions:
		cmdSetFixSuggestions(fd, c, t)
	case event.CommandSetAgent:
		r.cmdSetAgent(fd, c, t, led)
	case event.CommandSetMode:
		r.cmdSetMode(fd, proj, c, t, led)
	case event.CommandSetResources:
		r.cmdSetResources(fd, c, t)
	case event.CommandSetAccount:
		r.cmdSetAccount(fd, c, t, st)
	case event.CommandDelete:
		r.cmdDelete(fd, c, t, st.PullRequest, led)
	case event.CommandEdit:
		r.cmdEdit(fd, c, t, st.PullRequest, led)
	case event.CommandRestartSession:
		refuse(fd, ReasonNotChatTask) // a chat task's command: projectChatCommand, globalTaskCommand
	}
}

// touchesArchived reports a command c that would change an archived
// task: any command on t archived but a go or no-go on its proposals
// that starts no chain (event.OwnerSubtaskCommands without Start, the owner's from any origin or an ask's
// for the owner: the decision is the proposal's, whose subtask is a
// live task, and leaves the archived parent's row as it is;
// cmdDecideSubtasks still refuses an agent's or Gordon's), and a
// set-relation, added or removed, whose other task is archived (a
// relation is on both tasks, so a live task cannot hang new work under,
// or detach it from, a read-only one). A create-task names no task and
// takes no relation: its task gets one only by a later set-relation,
// refused here the same way.
func touchesArchived(c event.Command, t event.Task, led Ledger) bool {
	if led.TaskArchived(t.ID) {
		// A start with the go starts the archived task's chain: refused.
		return !slices.Contains(event.OwnerSubtaskCommands, c.Name) || c.Start
	}
	return c.Name == event.CommandSetRelation && c.Relation != nil && led.TaskArchived(c.Relation.Other)
}

// askDecision reports the owner's go or no-go on proposals
// (event.OwnerSubtaskCommands) an ask sent for the owner, under
// event.AskKeyPrefix (Parse admits that key on an ask's row only). The
// web app, which offers no decision on an archived parent, and the
// owner's other paths still get task-archived there.
func askDecision(c event.Command) bool {
	return slices.Contains(event.OwnerSubtaskCommands, c.Name) && strings.HasPrefix(c.Key, event.AskKeyPrefix)
}

// liveRuns are the task's active implementation runs.
func liveRuns(t event.Task, led Ledger) []string {
	var live []string
	for _, rec := range led.TaskRuns(t.ID, run.AgentFamilies) {
		if rec.Active {
			live = append(live, rec.Name)
		}
	}
	return live
}

// livePRRuns are the live pull-request runs t leads (its follow-ups,
// reviews and conflict runs), ordered by name.
func livePRRuns(t event.Task, led Ledger) []string {
	var live []string
	for _, rec := range led.TaskPRRuns(t.ID) {
		if rec.Active {
			live = append(live, rec.Name)
		}
	}
	return live
}

// refuse sets a refusal: Ignore with its reason.
func refuse(fd *FamilyDecision, reason string) { fd.Outcome, fd.Reason = Ignore, reason }
