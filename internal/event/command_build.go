package event

import (
	"fmt"
	"regexp"
)

// CommandCancelBuild cancels an image build (the Builds page's cancel):
// its Build, a queued, waiting or running one. It names no task or
// project; the worker decides it against the build's fresh row.
const CommandCancelBuild CommandName = "cancel-build"

// MaxBuildIDLength bounds a cancel-build's build id: a build request id
// (buildrequest.MaxIDLength, which a test keeps equal).
const MaxBuildIDLength = 30

// buildID is what a cancel-build's build id may hold, as a build request
// id (buildrequest.IDRule): lowercase letters, digits and hyphens,
// starting and ending with a letter or digit.
var buildID = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// globalCommand reports a command on no task or project: a chat, a
// cancel-build.
func (c Command) globalCommand() bool {
	return c.Name == CommandChat || c.Name == CommandCancelBuild
}

// validCancelBuild checks a cancel-build: its key and build id, and none
// of another command's arguments.
func (c Command) validCancelBuild() error {
	switch {
	case !validKey(c.Key):
		return errBadKey()
	case c.Task != 0 || c.Project != "":
		return fmt.Errorf("%w: cancel-build names no task or project", ErrMalformed)
	case c.Agent != "" || c.Text != "" || c.NewTask != nil || c.Relation != nil || c.Subtask != nil ||
		c.Flag != nil || c.FixSuggestions != nil || c.Resources != nil || c.Comment != 0 || c.Message != 0 ||
		c.Chain != 0 || c.Subtasks != nil || len(c.WaitFor) != 0 || len(c.Proposals) != 0 || c.Wake != 0:
		return fmt.Errorf("%w: cancel-build takes only its build", ErrMalformed)
	case len(c.Build) > MaxBuildIDLength || !buildID.MatchString(c.Build):
		return fmt.Errorf("%w: build must be 1 to %d of a-z 0-9 -, starting and ending with a letter or digit",
			ErrMalformed, MaxBuildIDLength)
	}
	return nil
}
