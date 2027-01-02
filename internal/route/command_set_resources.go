package route

import (
	"encoding/json"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

// Set-resources refusal reasons.
const (
	// ReasonUnknownCores rejects a set-resources naming a cores choice
	// the dispatch configuration does not list.
	ReasonUnknownCores = "unknown-cores-choice"
	// ReasonUnknownMemory rejects a set-resources naming a memory choice
	// the dispatch configuration does not list.
	ReasonUnknownMemory = "unknown-memory-choice"
)

// ResourceChoices are the names of the trusted dispatch configuration's
// cores and memory choices (its core_choices and memory_choices keys): what
// a set-resources may name. Empty in a worker without Kelos, where only
// "none" may be set.
type ResourceChoices struct {
	Cores  []string
	Memory []string
	// DefaultCores and DefaultMemory are the dispatch configuration's
	// default_cores and default_memory ("" for none): the last default a
	// run of a task without a choice falls back on, which a plan's
	// approval resolves as a run would.
	DefaultCores  string
	DefaultMemory string
}

// cmdSetResources sets the task row's cores and memory choices, which
// its next runs take before the configured defaults ("" takes the
// default): a
// set-resources action whose key ends with the command's, so every
// command is its own write and a redelivered one writes once; its Detail
// is the choices (event.CommandResources, JSON). A name the
// configuration does not list is rejected; a done task is refused (an
// archived one before, runCommand). A live run keeps the resources it
// started with: the change applies from the next run, so it is not
// refused. A command naming the row's current choices still acts: an
// earlier set-resources may still be queued, and the owner's last
// command wins.
func (r Router) cmdSetResources(fd *FamilyDecision, c event.Command, t event.Task) {
	res := *c.Resources
	switch {
	case res.Cores != "" && !slices.Contains(r.Choices.Cores, res.Cores):
		fd.Outcome, fd.Reason = Reject, ReasonUnknownCores
	case res.Memory != "" && !slices.Contains(r.Choices.Memory, res.Memory):
		fd.Outcome, fd.Reason = Reject, ReasonUnknownMemory
	case t.Done:
		refuse(fd, ReasonTaskDone)
	default:
		a := action.New(action.SetResources, action.Task(t.ID), "")
		a.Key += ":" + c.Key
		detail, _ := json.Marshal(res) // two strings: never fails
		a.Detail = string(detail)
		fd.Outcome, fd.Actions = Act, []action.Action{a}
	}
}

// ChoiceDefault is how a thread message names no choice of a
// set-resources or a set-account: the task's runs take the configured
// default.
const ChoiceDefault = "default"
