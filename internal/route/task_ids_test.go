package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// gordonTask is task 5's Gordon id in the tests whose runs are keyed by
// it.
const gordonTask = 900

// keyedByGordonID is led with task 5's runs keyed by gordonTask.
func keyedByGordonID(led replay.Ledger) replay.Ledger {
	led.GordonIDs = []replay.GordonID{{TaskID: 5, GordonID: gordonTask}}
	return led
}

// legacyKeyed is led with task 5's runs led by legacyGordonTask, their
// branch kept kelos/vikunja-5.
func legacyKeyed(led replay.Ledger) replay.Ledger {
	led.GordonIDs = []replay.GordonID{{TaskID: 5, GordonID: legacyGordonTask, VikunjaBranch: true}}
	return led
}

// onlyRun is the single run of fd, failing the test otherwise.
func onlyRun(t *testing.T, fd route.FamilyDecision) route.Run {
	t.Helper()
	if len(fd.Runs) != 1 {
		t.Fatalf("%s %s %s: runs %+v, want one", fd.Family, fd.Outcome, fd.Reason, fd.Runs)
	}
	return fd.Runs[0]
}

// TestTaskRunsKeyedByGordonID: each family that starts a run of a task
// names it grdn-<Gordon id> and branches it kelos/task-<Gordon id> once
// the ledger keys the task's runs by its Gordon id, while its notices and
// writes still target the Vikunja task.
func TestTaskRunsKeyedByGordonID(t *testing.T) {
	t.Run("start command", func(t *testing.T) {
		_, fd := decideCmd(t, router(), event.Command{Name: event.CommandStart},
			route.State{Task: inBucket("To-Do", nil, "claude-opus")}, keyedByGordonID(replay.Ledger{}))
		rn := onlyRun(t, fd)
		if rn.Name != "grdn-900-sillage-impl-opus" || rn.Branch != "kelos/task-900" ||
			rn.Identity.TaskID != 5 || rn.Identity.GordonTaskID != gordonTask {
			t.Fatalf("run %s on %s, identity %+v", rn.Name, rn.Branch, rn.Identity)
		}
		want := []string{"submit-task:kelos/kelos-agents/grdn-900-sillage-impl-opus",
			"post-notice:vikunja/task/5:start:grdn-900-sillage-impl-opus"}
		if got := keys(fd.Actions); !slices.Equal(got, want) {
			t.Errorf("actions %v, want %v", got, want)
		}
	})
	t.Run("follow-up", func(t *testing.T) {
		d := implicitRouter().Decide(comment(t, task(5, 136, nil, "claude-opus"), 9, implicitText, "eric"),
			route.State{Task: fresh(5, 136, nil, "claude-opus")}, keyedByGordonID(rowStatus(route.StatusRunning)))
		rn := onlyRun(t, family(t, d))
		if rn.Name != "grdn-900-sillage-followup-cmt9" || rn.Branch != "kelos/task-900" {
			t.Fatalf("run %s on %s", rn.Name, rn.Branch)
		}
	})
	t.Run("answer", func(t *testing.T) {
		d := implicitRouter().Decide(comment(t, task(5, 136, nil, "claude-opus"), 9, implicitText, "eric"),
			route.State{Task: fresh(5, 136, nil, "claude-opus")}, keyedByGordonID(replay.Ledger{}))
		rn := onlyRun(t, family(t, d))
		if rn.Name != "grdn-900-sillage-followup-cmt9" || rn.Branch != "" || rn.Identity.TaskBranch() != "kelos/task-900" {
			t.Fatalf("run %s on %q, task branch %q", rn.Name, rn.Branch, rn.Identity.TaskBranch())
		}
	})
	t.Run("wake", func(t *testing.T) {
		wake := event.Command{Key: "gordon-wake-3", Name: event.CommandWake, Wake: 3}
		d := router().DecideAuthenticated(gordonCmd(t, wake), wakeState(inBucket("Doing", nil, "claude-opus")),
			keyedByGordonID(rowStatus(route.StatusRunning)))
		rn := onlyRun(t, d.Families[0])
		if rn.Name != "grdn-900-sillage-wake-w3" || rn.Branch != "kelos/task-900" {
			t.Fatalf("run %s on %s", rn.Name, rn.Branch)
		}
	})
	t.Run("post-merge step", func(t *testing.T) {
		st := route.State{Task: fresh(5, 136, nil), Steps: bound(succeeded("s1")), Synced: ptr(true)}
		fd, _ := stepsFamily(t, stepsRouter(), st, keyedByGordonID(replay.Ledger{}))
		rn := onlyRun(t, fd)
		if rn.Name != "grdn-900-sillage-step2-01234567" || rn.Identity.GordonTaskID != gordonTask {
			t.Fatalf("run %s, identity %+v", rn.Name, rn.Identity)
		}
	})
}

// taskBranchPR is openPR on task 5's kelos/task-<Gordon id> branch.
func taskBranchPR() *event.PullRequest {
	pr := openPR()
	pr.HeadRef = run.GordonRef(gordonTask).Branch()
	return pr
}

