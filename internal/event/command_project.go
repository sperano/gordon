package event

import (
	"fmt"
	"regexp"
	"slices"
)

// CommandProject is the kind of a command on a project rather than on
// one of its tasks: a create-task, whose task does not exist yet.
const CommandProject Kind = "command/project"

// CommandCreateTask creates a task in a configured project (the web
// app's createTask): its NewTask, in its Project.
const CommandCreateTask CommandName = "create-task"

// MaxProjectNameLength bounds a create-task's project name.
const MaxProjectNameLength = 64

// The modes a create-task may give its task. Ops takes an ops target,
// and only the owner's web command gives it (checkWebOnly).
const (
	NewTaskAsk = "ask"
	NewTaskDo  = "do"
	NewTaskOps = "ops"
)

// NewTaskModes are the modes a create-task may give its task.
var NewTaskModes = []string{NewTaskAsk, NewTaskDo, NewTaskOps}

// MaxEffortLength bounds a create-task's effort; MaxNewTaskRelations the
// relations it sets; MaxNewTaskAttachments the uploads it attaches.
const (
	MaxEffortLength       = 32
	MaxNewTaskRelations   = 16
	MaxNewTaskAttachments = 10
)

// effortName is what a create-task's effort may hold. The router still
// checks the task's agent takes it.
var effortName = regexp.MustCompile(`^[a-z0-9-]+$`)

// CommandNewTask is a create-task's task: its title, its description's
// Markdown and its typed fields. An empty Agent, Mode or Effort takes
// the project's default.
type CommandNewTask struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	// Agent is the agent variant the task is assigned to.
	Agent string `json:"agent,omitempty"`
	// Mode is one of NewTaskModes, and OpsTarget its ops target
	// (profile.OpsTargets) when Mode is ops.
	Mode      string `json:"mode,omitempty"`
	OpsTarget string `json:"ops_target,omitempty"`
	Effort    string `json:"effort,omitempty"`
	// Priority is one of TaskPriorities; "" gives the new task normal.
	Priority string `json:"priority,omitempty"`
	// Cores and Memory name choices in the trusted dispatch configuration.
	Cores  string `json:"cores,omitempty"`
	Memory string `json:"memory,omitempty"`
	// Account names a subscription account the task's agent's runner
	// lists in the trusted routing configuration; "" for none.
	Account string `json:"account,omitempty"`
	// Local and ManualSteps are the task's flags.
	Local       bool `json:"local,omitempty"`
	ManualSteps bool `json:"manual_steps,omitempty"`
	// AutoMerge, when set, says whether the task takes the trusted
	// auto-merge label, as a merge when green on it would: its pull
	// request is merged once ready. Nil takes the project's auto-merge
	// setting (route.ProjectDefaults.AutoMerge).
	AutoMerge *bool `json:"auto_merge,omitempty"`
	// Relations relate the new task to existing ones (never Remove).
	Relations []CommandRelation `json:"relations,omitempty"`
	// RequestRelations relate the new task to the tasks earlier
	// create-tasks make, which may not exist yet: the task is created
	// once each of them is.
	RequestRelations []CommandRequestRelation `json:"request_relations,omitempty"`
	// Send sends the task its first message once it is created: in ask
	// mode the description (the title without one) to the ask lane, in
	// do mode a start, whose run reads the description.
	Send bool `json:"send,omitempty"`
	// AskFirst sends the task, a do task, its description as its first
	// ask (under AskFirstKey), asking the Session to answer it or to
	// propose a plan as subtasks the owner approves; never with Send.
	AskFirst bool `json:"ask_first,omitempty"`
	// PlanNow sends the task, a do task, a planning request (under
	// PlanNowKey) once it is created: its project's Session drafts its
	// plan, which only the owner approves; never with Send or AskFirst.
	PlanNow bool `json:"plan_now,omitempty"`
	// BranchedFrom is the transcript entry (Gordon's id) of the message
	// the task is branched from, in the thread of its one parent; 0 for a
	// task branched from none. The parent's thread then says so, and
	// links the task once it is created.
	BranchedFrom int64 `json:"branched_from,omitempty"`
	// Attachments are the uploads (their ids) attached to the task once it
	// is created, before its first message.
	Attachments []int64 `json:"attachments,omitempty"`
	// CopyAttachments are existing attachments (their Gordon ids) copied
	// into the task's attachments once it is created, before its first
	// message: an agent's create_task copies those of the tasks it reads.
	CopyAttachments []int64 `json:"copy_attachments,omitempty"`
	// Origin is who filed the task, one of NewTaskOrigins; "" for the
	// owner's. Only an agent's row may set it (checkCreateTaskOrigin).
	Origin string `json:"origin,omitempty"`
}

