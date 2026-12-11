package dispatch_test

import "github.com/sperano/gordon/internal/run"

// taskGordonID is the Gordon id of the sample task in the samples whose
// runs push its kelos/task-<id> branch; legacyGordonID its Gordon id in
// every other sample, whose runs, named by it too, keep its
// kelos/vikunja-<id> branch.
const (
	taskGordonID   = 128738
	legacyGordonID = 2051
)

// legacyKey is how the sample task's runs are keyed by default: a task
// whose runs pushed kelos/vikunja-<id> before.
var legacyKey = run.TaskKey{GordonID: legacyGordonID, VikunjaBranch: true}

// byGordonID is s with its task's runs branched by taskGordonID.
func byGordonID(s sample) sample {
	s.key = run.TaskKey{GordonID: taskGordonID}
	return s
}

// onTaskBranch is s on a pull request whose head is the kelos/task-<id>
// branch of the sample task, read as linked to it.
func onTaskBranch(s sample) sample {
	pr := *s.state.PullRequest
	pr.HeadRef = run.GordonRef(taskGordonID).Branch()
	s.state.PullRequest = &pr
	if s.state.PRTask != nil {
		linked := *s.state.PRTask
		linked.Ref, linked.GordonID = run.GordonRef(taskGordonID), taskGordonID
		s.state.PRTask = &linked
	}
	return s
}
