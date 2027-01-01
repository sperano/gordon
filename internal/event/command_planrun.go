package event

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// CommandPlanRun is Gordon's own hand-off of a planning request to a run
// of its own (run.TaskPlan): the ask lane found the project Session busy
// and the project runs its plans in their own Kelos Task. It carries the
// request (PlanRequest) and the owner's plan-now text (Text). Only a
// synthetic command (Gordon's own) carries it.
const CommandPlanRun CommandName = "plan-run"

// PlanRunKeyPrefix starts a plan-run's idempotency key: a digest of its
// request follows, so one request is handed off once.
const PlanRunKeyPrefix = SyntheticKeyPrefix + "plan-run-"

// planRunKeyDigestBytes is how much of the request's SHA-256 a
// plan-run's key carries: 128 bits, hex-encoded.
const planRunKeyDigestBytes = 16

// PlanRunCommand is the plan-run Gordon queues on task for its planning
// request request, with the owner's plan-now text.
func PlanRunCommand(task int64, request, text string) Command {
	sum := sha256.Sum256([]byte(request))
	return Command{Key: PlanRunKeyPrefix + hex.EncodeToString(sum[:planRunKeyDigestBytes]), Task: task,
		Name: CommandPlanRun, PlanRequest: request, Text: text}
}

// errPlanRequestArg refuses a planning request on a command that takes
// none: only a plan-run and a planning Session's move carry one.
func errPlanRequestArg() error {
	return fmt.Errorf("%w: only plan-run and move take a plan request", ErrMalformed)
}

// validPlanRun checks a plan-run, reporting false for any other command
// (refused when it carries a planning request, but a move): its key and task, its
// request (a command key), its optional text (an ask's bounds), and no
// other argument.
func (c Command) validPlanRun() (bool, error) {
	if c.Name != CommandPlanRun {
		if c.PlanRequest != "" && c.Name != CommandMove {
			return true, errPlanRequestArg()
		}
		return false, nil
	}
	switch {
	case !validKey(c.Key):
		return true, errBadKey()
	case c.Task <= 0:
		return true, fmt.Errorf("%w: task must be a positive task id", ErrMalformed)
	case !validKey(c.PlanRequest):
		return true, fmt.Errorf("%w: plan-run's plan_request must be a planning request's key", ErrMalformed)
	case c.Agent != "" || c.Relation != nil || c.Subtask != nil || c.Flag != nil || c.FixSuggestions != nil ||
		c.Message != 0 || c.Chain != 0 || c.subtaskArgsSet() || c.Start || c.Resources != nil ||
		c.Account != nil || c.Mode != "" || c.OpsTarget != "" || c.Revision != 0 || c.Project != "" ||
		c.NewTask != nil || c.Build != "" || c.Edit != nil || c.Author != "":
		return true, fmt.Errorf("%w: plan-run takes only its plan request and optional text", ErrMalformed)
	case c.Text != "":
		return true, checkText("text", c.Text, MaxAskText, true)
	}
	return true, nil
}
