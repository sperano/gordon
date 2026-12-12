package lifecycle

import (
	"context"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

type queued struct {
	inbox   int64
	family  run.Family
	actions []string
}

func (q *queued) QueueRunActions(_ context.Context, inboxID int64, family run.Family, _ string, actions []action.Action) error {
	q.inbox, q.family = inboxID, family
	for _, a := range actions {
		q.actions = append(q.actions, a.Key+"|"+a.Detail)
	}
	return nil
}

func TestFailures(t *testing.T) {
	failed := store.ObservedRun{Name: "vikunja-gordon-claude-opus-5", InboxID: 3, Family: run.TaskImplement,
		Project: "gordon", TaskID: 5}
	discuss := failed
	discuss.Name, discuss.Family = "vikunja-discuss-gordon-claude-opus-5", run.TaskDiscuss
	// A review run keeps its task id: only the family guard skips it.
	review := failed
	review.Family = run.PRReview
	untasked := failed
	untasked.TaskID = 0
	cases := []struct {
		name  string
		r     store.ObservedRun
		phase string
		want  []string
	}{
		{"failed", failed, kelos.PhaseFailed, []string{
			"post-notice:vikunja/task/5:failed:vikunja-gordon-claude-opus-5|vikunja-gordon-claude-opus-5",
			"add-label:vikunja/task/5:agent-error|"}},
		{"failed discussion", discuss, kelos.PhaseFailed, []string{
			"post-notice:vikunja/task/5:failed:vikunja-discuss-gordon-claude-opus-5|vikunja-discuss-gordon-claude-opus-5",
			"add-label:vikunja/task/5:agent-error|"}},
		{"succeeded implementation", failed, kelos.PhaseSucceeded, nil},
		// The run's end leaves the task waiting on the owner
		// (submit.RunStatus): no action-needed label.
		{"answered discussion", discuss, kelos.PhaseSucceeded, nil},
		// A review run without a pull request queues nothing here (its
		// check: TestReviewRunEnds).
		{"review run", review, kelos.PhaseFailed, nil},
		{"run without a task", untasked, kelos.PhaseFailed, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := &queued{}
			f := &Failures{Store: q, Policy: profile.Defaults().Policy}
			if err := f.Finished(context.Background(), c.r, kelos.Task{Status: &kelos.Status{Phase: c.phase}}); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(q.actions, c.want) {
				t.Errorf("queued %v, want %v", q.actions, c.want)
			}
			if c.want != nil && (q.inbox != 3 || q.family != run.VikunjaFailure) {
				t.Errorf("queued on inbox %d as %s", q.inbox, q.family)
			}
		})
	}
}

type familyQueue struct {
	queued
	families []run.Family
}

func (q *familyQueue) QueueRunActions(ctx context.Context, inboxID int64, family run.Family, p string, actions []action.Action) error {
	q.families = append(q.families, family)
	return q.queued.QueueRunActions(ctx, inboxID, family, p, actions)
}

// TestFailuresSkipLimitStops: a Task the subscription limit stopped is
// the limit restarts'.
func TestFailuresSkipLimitStops(t *testing.T) {
	q := &queued{}
	f := &Failures{Store: q, Policy: profile.Defaults().Policy}
	r := store.ObservedRun{Name: "vikunja-gordon-claude-opus-5", InboxID: 3, Family: run.TaskImplement, Project: "gordon", TaskID: 5}
	stop := kelos.Task{Status: &kelos.Status{Phase: kelos.PhaseFailed, Results: map[string]string{kelos.ResultLimitType: "weekly"}}}
	if err := f.Finished(context.Background(), r, stop); err != nil {
		t.Fatal(err)
	}
	if len(q.actions) != 0 {
		t.Errorf("a limit stop queued %v", q.actions)
	}
}

