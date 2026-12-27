package route

import (
	"fmt"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
)

// Refusals of the agent-created subtask commands.
const (
	// ReasonSubtaskDepth refuses subtasks of a task that is itself an
	// agent's subtask: an agent's subtasks create none.
	ReasonSubtaskDepth = "subtask-depth"
	// ReasonSubtaskCap refuses subtasks past MaxAgentSubtasksPerTask.
	ReasonSubtaskCap = "subtask-cap"
	// ReasonNotAgentSubtask refuses a wait for a task that is not one of
	// the task's agent subtasks.
	ReasonNotAgentSubtask = "not-agent-subtask"
	// ReasonNothingToWaitFor refuses a wait with no subtask left to wait
	// for.
	ReasonNothingToWaitFor = "nothing-to-wait-for"
	// ReasonUnknownProposal refuses a go or no-go naming a proposal that
	// is not the task's.
	ReasonUnknownProposal = "unknown-proposal"
	// ReasonNoProposals refuses a go or no-go with no proposal waiting.
	ReasonNoProposals = "no-proposals"
	// ReasonProposalsDecided is a go or no-go on proposals the owner
	// decided already.
	ReasonProposalsDecided = "proposals-decided"
	// ReasonOwnerOnly refuses a go or no-go stored under an agent's key
	// that is no ask's, or under Gordon's own key: only the owner, or an
	// ask for the owner, decides an agent's proposals.
	ReasonOwnerOnly = "owner-only"
	// ReasonNoWake ignores a wake the store holds no fired record of.
	ReasonNoWake = "no-wake"
	// ReasonProposalNotApproved refuses a start (the owner's start
	// command, a start waiting for its blockers, a chain's or the scheduler's
	// step) of an agent's subtask the owner has not approved: proposed or
	// rejected. Only the owner's go approves one.
	ReasonProposalNotApproved = "proposal-not-approved"
)

// BatchKey is the key of a create-subtasks of the task parent under
// command key key: unique across tasks (an MCP key derived from the
// arguments is unique only per task), and a valid command key.
func BatchKey(parent int64, key string) string { return fmt.Sprintf("t%d.%s", parent, key) }

// SubtaskKey is the create-Gordon id of the subtask at position of the
// batch: the mark its task carries, and its proposal's key.
func SubtaskKey(batch string, position int) string { return fmt.Sprintf("%s.%d", batch, position) }

// runSubtaskCommand decides an agent-created subtask command (the old
// single create-subtask included) on the fresh task t; it reports false
// for any other command.
func (r Router) runSubtaskCommand(res *commanded, c event.Command, proj profile.Project, t event.Task, st State, led Ledger) bool {
	switch c.Name {
	case event.CommandCreateSubtask:
		c.Subtasks = &event.CommandSubtasks{Items: []event.CommandNewSubtask{{Title: c.Subtask.Title,
			Description: c.Subtask.Description, Mode: event.SubtaskDo}}}
		res.subtasks = r.cmdCreateSubtasks(&res.fd, proj, c, t, st)
	case event.CommandCreateSubtasks:
		res.subtasks = r.cmdCreateSubtasks(&res.fd, proj, c, t, st)
	case event.CommandWaitSubtasks:
		res.subtasks = cmdWaitSubtasks(&res.fd, c, t, st)
	case event.CommandApproveSubtasks, event.CommandRejectSubtasks:
		res.subtasks = cmdDecideSubtasks(&res.fd, c, t, st)
		res.requeue = res.subtasks != nil
		if c.Start && res.subtasks != nil {
			r.approveAndStart(res, proj, c, t, st, led)
		}
	case event.CommandWake:
		r.cmdWake(res, proj, t, st, led)
	default:
		return false
	}
	return true
}

// subtaskState is the store's subtasks of t, refusing a done task and
// retrying an unread state; nil once fd holds why.
func subtaskState(fd *FamilyDecision, t event.Task, st State) *AgentSubtasks {
	if t.Done {
		refuse(fd, ReasonTaskDone)
		return nil
	}
	return storedSubtasks(fd, st)
}

// storedSubtasks is the store's subtasks of the command's task, retrying
// an unread state; nil once fd holds why.
func storedSubtasks(fd *FamilyDecision, st State) *AgentSubtasks {
	if st.AgentSubtasks == nil {
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
	}
	return st.AgentSubtasks
}

