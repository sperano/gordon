package route

import (
	"slices"

	"github.com/sperano/gordon/internal/action"
)

// Agent-created subtasks (nextgen Gordon M4.7): an agent creates
// subtasks of its own task through Gordon's MCP server. Every subtask
// is a proposal that waits for the owner's go. The scheduler starts
// approved ones; a wake request
// starts the task's next run once the subtasks it names are settled.

// Proposal states (agent_subtasks.state).
// ProposalFailed is a subtask that could not be created: its create-task
// action was dead-lettered, or cancelled behind one that was.
const (
	ProposalProposed = "proposed"
	ProposalApproved = "approved"
	ProposalRejected = "rejected"
	ProposalFailed   = "failed"
)

// MaxAgentSubtasksPerTask bounds the subtasks the agents of one task may
// create over its whole life, rejected proposals included: an agent in a
// loop, or steered by injected text, cannot flood a project.
const MaxAgentSubtasksPerTask = 24

// AgentSubtask is one subtask an agent created (or proposed) for its
// task, as the store holds it, with what the ledger says of its task.
type AgentSubtask struct {
	// ID is the proposal's id (agent_subtasks.id); Key its create-task
	// key, the mark its task carries.
	ID       int64  `json:"id"`
	Key      string `json:"key"`
	Position int    `json:"position"`
	Title    string `json:"title"`
	// Mode is do; State a Proposal* state.
	Mode  string `json:"mode"`
	State string `json:"state"`
	// Subtask is its task once created (0 before), TaskID its
	// Gordon id once its row exists, Status the row's status.
	Subtask int64  `json:"subtask,omitempty"`
	TaskID  int64  `json:"task_id,omitempty"`
	Status  string `json:"status,omitempty"`
	// Ran is whether a run of its task (run.TaskFamilies) was ever
	// recorded: one whose run ended is settled by its status.
	Ran bool `json:"ran,omitempty"`
	// BlockedBy are the proposals of the same parent it waits for, as
	// the agent declared them.
	BlockedBy []int64 `json:"blocked_by,omitempty"`
	// Reported is whether a fired wake reported it already.
	Reported bool `json:"reported,omitempty"`
	// Failure is why a failed one could not be created.
	Failure string `json:"failure,omitempty"`
	// Cores and Memory are its choices ("" for none): its task row's
	// once the row exists (set-resources changes them), else the ones
	// the agent asked for.
	Cores  string `json:"cores,omitempty"`
	Memory string `json:"memory,omitempty"`
	// Agent is its task row's agent ("" before the row exists, or for a
	// row without one: its runs take the project's default).
	Agent string `json:"agent,omitempty"`
}

// Rejectable reports a proposal the owner's no-go may still decide:
// proposed, or approved and not created yet (the create-task action then
// creates nothing, or closes what it created as won't do).
func (s AgentSubtask) Rejectable() bool {
	return s.State == ProposalProposed || s.State == ProposalApproved && s.Subtask == 0
}

// PendingWake is a task's wake request not fired yet: the proposals it
// waits for.
type PendingWake struct {
	ID      int64   `json:"id"`
	Members []int64 `json:"members"`
}

// AgentSubtasks is what the store holds of a task's agent-created
// subtasks: its proposals, in creation order, whether the task is itself
// one (an agent subtask creates none: depth one), its pending wake and
// its fired wakes.
type AgentSubtasks struct {
	Items []AgentSubtask `json:"items,omitempty"`
	// Tasks are the standalone tasks an ask filed as proposals of the
	// task (event.CommandSubtasks.Standalone), in creation order: related
	// to it, not its subtasks, so its scheduler, its completion and its
	// wakes leave them out, but the owner decides them with its subtasks.
	Tasks []AgentSubtask `json:"tasks,omitempty"`
	// Nested is whether the task is itself an agent's subtask. Own is
	// the state of the proposal the task was created for ("" for none):
	// its subtask's, or a standalone task's.
	Nested bool         `json:"nested,omitempty"`
	Own    string       `json:"own,omitempty"`
	Wake   *PendingWake `json:"wake,omitempty"`
	// Fired are the ids of the task's fired wakes, in id order.
	Fired []int64 `json:"fired,omitempty"`
}

