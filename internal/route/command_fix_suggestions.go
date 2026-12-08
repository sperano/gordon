package route

import (
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
)

// cmdSetFixSuggestions sets the task's fix-suggestions flag, the owner's
// preference, in Gordon's store: a set-fix-suggestions action whose key
// ends with the command's, so every command is its own write (turning
// the flag off, on and off again writes three times) and a redelivered
// one writes once.
func cmdSetFixSuggestions(fd *FamilyDecision, c event.Command, t event.Task) {
	value := action.FlagOff
	if *c.FixSuggestions {
		value = action.FlagOn
	}
	a := action.New(action.SetFixSuggestions, action.VikunjaTask(t.ID), value)
	a.Key += ":" + c.Key
	fd.Outcome, fd.Actions = Act, []action.Action{a}
}
