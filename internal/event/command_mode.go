package event

import (
	"fmt"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/profile"
)

// CommandSetMode sets the task's mode: ops with an ops target (its Mode
// and OpsTarget), or back to do. Only the owner's web command sends it
// (WebOnlyCommands): never an agent's, an ask's, the /v2/ API's or
// Gordon's own.
const CommandSetMode CommandName = "set-mode"

// The modes a set-mode gives a task.
const (
	SetModeDo  = NewTaskDo
	SetModeOps = NewTaskOps
)

// SetModes are the modes a set-mode gives a task.
var SetModes = []string{SetModeDo, SetModeOps}

// WebOnlyCommands are the task commands only the web app sends: the
// /v2/ API refuses them, and Parse refuses them on any row but the web
// app's (WebCommandHeader).
var WebOnlyCommands = []CommandName{CommandSetMode}

// IsWebKey reports a key the web app's commands take (WebKeyPrefix):
// no other client may use it (the /v2/ API refuses it, an agent's and
// Gordon's own keys have their own prefixes).
func IsWebKey(key string) bool { return strings.HasPrefix(key, WebKeyPrefix) }

// validOpsTarget checks a mode and its ops target: ops takes one of
// profile.OpsTargets, any other mode none.
func validOpsTarget(mode, target string) error {
	switch {
	case mode == NewTaskOps && !slices.Contains(profile.OpsTargets, profile.OpsTarget(target)):
		return fmt.Errorf("%w: mode ops needs an ops_target, one of %v", ErrMalformed, profile.OpsTargets)
	case mode != NewTaskOps && target != "":
		return fmt.Errorf("%w: only mode ops takes an ops_target", ErrMalformed)
	}
	return nil
}

// validSetMode checks a set-mode: one of SetModes, its target, and no
// other argument.
func (c Command) validSetMode() error {
	switch {
	case !slices.Contains(SetModes, c.Mode):
		return fmt.Errorf("%w: set-mode takes a mode, one of %v", ErrMalformed, SetModes)
	case c.Agent != "" || c.Relation != nil || c.Text != "" || c.Subtask != nil || c.Flag != nil ||
		c.FixSuggestions != nil || c.Comment != 0 || c.Message != 0 || c.Chain != 0 || c.subtaskArgsSet() ||
		c.Resources != nil || c.Project != "":
		return fmt.Errorf("%w: set-mode takes only its mode and ops_target", ErrMalformed)
	}
	return validOpsTarget(c.Mode, c.OpsTarget)
}

// checkWebOnly refuses a web-only command, and a create-task giving its
// task the ops mode, on any row but the web app's own: the web command
// header, under a web key, neither synthetic nor an agent's.
func checkWebOnly(c Command, web bool) error {
	switch {
	case slices.Contains(WebOnlyCommands, c.Name) && !web:
		return fmt.Errorf("%w: only the owner's web command sends %s", ErrMalformed, c.Name)
	case c.Name == CommandCreateTask && c.NewTask != nil && c.NewTask.Mode == NewTaskOps && !web:
		return fmt.Errorf("%w: only the owner's web command creates an ops task", ErrMalformed)
	}
	return nil
}