// cmdCreateSubtasks creates the subtasks an agent asks for, in t's
// project, each through the create-task path (Router.NewTask, the
// owner's createTask's) with t as its parent: a create-task action per
// subtask, each after the one before it (a subtask's blockers among its
// siblings exist when it is created), and the parent's notice listing
// the proposals that wait for the owner's go: every subtask is a
// proposal (a do, the one mode). Refused whole on a nested
// task, past the cap, or on a field the configuration refuses.
func (r Router) cmdCreateSubtasks(fd *FamilyDecision, proj profile.Project, c event.Command, t event.Task, st State) *SubtaskWrites {
	have := subtaskState(fd, t, st)
	switch {
	case have == nil:
		return nil
	case have.Nested:
		fd.Outcome, fd.Reason = Reject, ReasonSubtaskDepth
		return nil
	case len(have.Items)+len(c.Subtasks.Items) > MaxAgentSubtasksPerTask:
		fd.Outcome, fd.Reason = Reject, ReasonSubtaskCap
		return nil
	case st.Defaults == nil:
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
		return nil
	}
	batch := BatchKey(t.ID, c.Key)
	w := &SubtaskWrites{Parent: t.ID, Batch: batch}
	if c.Subtasks.Wake {
		w.WakeKey, w.WakeBatch = batch, true
	}
	var proposed []notice.Proposed
	for i, item := range c.Subtasks.Items {
		key := SubtaskKey(batch, i)
		spec, reason := r.subtaskSpec(proj, *st.Defaults, t.ID, item)
		if reason != "" {
			fd.Outcome, fd.Reason, fd.Actions = Reject, reason, nil
			return nil
		}
		p := NewProposal{Key: key, Position: i, Title: item.Title, Mode: item.Mode, State: ProposalProposed,
			Cores: item.Cores, Memory: item.Memory}
		for _, b := range item.BlockedBy {
			p.BlockedBy = append(p.BlockedBy, SubtaskKey(batch, b))
		}
		proposed = append(proposed, notice.Proposed{Title: item.Title, Mode: item.Mode})
		spec.Proposal, spec.SiblingBlockers = true, p.BlockedBy
		a := createTask(proj.ID, key, spec)
		if i > 0 {
			a = a.WaitFor(fd.Actions[len(fd.Actions)-1])
		}
		fd.Actions = append(fd.Actions, a)
		w.Proposals = append(w.Proposals, p)
	}
	if len(proposed) > 0 {
		fd.Actions = append(fd.Actions, r.proposedNotice(t, batch, proposed))
	}
	fd.Outcome = Act
	return w
}

// subtaskSpec is the new task of the agent's subtask item of parent, or
// why it is refused: a cores or memory choice the configuration does not
// list is refused with set-resources' reason (ReasonUnknownCores,
// ReasonUnknownMemory), the rest as Router.NewTask refuses it.
func (r Router) subtaskSpec(proj profile.Project, d ProjectDefaults, parent int64,
	item event.CommandNewSubtask) (NewTaskSpec, string) {
	switch {
	case item.Cores != "" && !slices.Contains(r.Choices.Cores, item.Cores):
		return NewTaskSpec{}, ReasonUnknownCores
	case item.Memory != "" && !slices.Contains(r.Choices.Memory, item.Memory):
		return NewTaskSpec{}, ReasonUnknownMemory
	}
	return r.NewTask(proj, d, event.CommandNewTask{Title: item.Title, Description: item.Description,
		Agent: item.Agent, Mode: item.Mode, Effort: item.Effort, Cores: item.Cores, Memory: item.Memory,
		Relations: []event.CommandRelation{{Kind: event.RelationParent, Other: parent}}})
}

// proposedNotice is the parent's notice listing the proposals of the
// create-subtasks keyed batch, posted once per batch.
func (r Router) proposedNotice(t event.Task, batch string, items []notice.Proposed) action.Action {
	a := action.New(action.PostNotice, action.Task(t.ID), notice.SubtasksProposed)
	a.Key += ":" + batch
	a.Detail = notice.ProposedText(r.agentName(t), r.Config.Policy.Trigger, items)
	return a
}

// agentName is t's one agent, else notice.UnnamedAgent.
func (r Router) agentName(t event.Task) string {
	if agents := r.agents(t); len(agents) == 1 {
		return agents[0]
	}
	return notice.UnnamedAgent
}