// BranchParent is the parent of a task branched from a message (the
// task whose thread holds BranchedFrom): its one parent relation's task,
// 0 for a task that is no branch.
func (n CommandNewTask) BranchParent() int64 {
	if n.BranchedFrom == 0 {
		return 0
	}
	for _, r := range n.Relations {
		if r.Kind == RelationParent {
			return r.Other
		}
	}
	return 0
}

// projectName is what a create-task's project may hold: A-Z a-z 0-9 . _ -,
// no space or slash, so it reads unambiguously in the delivery key. The
// router still checks it names a configured project.
var projectName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// Kind is the inbox kind of c: CommandGlobal for a cancel-build, CommandProject for a create-task, CommandTask for every
// other command.
func (c Command) Kind() Kind {
	if c.globalCommand() {
		return CommandGlobal
	}
	if c.Name == CommandCreateTask {
		return CommandProject
	}
	return CommandTask
}

// projectDeliveryKey names a create-task: the same key in the same
// project is one command, however often it is sent.
func (c Command) projectDeliveryKey() string {
	return ProjectCommandKey(c.Project, c.Key)
}

// ProjectCommandKey is the delivery and request key of the create-task
// stored under key in project.
func ProjectCommandKey(project, key string) string {
	return fmt.Sprintf("command/project/%s/%s", project, key)
}

// validCreateTask checks a create-task: its key, project and new task,
// and none of a task command's arguments.
func (c Command) validCreateTask() error {
	switch {
	case !validKey(c.Key):
		return errBadKey()
	case c.Task != 0:
		return fmt.Errorf("%w: create-task names a project, not a task", ErrMalformed)
	case validProjectName(c.Project) != nil:
		return validProjectName(c.Project)
	case c.NewTask == nil:
		return fmt.Errorf("%w: create-task needs a new task", ErrMalformed)
	case c.Agent != "" || c.Relation != nil || c.Text != "" || c.Subtask != nil || c.Flag != nil ||
		c.Chain != 0 || c.subtaskArgsSet():
		return fmt.Errorf("%w: create-task takes only its project and its new task", ErrMalformed)
	}
	if err := checkText("title", c.NewTask.Title, MaxSubtaskTitle, true); err != nil {
		return err
	}
	if err := checkText("description", c.NewTask.Description, MaxSubtaskDescText, false); err != nil {
		return err
	}
	return c.NewTask.validFields()
}

// validFields checks a new task's typed fields' shape; the router checks
// them against the configuration.
func (n CommandNewTask) validFields() error {
	switch {
	case n.Agent != "" && (len(n.Agent) > MaxAgentLength || !agentName.MatchString(n.Agent)):
		return fmt.Errorf("%w: agent must be 1 to %d characters of A-Z a-z 0-9 . _ -", ErrMalformed, MaxAgentLength)
	case n.Mode != "" && !slices.Contains(NewTaskModes, n.Mode):
		return fmt.Errorf("%w: mode %q: a new task takes one of %v", ErrMalformed, n.Mode, NewTaskModes)
	case n.Effort != "" && (len(n.Effort) > MaxEffortLength || !effortName.MatchString(n.Effort)):
		return fmt.Errorf("%w: effort must be 1 to %d characters of a-z 0-9 -", ErrMalformed, MaxEffortLength)
	case n.Priority != "" && !slices.Contains(TaskPriorities, n.Priority):
		return errBadPriority(n.Priority)
	case len(n.Relations)+len(n.RequestRelations) > MaxNewTaskRelations:
		return fmt.Errorf("%w: a new task takes at most %d relations", ErrMalformed, MaxNewTaskRelations)
	}
	if err := n.validRequestRelations(); err != nil {
		return err
	}
	if err := validOpsTarget(n.Mode, n.OpsTarget); err != nil {
		return err
	}
	if err := n.validAskFirst(); err != nil {
		return err
	}
	if err := n.validPlanNow(); err != nil {
		return err
	}
	if err := n.validAttachments(); err != nil {
		return err
	}
	if err := n.validOrigin(); err != nil {
		return err
	}
	for i, r := range n.Relations {
		switch {
		case r.Kind.ActionKind() == "":
			return fmt.Errorf("%w: unknown relation kind %q", ErrMalformed, r.Kind)
		case r.Other <= 0:
			return fmt.Errorf("%w: other_task must be a positive task id", ErrMalformed)
		case r.Remove:
			return fmt.Errorf("%w: a new task has no relation to remove", ErrMalformed)
		case slices.ContainsFunc(n.Relations[:i], func(o CommandRelation) bool { return o.Other == r.Other }):
			return fmt.Errorf("%w: task %d is related twice", ErrMalformed, r.Other)
		}
	}
	return n.validBranch()
}

