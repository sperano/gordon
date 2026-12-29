package event

import (
	"fmt"
	"slices"
	"strings"
)

// The agent-created subtask commands (nextgen Gordon M4.7). An agent
// proposes subtasks of its own task through Gordon's MCP server
// (create-subtasks) and asks to be woken once they are settled
// (wait-for-subtasks); the owner gives the go or the no-go on its `do`
// proposals (approve-subtasks, reject-subtasks); Gordon wakes the agent
// with its own wake command once every subtask it waits for is settled.
const (
	// CommandCreateSubtasks creates subtasks of the agent's own task,
	// each proposed and waiting for the owner's go.
	CommandCreateSubtasks CommandName = "create-subtasks"
	// CommandWaitSubtasks asks Gordon to wake the agent's task (its next
	// run) once the named subtasks are settled.
	CommandWaitSubtasks CommandName = "wait-for-subtasks"
	// CommandApproveSubtasks is the owner's go for proposed subtasks.
	CommandApproveSubtasks CommandName = "approve-subtasks"
	// CommandRejectSubtasks is the owner's no-go: the proposals are
	// rejected and their subtasks closed as won't do.
	CommandRejectSubtasks CommandName = "reject-subtasks"
	// CommandWake is Gordon's own wake of a task whose subtasks it waited
	// for are settled: the task's next run, with what happened to each.
	// Only a synthetic command (Gordon's own) carries it.
	CommandWake CommandName = "wake"
)

// GordonCommands are the commands only Gordon sends itself, on a
// synthetic row: the /v2/ API, the web app and the agents never do.
var GordonCommands = []CommandName{CommandWake, CommandPlanRun}

// SubtaskDo is the one mode an agent's subtask may take: the label
// modes and ask are not an agent's to give, and every subtask is a
// proposal the owner approves.
const SubtaskDo = NewTaskDo

// SubtaskModes are the modes an agent's subtask may take.
var SubtaskModes = []string{SubtaskDo}

// Bounds of the subtask commands.
const (
	// MaxSubtasksPerCommand is the most subtasks one create-subtasks
	// creates (the MCP server's per-call cap).
	MaxSubtasksPerCommand = 8
	// MaxProposalsPerCommand is the most proposals one approve or reject
	// names. A command body names at least one: only the owner's
	// one-word comment, which carries no body, decides every proposal
	// still waiting when it is processed.
	MaxProposalsPerCommand = 64
	// MaxWaitSubtasks is the most subtasks one wait-for-subtasks names.
	MaxWaitSubtasks = 64
)

// CommandNewSubtask is one subtask of a create-subtasks: its title, its
// description's Markdown, its mode, and optionally its agent and effort
// (the project's defaults otherwise). BlockedBy are the positions (from
// 0) of earlier subtasks of the same command it waits for: only earlier
// ones, so the command's graph never has a cycle. Project is a
// standalone proposal's project (CommandSubtasks.Standalone), "" for the
// task's own; a subtask names none.
type CommandNewSubtask struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Mode        string `json:"mode"`
	Agent       string `json:"agent,omitempty"`
	Effort      string `json:"effort,omitempty"`
	// Priority is one of TaskPriorities; "" gives the subtask normal.
	Priority string `json:"priority,omitempty"`
	// Cores and Memory name choices of the trusted dispatch
	// configuration (as set-resources' do), "" for none.
	Cores     string `json:"cores,omitempty"`
	Memory    string `json:"memory,omitempty"`
	BlockedBy []int  `json:"blocked_by,omitempty"`
	Project   string `json:"project,omitempty"`
	// CopyAttachments are existing attachments (their Gordon ids) copied
	// into the task once it is created.
	CopyAttachments []int64 `json:"copy_attachments,omitempty"`
}

// CommandSubtasks is a create-subtasks' subtasks, in order, and whether
// the agent asks to be woken once they are all settled. Standalone
// makes its items standalone tasks, as an ask's create_task filed them
// before it filed backlog tasks instead (nothing sends such a batch
// now; stored ones stay decidable): each related to the task instead
// of its subtask, in the project it names, and a proposal of the task
// the owner decides as a subtask's; such a batch neither wakes nor
// blocks.
type CommandSubtasks struct {
	Items      []CommandNewSubtask `json:"items"`
	Wake       bool                `json:"wake,omitempty"`
	Standalone bool                `json:"standalone,omitempty"`
}

