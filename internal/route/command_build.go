package route

import (
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/run"
)

// Cancel-build reasons.
const (
	// ReasonBuildNotFound refuses a cancel-build of an id no build has
	// (nor merged).
	ReasonBuildNotFound = "build-not-found"
	// ReasonBuildFinished refuses a cancel-build of a finished build:
	// nothing is left to cancel.
	ReasonBuildFinished = "build-finished"
)

// BuildRef is the fresh image build a cancel-build names: the row with
// its id, else the row that merged it (Reads.Build).
type BuildRef struct {
	ID          string `json:"id"`
	Image       string `json:"image"`
	Environment string `json:"environment"`
	State       string `json:"state"`
	// Finished is whether State is a final one.
	Finished bool `json:"finished"`
}

// cancelBuild routes the owner's cancel-build: refused while image
// builds are off, of an unknown build or of a finished one; otherwise the
// action cancelling the build's row (the merging one, for a merged id)
// on its queue's target, as the owner. A build unread is retried.
func (r Router) cancelBuild(ev event.Event, st State) Decision {
	fd := r.family(run.TaskCommand, "")
	switch b := st.Build; {
	case r.Builds == nil:
		refuse(&fd, ReasonImageBuildsOff)
	case !st.BuildRead:
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
	case b == nil:
		refuse(&fd, ReasonBuildNotFound)
	case b.Finished:
		refuse(&fd, ReasonBuildFinished)
	default:
		fd.Outcome = Act
		fd.Actions = []action.Action{action.CancelBuild(b.Image, b.Environment, b.ID,
			r.Config.Policy.VikunjaOwner, ev.Command.Key)}
	}
	return Decision{Families: []FamilyDecision{fd}}
}
