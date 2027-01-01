package route

import "slices"

// Planning activity: the owner's request for a plan from the task's
// project Session (plan-now), which is no task status and no mode. The
// request is an ask (an ask-session action whose AskSpec.PlanRequest is
// the plan-now's key) with a restricted token: it reads, and proposes
// the plan (propose_plan), never starts, approves or closes anything.
// Its Session's answer moves the task to waiting on the owner; only the
// owner's approval of a revision (approve-plan) starts work.

// Planning states (task_planning.state).
const (
	// PlanningWaiting is a request queued for its Session, not reached.
	PlanningWaiting = "waiting"
	// PlanningActive is a request posted, its Session's turn under way.
	PlanningActive = "planning"
	// PlanningNeedsAnswer is a request answered without a new revision:
	// the Session asks the owner.
	PlanningNeedsAnswer = "needs_answer"
	// PlanningReady is a request answered with a new plan revision.
	PlanningReady = "plan_ready"
	// PlanningSuperseded is a request the owner ended (PlanningReason*):
	// its late reply is archived as superseded.
	PlanningSuperseded = "superseded"
	// PlanningFailed is a request that never reached its Session, or
	// whose turn ended without completing.
	PlanningFailed = "failed"
)

// PlanningStates are every planning state, in the order a request goes
// through them.
var PlanningStates = []string{PlanningWaiting, PlanningActive, PlanningNeedsAnswer, PlanningReady,
	PlanningSuperseded, PlanningFailed}

// PlanningPending are the states of a request still under way: a new
// plan-now is refused, and its reply is current.
var PlanningPending = []string{PlanningWaiting, PlanningActive}

// PlanningAnswered are the states of an answered request, whose task
// waits on the owner.
var PlanningAnswered = []string{PlanningNeedsAnswer, PlanningReady}

// PlanningOpen are the states a supersede ends: pending or answered.
var PlanningOpen = slices.Concat(PlanningPending, PlanningAnswered)

// Why a request was superseded or failed (task_planning.reason).
const (
	PlanningReasonCancelled = "cancelled"
	PlanningReasonStarted   = "started"
	PlanningReasonClosed    = "closed"
	PlanningReasonApproved  = "approved"
	// PlanningReasonMoved is a pending request whose Session moved its
	// misfiled task to another project (move_task): Gordon asks that
	// project's Session for the plan instead (event.ReplanCommand).
	PlanningReasonMoved = "moved"
	// PlanningReasonKept is an answered request whose plan the owner
	// kept for later (keep-plan): its task back in the backlog.
	PlanningReasonKept = "kept"
	// PlanningReasonUnavailable is a request whose ask was dead-lettered:
	// its Session missing, failed, suspended by its spec, or its tries
	// spent.
	PlanningReasonUnavailable = "session-unavailable"
	// PlanningReasonTurnEnded is a request whose turn ended without
	// completing (interrupted, failed).
	PlanningReasonTurnEnded = "turn-ended"
	// PlanningReasonRunRefused is a request handed to a plan run
	// (run.TaskPlan) that could not be built or submitted: its profile or
	// its Task template refused it.
	PlanningReasonRunRefused = "run-refused"
	// PlanningReasonRunFailed is a request whose plan run failed (a
	// subscription limit's stop included: a plan run is not restarted).
	PlanningReasonRunFailed = "run-failed"
	// PlanningReasonRunGone is a request whose plan run's Task is gone
	// before it was seen finish (deleted, or its submission given up).
	PlanningReasonRunGone = "run-gone"
)

// Refusals of the planning commands.
const (
	// ReasonPlanningPending refuses a plan-now while the task's planning
	// request is still under way (PlanningPending).
	ReasonPlanningPending = "planning-pending"
	// ReasonNoPlanning refuses a cancel-planning without an open request.
	ReasonNoPlanning = "no-planning"
)