// validSubtaskCommand checks a subtask command's own argument and that
// it carries no other: create-subtasks its subtasks, wait-for-subtasks
// its subtask ids, approve and reject their proposal ids, wake its wake.
func (c Command) validSubtaskCommand() error {
	others := []bool{c.Text != "", c.Subtask != nil, c.Flag != nil, c.Agent != "", c.Relation != nil,
		c.Chain != 0}
	if slices.Contains(others, true) || c.argsBesides(c.Name) {
		return fmt.Errorf("%w: %s takes only its own argument", ErrMalformed, c.Name)
	}
	switch c.Name {
	case CommandCreateSubtasks:
		return c.validCreateSubtasks()
	case CommandWaitSubtasks:
		return validIDs("subtask", c.WaitFor, MaxWaitSubtasks)
	case CommandApproveSubtasks, CommandRejectSubtasks:
		if len(c.Proposals) == 0 {
			return fmt.Errorf("%w: %s names the proposals it decides", ErrMalformed, c.Name)
		}
		return validIDs("proposal", c.Proposals, MaxProposalsPerCommand)
	case CommandWake:
		if c.Wake <= 0 {
			return fmt.Errorf("%w: wake needs a positive wake id", ErrMalformed)
		}
	}
	return nil
}

// argsBesides reports a subtask argument set on c that is not name's:
// approve and reject share their proposals.
func (c Command) argsBesides(name CommandName) bool {
	decides := name == CommandApproveSubtasks || name == CommandRejectSubtasks
	return c.Subtasks != nil && name != CommandCreateSubtasks || c.WaitFor != nil && name != CommandWaitSubtasks ||
		c.Proposals != nil && !decides || c.Wake != 0 && name != CommandWake
}

// subtaskArgsSet reports any subtask command argument on c, which only
// the subtask commands take.
func (c Command) subtaskArgsSet() bool {
	return c.Subtasks != nil || c.WaitFor != nil || c.Proposals != nil || c.Wake != 0
}

// validCreateSubtasks checks a create-subtasks' subtasks: one to
// MaxSubtasksPerCommand, each titled, of an agent subtask mode, its
// agent and effort shaped as a create-task's, and blocked only by
// earlier ones, each once.
func (c Command) validCreateSubtasks() error {
	if c.Subtasks == nil {
		return fmt.Errorf("%w: create-subtasks needs its subtasks", ErrMalformed)
	}
	items := c.Subtasks.Items
	if len(items) == 0 || len(items) > MaxSubtasksPerCommand {
		return fmt.Errorf("%w: create-subtasks takes 1 to %d subtasks", ErrMalformed, MaxSubtasksPerCommand)
	}
	if c.Subtasks.Standalone && c.Subtasks.Wake {
		return fmt.Errorf("%w: standalone tasks take no wake", ErrMalformed)
	}
	for i, s := range items {
		if err := s.valid(i, c.Subtasks.Standalone); err != nil {
			return fmt.Errorf("%w: subtask %d: %s", ErrMalformed, i,
				strings.TrimPrefix(err.Error(), ErrMalformed.Error()+": "))
		}
	}
	return nil
}

func (s CommandNewSubtask) valid(position int, standalone bool) error {
	switch {
	case !standalone && s.Project != "":
		return fmt.Errorf("%w: a subtask is in its task's project: only a standalone task names one", ErrMalformed)
	case standalone && len(s.BlockedBy) > 0:
		return fmt.Errorf("%w: a standalone task takes no blocked_by", ErrMalformed)
	case s.Project != "":
		if err := validProjectName(s.Project); err != nil {
			return err
		}
	}
	if err := checkText("title", s.Title, MaxSubtaskTitle, true); err != nil {
		return err
	}
	if err := checkText("description", s.Description, MaxSubtaskDescText, false); err != nil {
		return err
	}
	if !slices.Contains(SubtaskModes, s.Mode) {
		return fmt.Errorf("%w: mode %q: a subtask takes one of %v", ErrMalformed, s.Mode, SubtaskModes)
	}
	if err := (CommandNewTask{Agent: s.Agent, Effort: s.Effort, Priority: s.Priority,
		CopyAttachments: s.CopyAttachments}).validFields(); err != nil {
		return err
	}
	switch {
	case !validChoice(s.Cores):
		return fmt.Errorf("%w: cores must be empty or at most %d bytes of printable UTF-8", ErrMalformed, MaxChoiceLength)
	case !validChoice(s.Memory):
		return fmt.Errorf("%w: memory must be empty or at most %d bytes of printable UTF-8", ErrMalformed, MaxChoiceLength)
	}
	for i, b := range s.BlockedBy {
		switch {
		case b < 0 || b >= position:
			return fmt.Errorf("%w: blocked_by %d: a subtask waits only for an earlier one", ErrMalformed, b)
		case slices.Contains(s.BlockedBy[:i], b):
			return fmt.Errorf("%w: blocked_by %d is named twice", ErrMalformed, b)
		}
	}
	return nil
}

// validIDs checks a list of ids: at most max, each positive and once.
func validIDs(what string, ids []int64, max int) error {
	if len(ids) > max {
		return fmt.Errorf("%w: at most %d %s ids", ErrMalformed, max, what)
	}
	for i, id := range ids {
		if id <= 0 || slices.Contains(ids[:i], id) {
			return fmt.Errorf("%w: %s ids must be positive, each once", ErrMalformed, what)
		}
	}
	return nil
}