func TestPRRunFailures(t *testing.T) {
	followUp := store.ObservedRun{Name: "pr-followup-gordon-7-c5", InboxID: 4, Family: run.PRFollowUp, Project: "gordon", PR: 7}
	conflict := store.ObservedRun{Name: "pr-0123abcd-conflict-7-89abcdef-01234567", InboxID: 4, Family: run.PRConflict,
		Project: "gordon", PR: 7}
	noPR := followUp
	noPR.PR = 0
	unknown := followUp
	unknown.Project = "elsewhere"
	failed := kelos.Task{Status: &kelos.Status{Phase: kelos.PhaseFailed}}
	succeeded := kelos.Task{Status: &kelos.Status{Phase: kelos.PhaseSucceeded}}
	limitStop := kelos.Task{Status: &kelos.Status{Phase: kelos.PhaseFailed, Results: map[string]string{kelos.ResultLimitType: "weekly"}}}
	cases := []struct {
		name string
		r    store.ObservedRun
		task kelos.Task
		want []string
	}{
		{"failed follow-up", followUp, failed,
			[]string{"post-notice:github/sperano/gordon/pull/7:failed:pr-followup-gordon-7-c5|pr-followup-gordon-7-c5"}},
		{"failed conflict", conflict, failed,
			[]string{"post-notice:github/sperano/gordon/pull/7:failed:" + conflict.Name + "|" + conflict.Name}},
		// The limit restarts report a PR run's limit stop, not this.
		{"limit-stopped follow-up", followUp, limitStop, nil},
		{"limit-stopped conflict", conflict, limitStop, nil},
		// A succeeded follow-up marks its pull request ready, once per run;
		// a succeeded conflict run has nothing to mark.
		{"succeeded follow-up", followUp, succeeded,
			[]string{"mark-ready:github/sperano/gordon/pull/7:pr-followup-gordon-7-c5|pr-followup-gordon-7-c5"}},
		{"succeeded conflict", conflict, succeeded, nil},
		{"running follow-up", followUp, kelos.Task{Status: &kelos.Status{Phase: "Running"}}, nil},
		{"succeeded follow-up without a pull request", noPR, succeeded, nil},
		{"no pull request", noPR, failed, nil},
		{"project not configured", unknown, failed, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := &familyQueue{}
			f := &Failures{Store: q, Policy: profile.Defaults().Policy, Projects: profile.Defaults().Projects}
			if err := f.Finished(context.Background(), c.r, c.task); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(q.actions, c.want) {
				t.Errorf("queued %v, want %v", q.actions, c.want)
			}
			if c.want != nil && (q.inbox != 4 || !slices.Equal(q.families, []run.Family{c.r.Family})) {
				t.Errorf("queued on inbox %d as %v", q.inbox, q.families)
			}
		})
	}
}

// TestReviewRunEnds: a review run that ended, succeeded or failed, queues
// the completion of the check it may have left unfinished on its head,
// once per run; one still running, stopped by a limit, or that cannot
// name its pull request, check or head queues nothing.
func TestReviewRunEnds(t *testing.T) {
	review := store.ObservedRun{Name: "grdn-41-gordon-pr-review-chal-7-0123abcd", InboxID: 4, Family: run.PRReview,
		Project: "gordon", TaskID: 5, PR: 7, Reviewer: "pr-challenger", HeadSHA: "0123abcd"}
	ended := func(phase, at string) kelos.Task {
		return kelos.Task{Status: &kelos.Status{Phase: phase, CompletionTime: at}}
	}
	const at = "2026-12-11T10:00:00Z"
	key := "complete-review-check:github/sperano/gordon/pull/7:review/pr-challenger@0123abcd:" + review.Name
	noPR, noReviewer, noHead, unknown := review, review, review, review
	noPR.PR, noReviewer.Reviewer, noHead.HeadSHA, unknown.Project = 0, "", "", "elsewhere"
	cases := []struct {
		name string
		r    store.ObservedRun
		task kelos.Task
		want []string
	}{
		{"succeeded", review, ended(kelos.PhaseSucceeded, at), []string{key + "|" + review.Name + "@" + at}},
		{"failed", review, ended(kelos.PhaseFailed, at), []string{key + "|" + review.Name + "@" + at}},
		{"end unknown", review, ended(kelos.PhaseFailed, ""), []string{key + "|" + review.Name + "@"}},
		{"running", review, ended("Running", ""), nil},
		{"limit-stopped", review, kelos.Task{Status: &kelos.Status{Phase: kelos.PhaseFailed,
			Results: map[string]string{kelos.ResultLimitType: "weekly"}}}, nil},
		{"no pull request", noPR, ended(kelos.PhaseFailed, at), nil},
		{"no reviewer", noReviewer, ended(kelos.PhaseFailed, at), nil},
		{"no head", noHead, ended(kelos.PhaseFailed, at), nil},
		{"project not configured", unknown, ended(kelos.PhaseFailed, at), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := &familyQueue{}
			f := &Failures{Store: q, Policy: profile.Defaults().Policy, Projects: profile.Defaults().Projects}
			if err := f.Finished(context.Background(), c.r, c.task); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(q.actions, c.want) {
				t.Errorf("queued %v, want %v", q.actions, c.want)
			}
			if c.want != nil && (q.inbox != 4 || !slices.Equal(q.families, []run.Family{run.PRReview})) {
				t.Errorf("queued on inbox %d as %v", q.inbox, q.families)
			}
		})
	}
}