// validAttachments checks a new task's uploads and copied attachments:
// at most MaxNewTaskAttachments of each, each a positive id, each once.
func (n CommandNewTask) validAttachments() error {
	if len(n.Attachments) > MaxNewTaskAttachments {
		return fmt.Errorf("%w: a new task takes at most %d attachments", ErrMalformed, MaxNewTaskAttachments)
	}
	for i, id := range n.Attachments {
		switch {
		case id <= 0:
			return fmt.Errorf("%w: an attachment must be a positive upload id", ErrMalformed)
		case slices.Contains(n.Attachments[:i], id):
			return fmt.Errorf("%w: upload %d is attached twice", ErrMalformed, id)
		}
	}
	return validCopies(n.CopyAttachments)
}

// validCopies checks the attachments a new task copies: at most
// MaxNewTaskAttachments, each a positive id, each once.
func validCopies(ids []int64) error {
	if len(ids) > MaxNewTaskAttachments {
		return fmt.Errorf("%w: a new task copies at most %d attachments", ErrMalformed, MaxNewTaskAttachments)
	}
	for i, id := range ids {
		switch {
		case id <= 0:
			return fmt.Errorf("%w: a copied attachment must be a positive attachment id", ErrMalformed)
		case slices.Contains(ids[:i], id):
			return fmt.Errorf("%w: attachment %d is copied twice", ErrMalformed, id)
		}
	}
	return nil
}

// validBranch checks a task branched from a message: the entry's id, and
// the one parent whose thread holds it.
func (n CommandNewTask) validBranch() error {
	parents := 0
	for _, r := range n.Relations {
		if r.Kind == RelationParent {
			parents++
		}
	}
	switch {
	case n.BranchedFrom < 0:
		return fmt.Errorf("%w: branched_from must be a positive transcript entry id", ErrMalformed)
	case n.BranchedFrom != 0 && parents != 1:
		return fmt.Errorf("%w: a task branched from a message has one parent, the message's task", ErrMalformed)
	}
	return nil
}

// validProjectName checks a create-task's or a move's project's shape;
// the router checks it names a configured project.
func validProjectName(project string) error {
	if project == "" || len(project) > MaxProjectNameLength || !projectName.MatchString(project) {
		return fmt.Errorf("%w: project must be 1 to %d characters of A-Z a-z 0-9 . _ -", ErrMalformed,
			MaxProjectNameLength)
	}
	return nil
}

// validMove checks a move: its key, task and project, its optional
// planning request (a command key), and none of the other commands'
// arguments.
func (c Command) validMove() error {
	switch {
	case !validKey(c.Key):
		return errBadKey()
	case c.Task <= 0:
		return fmt.Errorf("%w: task must be a positive task id", ErrMalformed)
	case c.NewTask != nil || c.Agent != "" || c.Relation != nil || c.Text != "" || c.Subtask != nil ||
		c.Flag != nil || c.FixSuggestions != nil || c.Message != 0 || c.Chain != 0 ||
		c.subtaskArgsSet():
		return fmt.Errorf("%w: move takes only its project", ErrMalformed)
	case c.PlanRequest != "" && !validKey(c.PlanRequest):
		return fmt.Errorf("%w: move's plan_request must be a planning request's key", ErrMalformed)
	}
	return validProjectName(c.Project)
}

// validTaskCommand refuses a task command carrying a create-task's
// project or new task (a move, which takes a project, is checked by
// validMove).
func (c Command) validTaskCommand() error {
	if c.Project != "" || c.NewTask != nil {
		return fmt.Errorf("%w: only create-task and move take a project, only create-task a new task", ErrMalformed)
	}
	return nil
}