// TestTaskLinkOnAGordonBranch: a pull request on a kelos/task-<id>
// branch is linked to the task whose Gordon id it names: its reads ask
// for that task by the branch, its pr-open acts on the fresh task only
// once the reader matched it, and a task read for another Gordon id (or
// without one) is retried.
func TestTaskLinkOnAGordonBranch(t *testing.T) {
	r := router()
	head := run.GordonRef(gordonTask).Branch()
	ev, err := event.Parse(prEvent(t, prOpts{action: "closed", author: "sperano", head: head}))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Reads(ev); got.Task != 0 || got.Branch != run.GordonRef(gordonTask) || !got.Steps || !got.PullRequest {
		t.Errorf("closed reads %+v, want the branch's task and its steps", got)
	}
	opened := prEvent(t, prOpts{action: "opened", author: "sperano", head: head})
	linked := route.State{PullRequest: taskBranchPR(), PRTask: &route.PRTask{Ref: run.GordonRef(gordonTask), ID: 5, GordonID: gordonTask}}
	for _, c := range []struct {
		name    string
		task    *event.Task
		outcome route.Outcome
	}{
		{"matched", &event.Task{ID: 5, GordonID: gordonTask, Buckets: []string{"Doing"}}, route.Act},
		{"another Gordon id", &event.Task{ID: 5, GordonID: gordonTask + 1}, route.Retry},
		{"no Gordon id read", &event.Task{ID: gordonTask}, route.Retry},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := linked
			st.Task = c.task
			d := r.Decide(opened, st, replay.Ledger{})
			if len(d.Families) != 2 {
				t.Fatalf("families %+v", d.Families)
			}
			fd := d.Families[1]
			if fd.Family != run.PROpen || fd.Outcome != c.outcome {
				t.Fatalf("%s %s %s, want pr-open %s", fd.Family, fd.Outcome, fd.Reason, c.outcome)
			}
			if c.outcome == route.Act && !slices.Contains(keys(fd.Actions), "post-notice:vikunja/task/5:pr-open:sperano/vigie#4") {
				t.Errorf("actions %v, want the Vikunja task told", keys(fd.Actions))
			}
		})
	}
}

// TestPRRunsOnAGordonBranch: a run on a kelos/task-<id> pull request
// leads with grdn-<id>, and its linked task counts only when read for
// that branch: one read for the same Vikunja id under its legacy branch
// is retried.
func TestPRRunsOnAGordonBranch(t *testing.T) {
	r := router()
	d := r.Decide(prEvent(t, prOpts{action: "opened", author: "sperano", head: run.GordonRef(gordonTask).Branch()}),
		route.State{PullRequest: taskBranchPR(), PRTask: &route.PRTask{Ref: run.GordonRef(gordonTask), ID: 5, GordonID: gordonTask},
			Task: &event.Task{ID: 5, GordonID: gordonTask}}, replay.Ledger{})
	review := d.Families[0]
	if review.Family != run.PRReview || len(review.Runs) == 0 || review.Runs[0].Name != "grdn-900-vigie-challenger-4-abc12345" {
		t.Fatalf("review %s %s %+v", review.Family, review.Outcome, review.Runs)
	}
	stale := r.Decide(prEvent(t, prOpts{action: "opened", author: "sperano", head: run.GordonRef(gordonTask).Branch()}),
		route.State{PullRequest: taskBranchPR(), PRTask: &route.PRTask{Ref: run.VikunjaRef(5), ID: 5},
			Task: &event.Task{ID: 5, GordonID: gordonTask}}, replay.Ledger{})
	expectFamily(t, stale.Families[0], run.PRReview, route.Retry, route.ReasonStateUnavailable)
}

// TestReadinessOnAGordonBranch: a readiness candidate on a kelos/task-<id>
// branch is decided only on the task read for that Gordon id.
func TestReadinessOnAGordonBranch(t *testing.T) {
	rd := readyState()
	rd.PullRequest.HeadRef = run.GordonRef(gordonTask).Branch()
	rd.Task.GordonID = gordonTask
	expectFamily(t, decideReady(t, rd, replay.Ledger{}), run.PRReadiness, route.Act, route.ReasonReady)
	rd.Task.GordonID = gordonTask + 1
	fd := decideReady(t, rd, replay.Ledger{})
	expectFamily(t, fd, run.PRReadiness, route.Retry, route.ReasonStateUnavailable)
}

// TestReadinessStatusOnAGordonBranch: on a kelos/task-<id> branch, a ready
// head moves the task to ready to merge and a draft sends it back to
// review, only when the task read carries that Gordon id.
func TestReadinessStatusOnAGordonBranch(t *testing.T) {
	cases := []struct {
		name     string
		draft    bool
		gordonID int64
		reason   string
		want     *route.StatusChange
	}{
		{"ready head", false, gordonTask, route.ReasonReady, toReady},
		{"ready head, other Gordon id", false, gordonTask + 1, route.ReasonStateUnavailable, nil},
		{"draft", true, gordonTask, route.ReasonDraft, toReview},
		{"draft, other Gordon id", true, gordonTask + 1, route.ReasonDraft, nil},
	}
	for _, c := range cases {
		rd := readyState()
		rd.PullRequest.HeadRef = run.GordonRef(gordonTask).Branch()
		rd.PullRequest.Draft = c.draft
		rd.Task.GordonID = c.gordonID
		reason, got := decideReadyStatus(t, router(), rd)
		if reason != c.reason {
			t.Errorf("%s: reason %q, want %q", c.name, reason, c.reason)
		}
		expectStatus(t, c.name, got, c.want)
	}
}
