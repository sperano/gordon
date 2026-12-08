package event

import (
	"fmt"
	"regexp"
)

// CommandProject is the kind of a command on a project rather than on
// one of its tasks: a create-task, whose task does not exist yet.
const CommandProject Kind = "command/project"

// CommandCreateTask creates a task in a configured project (the web
// app's createTask): its NewTask, in its Project.
const CommandCreateTask CommandName = "create-task"

// MaxProjectNameLength bounds a create-task's project name.
const MaxProjectNameLength = 64

// projectName is what a create-task's project may hold: A-Z a-z 0-9 . _ -,
// no space or slash, so it reads unambiguously in the delivery key. The
// router still checks it names a configured project.
var projectName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// Kind is the inbox kind of c: CommandProject for a create-task,
// CommandTask for every other command.
func (c Command) Kind() Kind {
	if c.Name == CommandCreateTask {
		return CommandProject
	}
	return CommandTask
}

// projectDeliveryKey names a create-task: the same key in the same
// project is one command, however often it is sent.
func (c Command) projectDeliveryKey() string {
	return fmt.Sprintf("command/project/%s/%s", c.Project, c.Key)
}

// validCreateTask checks a create-task: its key, project and new task,
// and none of a task command's arguments.
func (c Command) validCreateTask() error {
	switch {
	case !validKey(c.Key):
		return errBadKey()
	case c.Task != 0:
		return fmt.Errorf("%w: create-task names a project, not a task", ErrMalformed)
	case c.Project == "" || len(c.Project) > MaxProjectNameLength || !projectName.MatchString(c.Project):
		return fmt.Errorf("%w: project must be 1 to %d characters of A-Z a-z 0-9 . _ -", ErrMalformed,
			MaxProjectNameLength)
	case c.NewTask == nil:
		return fmt.Errorf("%w: create-task needs a new task", ErrMalformed)
	case c.Agent != "" || c.Relation != nil || c.Text != "" || c.Subtask != nil || c.Flag != nil ||
		c.Comment != 0 || c.Chain != 0:
		return fmt.Errorf("%w: create-task takes only its project and its new task", ErrMalformed)
	}
	if err := checkText("title", c.NewTask.Title, MaxSubtaskTitle, true); err != nil {
		return err
	}
	return checkText("description", c.NewTask.Description, MaxSubtaskDescText, false)
}

// validTaskCommand refuses a task command carrying a create-task's
// project or new task.
func (c Command) validTaskCommand() error {
	if c.Project != "" || c.NewTask != nil {
		return fmt.Errorf("%w: only create-task takes a project and a new task", ErrMalformed)
	}
	return nil
}
