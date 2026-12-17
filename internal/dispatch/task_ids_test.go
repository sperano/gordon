package dispatch_test

import "github.com/sperano/gordon/internal/run"

// sampleGordonID is the Gordon id of the sample task, which names its
// runs and its kelos/task-<id> branch; otherGordonID the one byGordonID
// and onTaskBranch give it instead, so a test tells the run's Gordon id
// from a constant.
const (
	sampleGordonID = 2051
	otherGordonID  = 128738
)

// byGordonID is s with its task's row's Gordon id otherGordonID.
func byGordonID(s sample) sample {
	s.gordonID = otherGordonID
	return s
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
