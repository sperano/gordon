package dispatch_test

import (
	"testing"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// sampleRowEffort is the effort the effort goldens' task row names: one
// claude-code takes, other than claude-opus's own.
const sampleRowEffort = "max"

// TestRowEffortMatchesGoldens: a task row's effort is the run's effort
// (its profile, the Task's effort and AGENT_EFFORT), the rest of the Task
// the golden's of no effort; a linked task's does the same for a run on
// its pull request.
func TestRowEffortMatchesGoldens(t *testing.T) {
	cfg := fixture(t)
	implement := taskUpdated(blockedTask(gordonID), "claude-opus")
	implement.state.Task.Effort = sampleRowEffort
	linked := *linkedTask()
	linked.Effort = sampleRowEffort
	pr := prComment()
	pr.state.PRTask = &linked
	cases := []struct {
		golden string
		sample sample
		family run.Family
		mode   profile.Mode
	}{
		{"implement-row-effort", implement, run.TaskImplement, profile.ModeImplement},
		{"pr-followup-row-effort", pr, run.PRFollowUp, profile.ModeFollowUp},
	}
	for _, tc := range cases {
		t.Run(tc.golden, func(t *testing.T) { matchBuiltGolden(t, cfg, tc.golden, tc.sample, tc.family, tc.mode) })
	}
}