// Unapproved reports a task that is a proposal (an agent's subtask, or
// a standalone task an ask filed) the owner has not approved: proposed,
// or rejected. Nothing but the owner's go starts it; nil (unread) is not
// known to be one, and the store refuses its run at commit
// (refuseUnapprovedRuns) whatever was read.
func (a *AgentSubtasks) Unapproved() bool {
	return a != nil && a.Own != "" && a.Own != ProposalApproved
}

// Proposals are every proposal of the task the owner decides: its
// subtasks, then its standalone tasks.
func (a AgentSubtasks) Proposals() []AgentSubtask {
	return slices.Concat(a.Items, a.Tasks)
}

// Proposal reports the proposal with id, a subtask's or a standalone
// task's.
func (a AgentSubtasks) Proposal(id int64) (AgentSubtask, bool) {
	all := a.Proposals()
	i := slices.IndexFunc(all, func(s AgentSubtask) bool { return s.ID == id })
	if i < 0 {
		return AgentSubtask{}, false
	}
	return all[i], true
}

// BySubtask reports the proposal whose created task is subtask.
func (a AgentSubtasks) BySubtask(subtask int64) (AgentSubtask, bool) {
	i := slices.IndexFunc(a.Items, func(s AgentSubtask) bool { return s.Subtask == subtask && subtask != 0 })
	if i < 0 {
		return AgentSubtask{}, false
	}
	return a.Items[i], true
}

// Waiting are the proposals still waiting for the owner's go, the
// standalone tasks' included.
func (a AgentSubtasks) Waiting() []AgentSubtask {
	var out []AgentSubtask
	for _, s := range a.Proposals() {
		if s.State == ProposalProposed {
			out = append(out, s)
		}
	}
	return out
}

// SubtaskOutcome is what happened to an agent's subtask, once settled:
// done or closed as won't do; rejected by the owner (never started);
// cancelled (put back in the backlog after a run); waiting on the owner
// after a run (an answer, a question, or a run that failed for good); or
// blocked for good, never started because a subtask it waits for
// settled in any other way than done, won't do or rejected; or not
// created (its create-task action dead-lettered: ProposalFailed). "" is
// not settled: proposed, approved but not started, queued, running or in
// review.
type SubtaskOutcome string

// The settled outcomes.
const (
	OutcomeDone       SubtaskOutcome = "done"
	OutcomeWontDo     SubtaskOutcome = "wont_do"
	OutcomeRejected   SubtaskOutcome = "rejected"
	OutcomeCancelled  SubtaskOutcome = "cancelled"
	OutcomeWaiting    SubtaskOutcome = "waiting_on_you"
	OutcomeBlocked    SubtaskOutcome = "blocked"
	OutcomeNotCreated SubtaskOutcome = "not_created"
)

// releases reports an outcome that unblocks the subtasks waiting for it:
// A done task (won't do included) counts as no blocker, and a
// rejected proposal is closed as won't do or never created.
func (o SubtaskOutcome) releases() bool {
	return o == OutcomeDone || o == OutcomeWontDo || o == OutcomeRejected
}

// SettleSubtasks is the outcome of each of a task's agent subtasks (all
// of them: their blocked-by edges stay among them), "" for those not
// settled. It reads only the proposals' states, the task rows' statuses
// and whether a run was recorded, each written in a transaction that
// then tries the task's pending wake (the store's fireWakes). A proposal
// waiting for the owner's go never settles as blocked: the owner's
// decision comes first, whatever its blockers.
func SettleSubtasks(items []AgentSubtask) map[int64]SubtaskOutcome {
	out := make(map[int64]SubtaskOutcome, len(items))
	for _, s := range items {
		out[s.ID] = ownOutcome(s)
	}
	for changed := true; changed; {
		changed = false
		for _, s := range items {
			if out[s.ID] != "" || s.Ran || s.State == ProposalProposed {
				continue
			}
			if slices.ContainsFunc(s.BlockedBy, func(b int64) bool { o := out[b]; return o != "" && !o.releases() }) {
				out[s.ID], changed = OutcomeBlocked, true
			}
		}
	}
	return out
}

