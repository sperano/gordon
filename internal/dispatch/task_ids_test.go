package dispatch_test

import "github.com/sperano/gordon/internal/run"

// taskGordonID is the Gordon id of the sample task in the samples whose
// runs are keyed by it.
const taskGordonID = 128738

// byGordonID is s with its task's runs keyed by taskGordonID.
func byGordonID(s sample) sample {
	s.gordonID = taskGordonID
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
		linked.Ref = run.GordonRef(taskGordonID)
		s.state.PRTask = &linked
	}
	return s
}
