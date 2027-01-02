package lifecycle

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/outcome"
)

// TestTargetParsesTaskProviderTargets: task/<id>, task/project/<id> and
// task/comment/<id> name their kind and id.
func TestTargetParsesTaskProviderTargets(t *testing.T) {
	cases := map[action.Target]struct {
		kind string
		id   int64
	}{
		action.Task(5):                  {targetTask, 5},
		action.TaskProject(3):           {targetProject, 3},
		action.Target("task/comment/9"): {targetComment, 9},
		action.Target("task/7"):         {targetTask, 7},
	}
	for tg, want := range cases {
		kind, id, err := target(action.Action{Kind: action.PostNotice, Target: tg})
		if err != nil || kind != want.kind || id != want.id {
			t.Errorf("%s: %q %d %v, want %q %d", tg, kind, id, err, want.kind, want.id)
		}
	}
}

// TestTargetRefusesOtherTargets: the old vikunja/ form, another kind,
// a missing, malformed or non-positive id, and another provider's target
// are refused for good with ErrNotTask.
func TestTargetRefusesOtherTargets(t *testing.T) {
	for _, tg := range []action.Target{"vikunja/task/5", "vikunja/project/3", "task/label/5", "task/",
		"task/x", "task/0", "task/-1", "task/project/", "task/project/x", "task/project/5/6", "task/5/6",
		action.PullRequest("sperano/gordon", 4)} {
		_, _, err := target(action.Action{Kind: action.PostNotice, Target: tg})
		want := "permanent: " + ErrNotTask.Error() + ": " + string(tg)
		if !outcome.IsPermanent(err) || !errors.Is(err, ErrNotTask) || err.Error() != want {
			t.Errorf("%s: %v, want %q", tg, err, want)
		}
	}
}

// TestTaskTargetNeedsATask: a project target is no task's.
func TestTaskTargetNeedsATask(t *testing.T) {
	_, err := taskTarget(action.New(action.MarkDone, action.TaskProject(3), ""))
	if !outcome.IsPermanent(err) || err.Error() != "permanent: mark-done needs a task target: task/project/3" {
		t.Fatalf("taskTarget = %v", err)
	}
}
