package dispatch_test

import (
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/run"
)

// sampleGordonID is the Gordon id of the sample task (its id), which
// names its runs and its kelos/task-<id> branch; otherGordonID the one
// withOtherID and onTaskBranch give it instead, so a test tells the run's
// Gordon id from a constant.
const (
	sampleGordonID = 2051
	otherGordonID  = 128738
)

// withOtherID is t with the Gordon id otherGordonID.
func withOtherID(t event.Task) event.Task {
	t.ID = otherGordonID
	return t
}

// onTaskBranch is s on a pull request whose head is the kelos/task-<id>
// branch of otherGordonID, read as linked to it.
func onTaskBranch(s sample) sample {
	pr := *s.state.PullRequest
	pr.HeadRef = run.GordonRef(otherGordonID).Branch()
	s.state.PullRequest = &pr
	if s.state.PRTask != nil {
		linked := *s.state.PRTask
		linked.Ref = run.GordonRef(otherGordonID)
		s.state.PRTask = &linked
	}
	return s
}
