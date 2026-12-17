package dispatch_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// gordonTaskConfig is the fixture with each named family's prompt
// ending in its run's gordon_task.
func gordonTaskConfig(t *testing.T, families ...run.Family) dispatch.Config {
	t.Helper()
	cfg := fixture(t)
	for _, family := range families {
		f := cfg.Families[family]
		f.Prompt += "\ngordon_task={{.gordon_task}}"
		cfg.Families[family] = f
	}
	return cfg
}

func TestTaskRunsGetTheirGordonTaskID(t *testing.T) {
	b := dispatch.Builder{Routing: profile.Defaults(), Config: gordonTaskConfig(t, run.TaskImplement)}
	for name, tc := range map[string]struct {
		s    sample
		want int64
	}{
		"sample row":  {taskUpdated(blockedTask(gordonID), "claude-opus"), sampleGordonID},
		"another row": {byGordonID(taskUpdated(blockedTask(gordonID), "claude-opus")), otherGordonID},
	} {
		rn, _ := preparedBy(t, b, tc.s, run.TaskImplement)
		if want := "\ngordon_task=" + strconv.Itoa(int(tc.want)); !strings.HasSuffix(rn.Task.Spec.Prompt, want) {
			t.Fatalf("%s: prompt %q, want suffix %q", name, rn.Task.Spec.Prompt, want)
		}
	}
}

func TestPRRunsGetTheirHeadTasksGordonID(t *testing.T) {
	b := dispatch.Builder{Routing: profile.Defaults(), Config: gordonTaskConfig(t, run.PRReview)}
	for name, tc := range map[string]struct {
		s    sample
		want int64
	}{
		"sample head":  {prOpened(), sampleGordonID},
		"another head": {onTaskBranch(prOpened()), otherGordonID},
	} {
		fd := decided(t, b, tc.s, run.PRReview)
		if len(fd.Runs) == 0 {
			t.Fatalf("%s: %s %s", name, fd.Outcome, fd.Reason)
		}
		for _, rn := range fd.Runs {
			if want := "\ngordon_task=" + strconv.Itoa(int(tc.want)); !strings.HasSuffix(rn.Task.Spec.Prompt, want) {
				t.Fatalf("%s: prompt %q, want suffix %q", name, rn.Task.Spec.Prompt, want)
			}
		}
	}
}

// A pull request whose head names no task (opened by hand) has no
// Gordon task.
func TestGordonTaskIsUnsetForRunsOfNoTask(t *testing.T) {
	b := dispatch.Builder{Routing: profile.Defaults(), Config: gordonTaskConfig(t, run.PRReview)}
	s := prOpened()
	pr := *s.state.PullRequest
	pr.HeadRef = "feature/by-hand"
	s.state.PullRequest, s.state.PRTask = &pr, &route.PRTask{}
	fd := decided(t, b, s, run.PRReview)
	if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeTemplate {
		t.Fatalf("%s %s", fd.Outcome, fd.Reason)
	}
}

// TestRunsOfAnotherRowAreNamedAndBranchedByIt: a task row whose Gordon id
// is not its ledger key names its runs grdn-<Gordon id> and its branch
// kelos/task-<Gordon id>, and so does a pull request on that branch.
func TestRunsOfAnotherRowAreNamedAndBranchedByIt(t *testing.T) {
	b := dispatch.Builder{Routing: profile.Defaults(), Config: fixture(t)}
	other := run.GordonRef(otherGordonID).Branch()
	for _, c := range []struct {
		name, run, branch, taskBranch string
		s                             sample
		family                        run.Family
	}{
		{"implement", "grdn-128738-gordon-impl-opus", other, other,
			byGordonID(taskUpdated(blockedTask(gordonID), "claude-opus")), run.TaskImplement},
		{"follow-up", "grdn-128738-gordon-followup-msg42", other, other,
			byGordonID(messageSent(blockedTask(gordonID, "pr open"))), run.TaskFollowUp},
		{"implement started by a do", "grdn-128738-gordon-impl-opus", other, other,
			byGordonID(messageSent(blockedTask(gordonID))), run.TaskCommand},
		{"pr follow-up", "grdn-128738-gordon-followup-7-cmt555", other, "",
			onTaskBranch(prComment()), run.PRFollowUp},
	} {
		rn, _ := preparedBy(t, b, c.s, c.family)
		if rn.Name != c.run || rn.Task.Metadata.Name != c.run || rn.Task.Spec.Branch != c.branch ||
			rn.Identity.TaskBranch() != c.taskBranch {
			t.Errorf("%s: %s (Task %s) on %q, task branch %q; want %s on %q, task branch %q", c.name, rn.Name,
				rn.Task.Metadata.Name, rn.Task.Spec.Branch, rn.Identity.TaskBranch(), c.run, c.branch, c.taskBranch)
		}
	}
}