// PlanningState is what a command reads of its task's planning: the
// latest request's key and state ("" for a task never planned), and
// whether the task's plan is approved.
type PlanningState struct {
	Request      string `json:"request,omitempty"`
	State        string `json:"state,omitempty"`
	PlanApproved bool   `json:"plan_approved,omitempty"`
	// Handed reports the request handed to a plan run (run.TaskPlan):
	// its Session was busy. Run is that run's name once a decision
	// dispatched it, "" before.
	Handed bool   `json:"handed,omitempty"`
	Run    string `json:"run,omitempty"`
}

// In reports the planning's state is one of states.
func (p *PlanningState) In(states []string) bool {
	return p != nil && slices.Contains(states, p.State)
}

// PlanningChange is the planning write a decision asks the store to make
// in its transaction, once the decision acts: Request, when set, starts
// a new request of that key, waiting (its base the plan's latest
// revision then), with the owner's Text; with Move, Request is instead
// the open request whose Session sent the move that the move-task action
// keyed Move makes: the request is linked to it, so the move, once made,
// re-plans the task in its new project. Otherwise the open request, if any (PlanningOpen;
// From when set, and only one superseded for FromReason when that is
// set), is superseded for Reason. With Run, Request is the pending
// request a busy Session handed to a plan run: it becomes planning under
// that run. With Failed, the pending request handed to a plan run fails
// for Reason whatever the decision's outcome: its plan run was refused.
type PlanningChange struct {
	Task       int64    `json:"task"`
	Request    string   `json:"request,omitempty"`
	Text       string   `json:"text,omitempty"`
	Move       string   `json:"move,omitempty"`
	From       []string `json:"from,omitempty"`
	FromReason string   `json:"from_reason,omitempty"`
	Reason     string   `json:"reason,omitempty"`
	Run        string   `json:"run,omitempty"`
	Failed     bool     `json:"failed,omitempty"`
}

// PlanNowPrompt is a planning request's instructions: they follow the
// header of its message to the project Session (asklane.Message), and a
// plan run's prompt quotes them (PlanText).
const PlanNowPrompt = "Plan Now: read the task, its transcript (owner's notes: the later wins), attachments and the code " +
	"you need, then call propose_plan. Be terse: a third fewer words than you would otherwise write. Give " +
	"title, brief, outcome, scope, exclusions, acceptance criteria with verification, assumptions, and open " +
	"questions only when the answer would materially change the work. Omit empty fields, never repeat text " +
	"across fields or restate the description, one short line per list item. Prefer one task when one pull " +
	"request can deliver and verify the outcome; split only for independently reviewable outcomes, a necessary " +
	"order or independent work. Pick agent, effort, cores and memory from list_agents with a one-sentence " +
	"rationale: Sonnet only for very safe work (mechanical edits, docs, a pattern copied exactly with no state, concurrency or cross-file invariants), else Opus. " +
	"When a question blocks any sensible plan, ask it instead of proposing. " + PlanMoveRule + " " + PlanCreateRule + " This request cannot start, approve or close anything. Your reply, shown beside the plan, is at most " +
	"two short lines and never restates it; say why only when the work is split; when a question blocks the plan, the reply is that question alone. The owner's text, when " +
	"there is one, follows."

// PlanMoveRule is what a planning request does with a task filed in the
// wrong project (its token takes move_task): move it and propose no plan,
// since the plan belongs to the other project's Session, which Gordon
// asks once the move is made (event.ReplanCommand).
const PlanMoveRule = "When the task was filed in the wrong project, move it with move_task and propose no plan: " +
	"Gordon then plans it again in that project's Session, once per Plan Now, with the owner's text; " +
	"your reply only says where it moved."

// PlanCreateRule is what a planning request does when the owner's text
// asks for a task of its own (a prerequisite, a follow-up): its token
// takes create_task and set_relation, as every ask's does.
const PlanCreateRule = "When the owner's text asks for another task, file it with create_task and relate it with " +
	"set_relation, once list_relations shows it, as blocked_by or blocking as asked."

// PlanText is what a planning request asks of its agent: PlanNowPrompt,
// then the owner's plan-now text when there is one.
func PlanText(text string) string {
	if text == "" {
		return PlanNowPrompt
	}
	return PlanNowPrompt + "\n\n" + text
}