// ownOutcome is s's outcome from its own state and row alone.
func ownOutcome(s AgentSubtask) SubtaskOutcome {
	switch {
	case s.State == ProposalRejected:
		return OutcomeRejected
	case s.State == ProposalFailed:
		return OutcomeNotCreated
	case s.Subtask == 0:
		return ""
	case s.Status == StatusDone:
		return OutcomeDone
	case s.Status == StatusWontDo:
		return OutcomeWontDo
	case s.Status == StatusBacklog && s.Ran:
		return OutcomeCancelled
	case s.Status == StatusWaitingOnYou && s.Ran:
		return OutcomeWaiting
	}
	return ""
}

// WakeResult is what a fired wake reports of one subtask it waited for.
type WakeResult struct {
	Proposal int64          `json:"proposal"`
	Title    string         `json:"title"`
	Mode     string         `json:"mode"`
	Outcome  SubtaskOutcome `json:"outcome"`
	// TaskID and Subtask are the subtask's Gordon id, 0 for a proposal
	// never created.
	TaskID  int64  `json:"task_id,omitempty"`
	Subtask int64  `json:"subtask,omitempty"`
	Status  string `json:"status,omitempty"`
	// Reason is why a subtask not created could not be.
	Reason string `json:"reason,omitempty"`
}

// FiredWake is a fired wake as the store holds it: the task's next run
// reports Results.
type FiredWake struct {
	ID      int64        `json:"id"`
	Results []WakeResult `json:"results"`
}

// SubtaskWrites are what a subtask command's decision asks the store to
// write in its transaction: the proposals a create-subtasks records (and
// its wake), the wake a wait-for-subtasks records, or the owner's go or
// no-go. The store holds the caps and the transitions: a write the
// ledger refuses at commit leaves the decision without its actions.
type SubtaskWrites struct {
	// Parent is the task's Gordon id.
	Parent int64 `json:"parent"`
	// Batch is the create-subtasks' key; Proposals its subtasks.
	Batch     string        `json:"batch,omitempty"`
	Proposals []NewProposal `json:"proposals,omitempty"`
	// WakeKey is the key of the command whose wake the store records:
	// over the batch's proposals (WakeBatch), else over WaitFor (task
	// keys of subtasks), or, with neither, over every proposal of the
	// task no fired wake reported.
	WakeKey   string  `json:"wake_key,omitempty"`
	WakeBatch bool    `json:"wake_batch,omitempty"`
	WaitFor   []int64 `json:"wait_for,omitempty"`
	// Decide is the owner's go or no-go.
	Decide *ProposalDecision `json:"decide,omitempty"`
}

// NewProposal is one subtask a create-subtasks records: its key (the
// create-task action's value), position, title, mode, state (proposed)
// and the keys of the earlier subtasks it waits for. Standalone marks a
// standalone task an ask filed (AgentSubtasks.Tasks).
type NewProposal struct {
	Key        string   `json:"key"`
	Position   int      `json:"position"`
	Title      string   `json:"title"`
	Mode       string   `json:"mode"`
	State      string   `json:"state"`
	BlockedBy  []string `json:"blocked_by,omitempty"`
	Standalone bool     `json:"standalone,omitempty"`
	// Cores and Memory are the choices the agent asked for, "" for none.
	Cores  string `json:"cores,omitempty"`
	Memory string `json:"memory,omitempty"`
}

// ProposalDecision is the owner's go (Approve) or no-go on Proposals
// (empty: every proposal still waiting), recorded under the request key
// By.
type ProposalDecision struct {
	Approve   bool    `json:"approve"`
	Proposals []int64 `json:"proposals,omitempty"`
	By        string  `json:"by"`
}

// RejectedClose are the writes that close a rejected proposal's created
// subtask as won't do: the Won't Do label, then the task marked done, as
// a close command writes them. The store queues them for a proposal the
// owner rejects after its subtask was created.
func RejectedClose(subtask int64) []action.Action {
	target := action.Task(subtask)
	label := action.New(action.AddLabel, target, WontDoLabel)
	return []action.Action{label, action.New(action.MarkDone, target, "").WaitFor(label)}
}
