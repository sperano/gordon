// Package route turns an authenticated delivery, the fresh upstream state
// it concerns and the ledger of handled work into a Decision: which runs
// to submit and which writes to make, per dispatch family. Deciding has
// no side effects; the worker records the decision and executes its
// runs and writes.
package route

import (
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Outcome classifies a decision.
type Outcome string

const (
	// Dispatch submits at least one run.
	Dispatch Outcome = "dispatch"
	// Act makes writes without a run (the model-free families).
	Act Outcome = "act"
	// Ignore: the event asks for nothing (not a request, not eligible).
	Ignore Outcome = "ignore"
	// Reject: the source or the actor is not authorised, or the
	// configuration refuses the resolved profile.
	Reject Outcome = "reject"
	// Duplicate: a redelivery, or a request or run already handled.
	Duplicate Outcome = "duplicate"
	// Stale: the event qualified when sent, the fresh state no longer does.
	Stale Outcome = "stale"
	// Conflict: the state selects more than one agent or variant.
	Conflict Outcome = "conflict"
	// Retry: the fresh state is unavailable; decide again later.
	Retry Outcome = "retry"
)

// precedence orders family outcomes for the delivery's overall outcome.
var precedence = []Outcome{Dispatch, Act, Conflict, Stale, Reject, Retry, Duplicate, Ignore}

// Decision is the routing decision for one delivery.
type Decision struct {
	Outcome     Outcome          `json:"outcome"`
	Reason      string           `json:"reason,omitempty"`
	Status      int              `json:"status,omitempty"`
	DeliveryKey string           `json:"delivery_key,omitempty"`
	RequestKey  string           `json:"request_key,omitempty"`
	Families    []FamilyDecision `json:"families,omitempty"`
	// Requeue lists the related tasks whose own decision this one asks
	// for (a chain parent, a task a done blocker held): the store queues
	// a synthetic delivery for each.
	Requeue []Requeue `json:"requeue,omitempty"`
	// Reviews are the pull requests a re-review command asks the review
	// family to decide again: the store queues a synthetic synchronize
	// for each.
	Reviews []ReviewRequest `json:"reviews,omitempty"`
	// StatusChange changes the task row's status; the store writes it in the
	// decision's transaction.
	StatusChange *StatusChange `json:"status_change,omitempty"`
	// BindSteps binds the task's declared post-merge steps to the merge
	// of its pull request; the store writes it in the decision's
	// transaction.
	BindSteps *StepBinding `json:"bind_steps,omitempty"`
	// Subtasks are an agent-created subtask command's writes (its
	// proposals, its wake, the owner's go or no-go); the store writes
	// them in the decision's transaction.
	Subtasks *SubtaskWrites `json:"subtasks,omitempty"`
	// Plan is an approve-plan's approval; the store records it in the
	// decision's transaction, before the subtask writes.
	Plan *PlanApproval `json:"plan,omitempty"`
	// PlanKept is a keep-plan's keep; the store records it in the
	// decision's transaction, before the status change.
	PlanKept *PlanKeep `json:"plan_kept,omitempty"`
	// Planning is the task's planning write (a plan-now's request, the
	// supersede of an open one); the store makes it in the decision's
	// transaction once the decision acts.
	Planning *PlanningChange `json:"planning,omitempty"`
	// Alerts are an Alertmanager notification's alerts; the store
	// records them in the decision's transaction.
	Alerts *AlertIntake `json:"alerts,omitempty"`
	// Problems are what is wrong with a refused image build request's
	// body (buildrequest.ParseManual), recorded with the decision.
	Problems []string `json:"problems,omitempty"`
}

// Requeue asks for a fresh decision of a related task.
type Requeue struct {
	TaskID    int64 `json:"task_id"`
	ProjectID int64 `json:"project_id"`
	// Depth is the queued delivery's depth: one more than the requeuing
	// delivery's, so fan-out ends at MaxRequeueDepth.
	Depth int `json:"depth"`
	// Blocker is the done task the requeued one was blocked by, 0 when
	// the requeue is for another relation (a parent's chain).
	Blocker int64 `json:"blocker,omitempty"`
}

// FamilyDecision is the decision of one dispatch family.
type FamilyDecision struct {
	Family  run.Family      `json:"family"`
	Project string          `json:"project,omitempty"`
	Outcome Outcome         `json:"outcome"`
	Reason  string          `json:"reason,omitempty"`
	Runs    []Run           `json:"runs,omitempty"`
	Actions []action.Action `json:"actions,omitempty"`
	// Starts are the start commands the family asks for: the store
	// queues each as a synthetic command in the decision's transaction,
	// which the started task's own decision then decides.
	Starts []Start `json:"starts,omitempty"`
	// Schedule is a chain step's subtask graph, which the store records
	// whatever the family's outcome, and whose starts it admits under
	// the parent project's slot lock (dropping those no slot admits).
	Schedule *Schedule `json:"schedule,omitempty"`
}

// Start asks for a start command of a task: a chain's next subtask (a
// parallel chain's every startable one), which its agent (when it has
// none) and its parent's chain start. Its
// decision sets the subtask's row status and posts the parent's
// chain-started notice in one transaction, so the notice never lands
// before the row says the subtask started.
type Start struct {
	TaskID int64 `json:"task_id"`
	// Agent is the agent assigned when the task has none.
	Agent string `json:"agent,omitempty"`
	// Chain is the chain parent starting it.
	Chain int64 `json:"chain"`
}

// Run is one Kelos Task to submit.
type Run struct {
	Name     string           `json:"name"`
	Branch   string           `json:"branch,omitempty"`
	Identity run.Identity     `json:"identity"`
	Profile  profile.Resolved `json:"profile"`
	// Task is the Kelos Task the run submits, built after routing
	// (internal/dispatch). It is not part of the recorded decision: its
	// prompt quotes the task and its comments, which the runs table keeps
	// only until body retention.
	Task *kelos.Task `json:"-"`
	// RestartOf is, for a restart command's run, the failed run's stored
	// Task, which the run copies under its own name instead of a Task
	// built from the delivery (dispatch.RestartTask). Not recorded.
	RestartOf *kelos.Task `json:"-"`
}

// State is the fresh upstream state a decision reads: Gordon re-reads the
// task or pull request before deciding instead of trusting the payload.
type State struct {
	Task        *event.Task        `json:"task,omitempty"`
	PullRequest *event.PullRequest `json:"pull_request,omitempty"`
	// PRTask is the fresh pull request's linked task, read after it for
	// the families that run an agent on the pull request
	// (Reads.LinkedTask); nil when unread.
	PRTask *PRTask `json:"pr_task,omitempty"`
	// TaskResources are the fresh task's row's cores and memory choices
	// (Task's, by its Gordon id), which a run on the task takes before
	// the configured defaults: empty for a task without a row or a choice, nil when
	// unread.
	TaskResources *Resources `json:"task_resources,omitempty"`
	// OffAccounts are the accounts the global settings do not offer
	// (AccountSettings.OffAt at the read's time, sorted), read with
	// TaskResources and PRTask: a set-account naming one is rejected
	// (ReasonAccountDisabled), and a run whose row chooses one takes its
	// runner's default account. Empty when every account is offered or
	// unread.
	OffAccounts []string `json:"off_accounts,omitempty"`
	// Subtasks and Comments are a chain task's fresh subtasks (in its
	// relation order) and comments, read only for a task carrying the
	// chain label (Reads.Chain); a merge reads Comments too (Reads.Thread).
	Subtasks []event.Task        `json:"subtasks,omitempty"`
	Comments []event.TaskComment `json:"comments,omitempty"`
	// Parents are a created task's fresh parents (Reads.Parents);
	// ParentsRead distinguishes
	// no parents from a failed read.
	Parents     []event.Task `json:"parents,omitempty"`
	ParentsRead bool         `json:"parents_read,omitempty"`
	// History is a pull request's fresh reviews and conversation
	// comments, read only for a review bot's request while a round cap is
	// configured (Reads.History): the cap counts the rounds from them.
	History *PRHistory `json:"history,omitempty"`
	// Readiness holds the fresh readiness state of each pull request a
	// readiness delivery decides; ReadinessRead is set once it was read
	// (an empty Readiness then means no open candidate).
	Readiness     []Readiness `json:"readiness,omitempty"`
	ReadinessRead bool        `json:"readiness_read,omitempty"`
	// PushHead is the branch of the rule that created a done task, read
	// only for such a task (Reads.PushCatchUp); nil when unread.
	PushHead *PushHead `json:"push_head,omitempty"`
	// PushChanges is a push's net change, read only when an image the
	// push may build has file patterns (Reads.PushChanges); nil when
	// unread.
	PushChanges *PushChanges `json:"push_changes,omitempty"`
	// Build is a cancel-build's build, read only for one (Reads.Build);
	// BuildRead distinguishes no such build (nil) from a failed read.
	Build     *BuildRef `json:"build,omitempty"`
	BuildRead bool      `json:"build_read,omitempty"`
	// ReviewInline is whether an owner's bodyless review has inline
	// comments, read only for an implicit request (Reads.ReviewInline);
	// nil when unread.
	ReviewInline *bool `json:"review_inline,omitempty"`
	// DefaultAgent is the task's project's default agent from its
	// settings, read only for a start, a do or a set-account
	// (Reads.ProjectDefaults);
	// "" when unread or unset.
	DefaultAgent string `json:"default_agent,omitempty"`
	// AskAgents are the chat and planning agent settings of the task's
	// project, read only for an ask or a plan-now (Reads.AskAgents); nil
	// when unread or the project is not configured: its ask_session
	// answers.
	AskAgents *AskAgents `json:"ask_agents,omitempty"`
	// RelationCycle is whether the relation a set-relation adds would
	// close a cycle through Gordon's stored relations
	// (Reads.RelationCycle); nil when unread.
	RelationCycle *bool `json:"relation_cycle,omitempty"`
	// Defaults are the settings of a create-task's project, read only
	// for one (Reads.NewTaskDefaults): nil when unread, empty for a
	// project without settings.
	Defaults *ProjectDefaults `json:"defaults,omitempty"`
	// ItemDefaults are the settings of each other project a standalone
	// create-subtasks' items name (event.CommandNewSubtask.Project), by
	// name, read with Defaults; a name missing is unread.
	ItemDefaults map[string]ProjectDefaults `json:"item_defaults,omitempty"`
	// Steps are the task's post-merge steps, read for a configured
	// task's update, a merge-close and a run-steps command; nil unread.
	Steps *Steps `json:"steps,omitempty"`
	// Synced is whether the ArgoCD Application the next step waits for
	// (Steps.NeedsSync) has synced its merge commit; nil when unread.
	Synced *bool `json:"synced,omitempty"`
	// AgentSubtasks are the task's agent-created subtasks, its pending
	// wake and whether it is itself one, read from the store for a
	// configured task's update and the subtask commands
	// (Reads.AgentSubtasks); nil unread.
	AgentSubtasks *AgentSubtasks `json:"agent_subtasks,omitempty"`
	// Wake is the fired wake a wake command runs (Reads.Wake); nil
	// unread or when the store holds no such fired wake of the task.
	Wake *FiredWake `json:"wake,omitempty"`
	// BaseUpdate is a synchronize's fresh head when it is Gordon's
	// branch update of an earlier head (Reads.BaseUpdate); nil for any
	// other head or when unread.
	BaseUpdate *BaseUpdate `json:"base_update,omitempty"`
	// LatestRun is the task's latest run a restart restarts, read for a
	// restart command (Reads.LatestRun); nil unread.
	LatestRun *LatestRun `json:"latest_run,omitempty"`
	// Plan is the task's plan a plan command decides on (Reads.Plan):
	// nil unread, Latest 0 for a task with no revision.
	Plan *PlanState `json:"plan,omitempty"`
	// Planning is the task's planning (Reads.Planning): nil unread.
	Planning *PlanningState `json:"planning,omitempty"`
}

// PRHistory is what the review-round caps count rounds from.
type PRHistory struct {
	Reviews  []event.Review       `json:"reviews"`
	Comments []event.IssueComment `json:"comments"`
}

// RunRecord is the ledger's record of a run: Active while its Kelos Task
// is pending or running; Exists while the Kelos Task object is present
// (the ledger keeps the record after Kelos cleans the Task up).
type RunRecord struct {
	Name   string `json:"name"`
	Active bool   `json:"active"`
	Exists bool   `json:"exists"`
	// Family and TaskID locate the run on its task.
	Family run.Family `json:"family,omitempty"`
	TaskID int64      `json:"task_id,omitempty"`
	// Project is the project the run was submitted in (its identity's),
	// "" when unknown.
	Project string `json:"project,omitempty"`
	// Message is the Gordon-owned message a follow-up answers (0 for any
	// other run).
	Message int64 `json:"message,omitempty"`
	// Workspace and PR locate a PR follow-up run on its pull request.
	Workspace string `json:"workspace,omitempty"`
	PR        int    `json:"pr,omitempty"`
}

// Ledger is the durable record of handled deliveries, requests and runs.
type Ledger interface {
	SeenDelivery(key string) bool
	HandledRequest(key string) bool
	Run(name string) (RunRecord, bool)
	// TaskRuns are the runs of a task in the given families.
	TaskRuns(taskID int64, families []run.Family) []RunRecord
	// PRRuns are the runs of a Workspace's pull request: its follow-ups,
	// reviews and conflict runs.
	PRRuns(workspace string, pr int) []RunRecord
	// TaskPRRuns are the pull-request runs (follow-ups, reviews and
	// conflict runs) a task leads: those its Gordon id names.
	TaskPRRuns(taskID int64) []RunRecord
	// TaskStatus is a task's row status (tasks.status), "" for a
	// task without a row.
	TaskStatus(taskID int64) string
	// TaskArchived reports whether a task's row is archived (the
	// read-only tasks of the Vikunja import): every command on it but a cancel
	// of a run still live on it and the owner's go or no-go on its agent's
	// subtasks is refused.
	TaskArchived(taskID int64) bool
	// TaskDeleted reports whether a task's row was deleted (the
	// delete command): a second delete changes nothing.
	TaskDeleted(taskID int64) bool
}

// overall is the strongest family outcome, by precedence.
func overall(families []FamilyDecision) Outcome {
	for _, o := range precedence {
		for _, f := range families {
			if f.Outcome == o {
				return o
			}
		}
	}
	return Ignore
}

// Overall is the delivery outcome of family decisions, by precedence:
// what a store recomputes after it drops a run another worker took.
func Overall(families []FamilyDecision) Outcome { return overall(families) }