// cmdWaitSubtasks records the agent's wake request over the subtasks
// it names (Gordon ids of its agent subtasks), or over every agent
// subtask of t no fired wake reported: one pending wake per task, a new
// request joining it.
func cmdWaitSubtasks(fd *FamilyDecision, c event.Command, t event.Task, st State) *SubtaskWrites {
	have := subtaskState(fd, t, st)
	if have == nil {
		return nil
	}
	for _, id := range c.WaitFor {
		if _, ok := have.BySubtask(id); !ok {
			fd.Outcome, fd.Reason = Reject, ReasonNotAgentSubtask
			return nil
		}
	}
	if len(c.WaitFor) == 0 && !slices.ContainsFunc(have.Items, func(s AgentSubtask) bool { return !s.Reported }) {
		refuse(fd, ReasonNothingToWaitFor)
		return nil
	}
	fd.Outcome = Act
	return &SubtaskWrites{Parent: t.ID, WakeKey: BatchKey(t.ID, c.Key), WaitFor: c.WaitFor}
}

// cmdDecideSubtasks is the owner's go or no-go on t's proposals: those
// named, or every one still waiting. Only the owner decides, or an ask
// for the owner (event.AskKeyPrefix): a command under Gordon's own key or
// an agent's that is no ask's is refused (the MCP server sends none but
// an ask's, and Parse refuses one on a synthetic row or an agent's row
// that is no ask's). An archived parent's are decided too
// (touchesArchived): its proposals' subtasks are live tasks. The
// store makes each transition once, from proposed; a no-go naming an
// approved subtask not created yet rejects it too (Rejectable). A
// rejected subtask already created is closed as won't do. A done parent
// is decided too: an agent proposes follow-ups and its pull request
// merging closes the parent before the owner reads them.
func cmdDecideSubtasks(fd *FamilyDecision, c event.Command, t event.Task, st State) *SubtaskWrites {
	agent := strings.HasPrefix(c.Key, event.AgentKeyPrefix) && !strings.HasPrefix(c.Key, event.AskKeyPrefix)
	if agent || strings.HasPrefix(c.Key, event.SyntheticKeyPrefix) {
		fd.Outcome, fd.Reason = Reject, ReasonOwnerOnly
		return nil
	}
	have := storedSubtasks(fd, st)
	if have == nil {
		return nil
	}
	ids := c.Proposals
	for _, id := range ids {
		if _, ok := have.Proposal(id); !ok {
			fd.Outcome, fd.Reason = Reject, ReasonUnknownProposal
			return nil
		}
	}
	reject := c.Name == event.CommandRejectSubtasks
	decidable := func(s AgentSubtask) bool {
		if len(ids) == 0 {
			return s.State == ProposalProposed
		}
		return slices.Contains(ids, s.ID) && (s.State == ProposalProposed || reject && s.Rejectable())
	}
	switch {
	case len(ids) == 0 && len(have.Waiting()) == 0:
		refuse(fd, ReasonNoProposals)
		return nil
	case !slices.ContainsFunc(have.Items, decidable):
		fd.Outcome, fd.Reason = Duplicate, ReasonProposalsDecided
		return nil
	}
	fd.Outcome = Act
	return &SubtaskWrites{Parent: t.ID, Decide: &ProposalDecision{Approve: c.Name == event.CommandApproveSubtasks,
		Proposals: ids}}
}

// approveAndStart is the start half of an approve-subtasks with start,
// once its go passed cmdDecideSubtasks: the task's chain starts with the
// approval, in the same decision, or the whole command is refused as a
// start of the task would be (a closed task, a run live on it, and on a
// chain parent not under way every refusal of cmdStart), approving
// nothing. A task that is no chain parent has its approved subtasks
// started by the agent subtask scheduler (agentSubtasks), and a chain
// already under way steps (chain): the approval's requeue starts them.
// A chain parent not under way starts as a start command starts it
// (startChain), its decision requeued unless the start waits for its
// agent's assignment or its blockers.
func (r Router) approveAndStart(res *commanded, proj profile.Project, c event.Command, t event.Task, st State, led Ledger) {
	fd := &res.fd
	switch {
	case t.Done:
		refuse(fd, ReasonTaskDone)
	case len(liveRuns(t, led)) > 0:
		fd.Outcome, fd.Reason = Duplicate, ReasonRunActive
	case !r.chainParent(t) || slices.Contains(chainActiveStatuses, led.TaskStatus(t.ID)):
		return
	default:
		res.requeue = r.cmdStart(fd, proj, t, c, st, led)
	}
	if fd.Outcome != Act {
		res.subtasks, res.requeue, fd.Actions = nil, false, nil
	}
}
