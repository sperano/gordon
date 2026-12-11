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
		"vikunja branch": {taskUpdated(vikunjaTask(gordonID), "claude-opus"), legacyGordonID},
		"gordon branch":  {byGordonID(taskUpdated(vikunjaTask(gordonID), "claude-opus")), taskGordonID},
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
		"vikunja branch": {prOpened(), legacyGordonID},
		"gordon branch":  {onTaskBranch(prOpened()), taskGordonID},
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
