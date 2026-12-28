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
//
// A standalone batch (an ask's create_task) proposes tasks related to t
// instead, each in the project it names (t's by default), with that
// project's defaults: t being itself an agent's subtask does not refuse
// it, since it creates no subtask.
func (r Router) cmdCreateSubtasks(fd *FamilyDecision, proj profile.Project, c event.Command, t event.Task, st State) *SubtaskWrites {
	have := subtaskState(fd, t, st)
	standalone := c.Subtasks.Standalone
	switch {
	case have == nil:
		return nil
	case have.Nested && !standalone:
		fd.Outcome, fd.Reason = Reject, ReasonSubtaskDepth
		return nil
	case len(have.Proposals())+len(c.Subtasks.Items) > MaxAgentSubtasksPerTask:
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
		target, spec, reason := r.proposalTask(proj, c.Subtasks.Standalone, item, t, st)
		if reason.reason != "" {
			fd.Outcome, fd.Reason, fd.Actions = reason.outcome, reason.reason, nil
			return nil
		}
		p := NewProposal{Key: key, Position: i, Title: item.Title, Mode: item.Mode, State: ProposalProposed,
			Standalone: standalone, Cores: item.Cores, Memory: item.Memory}
		for _, b := range item.BlockedBy {
			p.BlockedBy = append(p.BlockedBy, SubtaskKey(batch, b))
		}
		np := notice.Proposed{Title: item.Title, Mode: item.Mode}
		if standalone {
			np.Project = target.Name
		}
		proposed = append(proposed, np)
		spec.Proposal, spec.SiblingBlockers = true, p.BlockedBy
		a := createTask(target.ID, key, spec)
		if i > 0 {
			a = a.WaitFor(fd.Actions[len(fd.Actions)-1])
		}
		fd.Actions = append(fd.Actions, a)
		w.Proposals = append(w.Proposals, p)
	}
	if len(proposed) > 0 {
		fd.Actions = append(fd.Actions, r.proposedNotice(t, batch, standalone, proposed))
	}
	fd.Outcome = Act
	return w
}

// refusal is why a proposal cannot be created: its outcome and reason.
type refusal struct {
	outcome Outcome
	reason  string
}

// proposalTask is the project and the task of a proposal item of the
// create-subtasks on t: a subtask of t in t's project (proj), or a
// standalone task related to t in the project item names (proj when it
// names none), with its project's defaults (st.ItemDefaults, retried
// when unread) and its parent's project recorded, which the link of its
// proposal requeues. A refusal's reason is "" when it can be created.
func (r Router) proposalTask(proj profile.Project, standalone bool, item event.CommandNewSubtask, t event.Task,
	st State) (profile.Project, NewTaskSpec, refusal) {
	if reason := r.resourceRefusal(item); reason != "" {
		return proj, NewTaskSpec{}, refusal{Reject, reason}
	}
	n := event.CommandNewTask{Title: item.Title, Description: item.Description, Agent: item.Agent,
		Mode: item.Mode, Effort: item.Effort, Priority: item.Priority, Cores: item.Cores, Memory: item.Memory,
		CopyAttachments: item.CopyAttachments, Relations: []event.CommandRelation{{Kind: event.RelationParent, Other: t.ID}}}
	target, d := proj, *st.Defaults
	if standalone {
		n.Relations[0].Kind = event.RelationRelated
		if item.Project != "" && item.Project != proj.Name {
			other, ok := r.Config.ProjectNamed(item.Project)
			if !ok {
				return target, NewTaskSpec{}, refusal{Reject, ReasonProjectNotConfigured}
			}
			od, read := st.ItemDefaults[item.Project]
			if !read {
				return target, NewTaskSpec{}, refusal{Retry, ReasonStateUnavailable}
			}
			target, d = other, od
		}
	}
	spec, reason := r.NewTask(target, d, n)
	if reason != "" {
		return target, spec, refusal{Reject, reason}
	}
	if standalone {
		spec.ParentProject = proj.ID
	}
	return target, spec, refusal{}
}

// resourceRefusal is why a proposal item's cores or memory choice is
// refused, "" when the configuration lists both: set-resources' reason
// (ReasonUnknownCores, ReasonUnknownMemory).
func (r Router) resourceRefusal(item event.CommandNewSubtask) string {
	switch {
	case item.Cores != "" && !slices.Contains(r.Choices.Cores, item.Cores):
		return ReasonUnknownCores
	case item.Memory != "" && !slices.Contains(r.Choices.Memory, item.Memory):
		return ReasonUnknownMemory
	}
	return ""
}

// proposedNotice is the parent's notice listing the proposals of the
// create-subtasks keyed batch, posted once per batch: its subtasks, or
// the standalone tasks an ask filed.
func (r Router) proposedNotice(t event.Task, batch string, standalone bool, items []notice.Proposed) action.Action {
	kind, text := notice.SubtasksProposed, notice.ProposedText(r.agentName(t), r.Config.Policy.Trigger, items)
	if standalone {
		kind, text = notice.TasksProposed, notice.TasksProposedText(r.agentName(t), r.Config.Policy.Trigger, items)
	}
	a := action.New(action.PostNotice, action.Task(t.ID), kind)
	a.Key += ":" + batch
	a.Detail = text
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
	case !slices.ContainsFunc(have.Proposals(), decidable):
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
