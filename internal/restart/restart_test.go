package restart

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// decision is one DecideFailed call.
type decision struct {
	name, mark string
	restart    *route.Run
	fd         route.FamilyDecision
}

type fakeStore struct {
	failed    []store.FailedRun
	projects  []string
	decisions []decision
	listErr   error
	// refuse makes DecideFailed fail (err) or find the run decided.
	refuse  map[string]error
	decided map[string]bool
}

func (f *fakeStore) FailedUndecided(_ context.Context, projects []string, limit int) ([]store.FailedRun, error) {
	f.projects = projects
	if limit != DefaultBatch {
		return nil, errors.New("unexpected batch")
	}
	return f.failed, f.listErr
}

func (f *fakeStore) DecideFailed(_ context.Context, r store.FailedRun, mark string, rn *route.Run, fd route.FamilyDecision) (bool, error) {
	if err := f.refuse[r.Name]; err != nil {
		return false, err
	}
	if f.decided[r.Name] {
		return false, nil
	}
	f.decisions = append(f.decisions, decision{r.Name, mark, rn, fd})
	return true, nil
}

type lister struct {
	tasks []kelos.Task
	err   error
}

func (l *lister) List(_ context.Context, selector string) ([]kelos.Task, error) {
	if selector != "" {
		return nil, errors.New("unexpected selector " + selector)
	}
	return l.tasks, l.err
}

// now is the tests' clock; most stops' limits reset an hour before it.
var now = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func formatInt(n int64) string { return strconv.FormatInt(n, 10) }

// stopTask is a Task of the run the limit stopped, its limit reset at reset.
func stopTask(name string, inbox int64, labels map[string]string, created string, reset time.Time) kelos.Task {
	return kelos.Task{
		Metadata: kelos.Metadata{Name: name, UID: "uid-" + name, CreationTimestamp: created, Labels: labels,
			Annotations: map[string]string{dispatch.InboxAnnotation: formatInt(inbox), "vikunja.spe.quebec/source": "vikunja",
				"task.spe.quebec/repository":          "sperano/gordon",
				"kelos.spe.quebec/limit-restarted-as": "stale", "other.example/x": "y"}},
		Spec: kelos.Spec{Prompt: "do it", Branch: "kelos/task-5"},
		Status: &kelos.Status{Phase: kelos.PhaseFailed, CompletionTime: "2026-11-20T09:00:00Z",
			Results: map[string]string{kelos.ResultLimitResetsAt: formatInt(reset.Unix()), kelos.ResultLimitType: "weekly"}},
	}
}

func implLabels(task string) map[string]string {
	return map[string]string{"vikunja.spe.quebec/project": "gordon", "vikunja.spe.quebec/task": task}
}

func implRun(name string, inbox int64, task int64, retry int) store.FailedRun {
	id := run.Identity{Family: run.TaskImplement, Project: "gordon", Variant: "claude-opus", TaskID: task, GordonTaskID: task, Retry: retry}
	return store.FailedRun{Name: name, InboxID: inbox, RequestKey: "req", Project: "gordon", Identity: id,
		Profile: profile.Resolved{Variant: "claude-opus"}}
}

func reaper(st *fakeStore, tasks []kelos.Task) (*Reaper, *bytes.Buffer) {
	var logs bytes.Buffer
	return &Reaper{Store: st, Kelos: &lister{tasks: tasks}, Config: profiletest.Defaults(),
		Now: func() time.Time { return now }, Metrics: metrics.New(), Log: logging.New(&logs, slog.LevelDebug)}, &logs
}

func keys(actions []action.Action) []string {
	out := make([]string, len(actions))
	for i, a := range actions {
		out[i] = a.Key + "<" + a.After
	}
	return out
}

func TestRestartAfterTheReset(t *testing.T) {
	name := "grdn-5-gordon-impl-opus"
	st := &fakeStore{failed: []store.FailedRun{implRun(name, 9, 5, 0)}}
	task := stopTask(name, 9, implLabels("5"), "2026-11-20T08:00:00Z", now.Add(-time.Hour))
	r, _ := reaper(st, []kelos.Task{task})
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := configuredProjects(); !slices.Equal(st.projects, want) {
		t.Errorf("read the failed runs of %v, want every configured project %v", st.projects, want)
	}
	if len(st.decisions) != 1 {
		t.Fatalf("decisions %+v", st.decisions)
	}
	d := st.decisions[0]
	if d.name != name || d.mark != store.LimitRestarted || d.restart == nil {
		t.Fatalf("decision %+v", d)
	}
	rn := *d.restart
	if rn.Name != name+"-retry1" || rn.Identity.Retry != 1 || rn.Branch != "kelos/task-5" || rn.Profile.Variant != "claude-opus" {
		t.Errorf("restart run %+v", rn)
	}
	got := rn.Task
	wantAnn := map[string]string{dispatch.InboxAnnotation: "9", "vikunja.spe.quebec/source": "vikunja",
		"task.spe.quebec/repository": "sperano/gordon",
		RestartsAnnotation:           "1", RestartOfAnnotation: name}
	if got.Metadata.Name != rn.Name || !maps.Equal(got.Metadata.Labels, task.Metadata.Labels) ||
		!maps.Equal(got.Metadata.Annotations, wantAnn) || got.Spec.Prompt != "do it" || got.Status != nil || got.Metadata.UID != "" {
		t.Errorf("restart Task %+v", got)
	}
	submit := "submit-task:kelos/kelos-agents/" + rn.Name
	want := []string{submit + "<",
		"post-notice:task/5:restart:" + rn.Name + "<" + submit,
		"post-notice:task/5:start:" + rn.Name + "<" + submit}
	if !slices.Equal(keys(d.fd.Actions), want) {
		t.Errorf("actions %v, want %v", keys(d.fd.Actions), want)
	}
	if d.fd.Family != run.LimitRestart || d.fd.Project != "gordon" || d.fd.Outcome != route.Dispatch || len(d.fd.Runs) != 1 {
		t.Errorf("family decision %+v", d.fd)
	}
	if n := testutil.ToFloat64(r.Metrics.LimitRestarts.WithLabelValues(store.LimitRestarted)); n != 1 {
		t.Errorf("restarted counted %v", n)
	}
}

// TestRestartWithoutAGordonID: a stop whose identity was stored before
// every run had a Gordon id restarts on the branch its task pushed then,
// named by its ledger key, so two such tasks' restarts never share a
// name.
func TestRestartWithoutAGordonID(t *testing.T) {
	for _, task := range []int64{12, 13} {
		name := fmt.Sprintf("vik-%d-gordon-impl-opus", task)
		f := implRun(name, 9, task, 0)
		f.Identity.GordonTaskID = 0
		st := &fakeStore{failed: []store.FailedRun{f}}
		label := strconv.FormatInt(task, 10)
		r, _ := reaper(st, []kelos.Task{stopTask(name, 9, implLabels(label), "2026-11-20T08:00:00Z", now.Add(-time.Hour))})
		if err := r.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(st.decisions) != 1 || st.decisions[0].restart == nil {
			t.Fatalf("task %d: decisions %+v", task, st.decisions)
		}
		rn := st.decisions[0].restart
		wantName, wantBranch := fmt.Sprintf("notask-%d-gordon-impl-opus-retry1", task), "kelos/vikunja-"+label
		if rn.Name != wantName || rn.Branch != wantBranch {
			t.Errorf("task %d: restart %s on %q, want %s on %q", task, rn.Name, rn.Branch, wantName, wantBranch)
		}
	}
}

func TestRestartWaits(t *testing.T) {
	name := "grdn-5-gordon-impl-opus"
	cases := map[string]time.Time{
		"before the reset":      now.Add(time.Hour),
		"inside the grace time": now.Add(-DefaultGrace + time.Second),
	}
	for label, reset := range cases {
		st := &fakeStore{failed: []store.FailedRun{implRun(name, 9, 5, 0)}}
		r, _ := reaper(st, []kelos.Task{stopTask(name, 9, implLabels("5"), "", reset)})
		if err := r.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(st.decisions) != 0 {
			t.Errorf("%s: decided %+v", label, st.decisions)
		}
	}
}

// TestRestartWithoutAKnownReset: no epoch and no completion time tells
// when the limit resets, so the stop restarts at once.
func TestRestartWithoutAKnownReset(t *testing.T) {
	name := "grdn-5-gordon-impl-opus"
	task := stopTask(name, 9, implLabels("5"), "", now)
	task.Status.CompletionTime = ""
	delete(task.Status.Results, kelos.ResultLimitResetsAt)
	st := &fakeStore{failed: []store.FailedRun{implRun(name, 9, 5, 0)}}
	r, _ := reaper(st, []kelos.Task{task})
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.decisions) != 1 || st.decisions[0].mark != store.LimitRestarted {
		t.Errorf("decisions %+v", st.decisions)
	}
}

// TestRestartAfterTheFallback: a stop that tells no reset but its
// completion time restarts the fallback time after it.
func TestRestartAfterTheFallback(t *testing.T) {
	name := "grdn-5-gordon-impl-opus"
	completed := now.Add(-DefaultFallback / 2)
	cases := []struct {
		name    string
		at      time.Time
		decided bool
	}{
		{"before the fallback", now, false},
		{"after the fallback and the grace", completed.Add(DefaultFallback + DefaultGrace), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			task := stopTask(name, 9, implLabels("5"), "", now)
			task.Status.CompletionTime = completed.Format(time.RFC3339)
			delete(task.Status.Results, kelos.ResultLimitResetsAt)
			st := &fakeStore{failed: []store.FailedRun{implRun(name, 9, 5, 0)}}
			r, _ := reaper(st, []kelos.Task{task})
			r.Now = func() time.Time { return c.at }
			if err := r.Once(context.Background()); err != nil {
				t.Fatal(err)
			}
			restarted := len(st.decisions) == 1 && st.decisions[0].mark == store.LimitRestarted
			if c.decided && !restarted || !c.decided && len(st.decisions) != 0 {
				t.Errorf("decisions %+v, want restarted %v", st.decisions, c.decided)
			}
		})
	}
}

// configuredProjects are the default projects' names, each once.
func configuredProjects() []string {
	var out []string
	for _, p := range profiletest.Defaults().Projects {
		if !slices.Contains(out, p.Name) {
			out = append(out, p.Name)
		}
	}
	return out
}

func TestNoRestartWithoutProjects(t *testing.T) {
	st := &fakeStore{failed: []store.FailedRun{implRun("grdn-5-gordon-impl-opus", 9, 5, 0)}}
	r, _ := reaper(st, nil)
	r.Config.Projects = nil
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st.projects != nil || len(st.decisions) != 0 {
		t.Errorf("read %v, decided %+v: no project is configured", st.projects, st.decisions)
	}
}

func TestBusyGroupWaits(t *testing.T) {
	name := "grdn-5-gordon-impl-opus"
	stop := stopTask(name, 9, implLabels("5"), "", now.Add(-time.Hour))
	running := kelos.Task{Metadata: kelos.Metadata{Name: "vikunja-fu-gordon-5-c3", Labels: implLabels("5")},
		Status: &kelos.Status{Phase: kelos.PhaseRunning}}
	// A model-free Task of the same task holds nothing.
	prOpen := kelos.Task{Metadata: kelos.Metadata{Name: "pr-open-5", Labels: map[string]string{
		"vikunja.spe.quebec/project": "gordon", "vikunja.spe.quebec/task": "6", "vikunja.spe.quebec/role": "pr-open"}}}
	otherStop := stopTask("grdn-6-gordon-impl-opus", 10, implLabels("6"), "", now.Add(-time.Hour))
	st := &fakeStore{failed: []store.FailedRun{implRun(name, 9, 5, 0), implRun("grdn-6-gordon-impl-opus", 10, 6, 0)}}
	r, _ := reaper(st, []kelos.Task{stop, running, prOpen, otherStop})
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.decisions) != 1 || st.decisions[0].name != "grdn-6-gordon-impl-opus" {
		t.Errorf("decisions %+v: only task 6's group is free", st.decisions)
	}
}

func TestNewestRestartsOlderSuperseded(t *testing.T) {
	older, newer := "grdn-5-gordon-followup-cmt3", "grdn-5-gordon-followup-cmt4"
	fu := func(name string, comment int64) store.FailedRun {
		f := implRun(name, 9, 5, 0)
		f.Identity = run.Identity{Family: run.TaskFollowUp, Project: "gordon", TaskID: 5, GordonTaskID: 5, CommentID: comment}
		return f
	}
	st := &fakeStore{failed: []store.FailedRun{fu(newer, 4), fu(older, 3)}}
	tasks := []kelos.Task{
		stopTask(newer, 9, implLabels("5"), "2026-11-20T08:00:00Z", now.Add(-time.Hour)),
		stopTask(older, 9, implLabels("5"), "2026-11-20T07:00:00Z", now.Add(-time.Hour)),
	}
	r, _ := reaper(st, tasks)
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.decisions) != 2 || st.decisions[0].name != older || st.decisions[0].mark != store.LimitSuperseded ||
		st.decisions[0].restart != nil || len(st.decisions[0].fd.Actions) != 0 ||
		st.decisions[1].name != newer || st.decisions[1].mark != store.LimitRestarted ||
		st.decisions[1].restart.Name != newer+"-retry1" {
		t.Errorf("decisions %+v", st.decisions)
	}
}

// TestPullRequestFollowUpsGroupByName: a pull request's follow-ups group
// by their name without the request kind and id, the three-letter codes
// and the legacy letters alike, restarts included, and a task-led name
// groups with the pr- form, and the older pr-followup- form, of the same
// pull request.
func TestPullRequestFollowUpsGroupByName(t *testing.T) {
	cases := map[string][2]string{
		"task-led codes":         {"grdn-5-gordon-followup-7-cmt3", "grdn-5-gordon-followup-7-rev4"},
		"inline restarted":       {"grdn-5-gordon-followup-7-inl3-retry1", "grdn-5-gordon-followup-7-cmt4"},
		"pr- code":               {"pr-gordon-followup-7-rev3", "pr-gordon-followup-7-cmt4"},
		"older pr-followup code": {"pr-followup-gordon-7-rev3", "pr-followup-gordon-7-cmt4"},
		"older then pr- code":    {"pr-followup-gordon-7-rev3", "pr-gordon-followup-7-cmt4"},
		"legacy letters":         {"pr-followup-gordon-7-c3", "pr-followup-gordon-7-p4"},
		"legacy then task-led":   {"pr-followup-gordon-7-c3", "grdn-5-gordon-followup-7-cmt4"},
		"task-led then fallback": {"grdn-5-gordon-followup-7-rev3", "pr-gordon-followup-7-rev4-retry1"},
		"notask code":            {"notask-gordon-followup-7-rev3", "notask-gordon-followup-7-cmt4"},
		"pr- then notask":        {"pr-gordon-followup-7-rev3", "notask-gordon-followup-7-cmt4-retry1"},
		"grdn- then grdn-":       {"grdn-5-gordon-followup-7-rev3", "grdn-7-gordon-followup-7-cmt4"},
		"grdn- then pr-":         {"grdn-7-gordon-followup-7-rev3", "pr-gordon-followup-7-cmt4-retry1"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			older, newer := c[0], c[1]
			fu := func(name string, comment int64) store.FailedRun {
				return store.FailedRun{Name: name, InboxID: 9, Project: "gordon", Identity: run.Identity{Family: run.PRFollowUp,
					Workspace: "gordon", PR: 7, CommentKind: "c", CommentID: comment, GordonTaskID: 5, HeadRef: "kelos/task-5"}}
			}
			labels := map[string]string{"vikunja.spe.quebec/role": "pr-followup"}
			st := &fakeStore{failed: []store.FailedRun{fu(newer, 4), fu(older, 3)}}
			r, _ := reaper(st, []kelos.Task{
				stopTask(newer, 9, labels, "2026-11-20T08:00:00Z", now.Add(-time.Hour)),
				stopTask(older, 9, labels, "2026-11-20T07:00:00Z", now.Add(-time.Hour)),
			})
			if err := r.Once(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(st.decisions) != 2 || st.decisions[0].name != older || st.decisions[0].mark != store.LimitSuperseded ||
				st.decisions[1].name != newer || st.decisions[1].mark != store.LimitRestarted {
				t.Errorf("decisions %+v, want %s superseded by %s", st.decisions, older, newer)
			}
		})
	}
}

// TestFollowUpsOfOtherPullRequestsGroupApart: task-led, pr- and older
// pr-followup- follow-ups group together only on the same workspace and pull
// request.
func TestFollowUpsOfOtherPullRequestsGroupApart(t *testing.T) {
	cases := map[string][2]string{
		"other pull request": {"grdn-5-gordon-followup-7-cmt3", "pr-gordon-followup-77-cmt4"},
		"other workspace":    {"grdn-5-gordon-followup-7-cmt3", "pr-vigie-followup-7-cmt4"},
		"older, other PR":    {"pr-followup-gordon-7-cmt3", "pr-gordon-followup-77-cmt4"},
		"notask, other PR":   {"notask-gordon-followup-7-cmt3", "notask-gordon-followup-77-cmt4"},
		// A workspace code with no workspace label to match it.
		"workspace code": {"grdn-5-gordon-followup-7-cmt3", "grdn-5-9fe93417-followup-7-cmt4"},
		// The former task-<id> and vik-<id> leads are no task-led names:
		// each such follow-up is its own group.
		"former task- lead":    {"task-900-gordon-followup-7-cmt3", "grdn-5-gordon-followup-7-cmt4"},
		"former vik- lead":     {"vik-5-gordon-followup-7-cmt3", "grdn-5-gordon-followup-7-cmt4"},
		"grdn- lead, other PR": {"grdn-7-gordon-followup-7-cmt3", "grdn-7-gordon-followup-77-cmt4"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			labels := map[string]string{"vikunja.spe.quebec/role": "pr-followup"}
			fu := func(name string, comment int64) store.FailedRun {
				return store.FailedRun{Name: name, InboxID: 9, Project: "gordon", Identity: run.Identity{Family: run.PRFollowUp,
					Workspace: "gordon", PR: 7, CommentKind: "c", CommentID: comment, GordonTaskID: 5, HeadRef: "kelos/task-5"}}
			}
			st := &fakeStore{failed: []store.FailedRun{fu(c[0], 3), fu(c[1], 4)}}
			r, _ := reaper(st, []kelos.Task{
				stopTask(c[0], 9, labels, "2026-11-20T07:00:00Z", now.Add(-time.Hour)),
				stopTask(c[1], 9, labels, "2026-11-20T08:00:00Z", now.Add(-time.Hour)),
			})
			if err := r.Once(context.Background()); err != nil {
				t.Fatal(err)
			}
			marks := map[string]string{}
			for _, d := range st.decisions {
				marks[d.name] = d.mark
			}
			want := map[string]string{c[0]: store.LimitRestarted, c[1]: store.LimitRestarted}
			if !maps.Equal(marks, want) || len(st.decisions) != len(want) {
				t.Errorf("decisions %+v, want both restarted", st.decisions)
			}
		})
	}
}

func TestGiveUpAfterTheLastRestart(t *testing.T) {
	name := "grdn-5-gordon-impl-opus-retry3"
	st := &fakeStore{failed: []store.FailedRun{implRun(name, 9, 5, 3)}}
	r, _ := reaper(st, []kelos.Task{stopTask(name, 9, implLabels("5"), "", now.Add(time.Hour))})
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.decisions) != 1 || st.decisions[0].mark != store.LimitGaveUp || st.decisions[0].restart != nil {
		t.Fatalf("decisions %+v", st.decisions)
	}
	if want := []string{"post-notice:task/5:restart-gave-up:" + name + "<"}; !slices.Equal(keys(st.decisions[0].fd.Actions), want) {
		t.Errorf("actions %v, want %v", keys(st.decisions[0].fd.Actions), want)
	}
	// A configured maximum counts instead of the default.
	st = &fakeStore{failed: []store.FailedRun{implRun(name, 9, 5, 3)}}
	r, _ = reaper(st, []kelos.Task{stopTask(name, 9, implLabels("5"), "", now.Add(-time.Hour))})
	r.MaxRestarts = 4
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.decisions) != 1 || st.decisions[0].mark != store.LimitRestarted || st.decisions[0].restart.Name != "grdn-5-gordon-impl-opus-retry4" {
		t.Errorf("with 4 restarts allowed: %+v", st.decisions)
	}
}

// TestPullRequestGiveUp: a PR follow-up or conflict run gives up on its
// pull request; a review, announced nowhere, gets the completion of the
// check it may have left unfinished, or nothing without a head or
// reviewer to name it.
func TestPullRequestGiveUp(t *testing.T) {
	cases := []struct {
		name    string
		project string
		id      run.Identity
		want    []string
	}{
		{"follow-up", "gordon", run.Identity{Family: run.PRFollowUp, Workspace: "gordon", PR: 7, CommentKind: "r", CommentID: 9, Retry: 3},
			[]string{"post-notice:github/sperano/gordon/pull/7:restart-gave-up:stopped<"}},
		{"conflict", "gordon", run.Identity{Family: run.PRConflict, Workspace: "gordon", PR: 7, Retry: 3},
			[]string{"post-notice:github/sperano/gordon/pull/7:restart-gave-up:stopped<"}},
		{"review", "gordon", run.Identity{Family: run.PRReview, Workspace: "gordon", Reviewer: "pr-challenger", PR: 7, HeadSHA: "0123abcd", Retry: 3},
			[]string{"complete-review-check:github/sperano/gordon/pull/7:review/pr-challenger@0123abcd:stopped<"}},
		{"review without a head", "gordon", run.Identity{Family: run.PRReview, Workspace: "gordon", Reviewer: "pr-challenger", PR: 7, Retry: 3}, nil},
		{"review without a reviewer", "gordon", run.Identity{Family: run.PRReview, Workspace: "gordon", PR: 7, HeadSHA: "0123abcd", Retry: 3}, nil},
		{"review of an unconfigured project", "elsewhere", run.Identity{Family: run.PRReview, Workspace: "gordon", Reviewer: "pr-challenger", PR: 7, HeadSHA: "0123abcd", Retry: 3}, nil},
		{"review without a pull request", "gordon", run.Identity{Family: run.PRReview, Workspace: "gordon", Reviewer: "pr-challenger", HeadSHA: "0123abcd", Retry: 3}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := &fakeStore{failed: []store.FailedRun{{Name: "stopped", InboxID: 3, Project: c.project, Identity: c.id}}}
			task := stopTask("stopped", 3, map[string]string{"vikunja.spe.quebec/role": "pr-followup"}, "", now.Add(-time.Hour))
			r, _ := reaper(st, []kelos.Task{task})
			if err := r.Once(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(st.decisions) != 1 || st.decisions[0].mark != store.LimitGaveUp {
				t.Fatalf("decisions %+v", st.decisions)
			}
			if got := keys(st.decisions[0].fd.Actions); !slices.Equal(got, c.want) {
				t.Errorf("actions %v, want %v", got, c.want)
			}
		})
	}
}

// TestReviewGiveUpCarriesItsEnd: the check completion of a review that
// gave up carries the stopped Task's completion time, so a newer
// review's check started after it is left alone.
func TestReviewGiveUpCarriesItsEnd(t *testing.T) {
	id := run.Identity{Family: run.PRReview, Workspace: "gordon", Reviewer: "pr-challenger", PR: 7, HeadSHA: "0123abcd", Retry: 3}
	st := &fakeStore{failed: []store.FailedRun{{Name: "stopped", InboxID: 3, Project: "gordon", Identity: id}}}
	task := stopTask("stopped", 3, map[string]string{"vikunja.spe.quebec/role": "pr-review"}, "", now.Add(-time.Hour))
	r, _ := reaper(st, []kelos.Task{task})
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.decisions) != 1 || len(st.decisions[0].fd.Actions) != 1 {
		t.Fatalf("decisions %+v", st.decisions)
	}
	a := st.decisions[0].fd.Actions[0]
	if a.Kind != action.ReviewCheck || a.Detail != "stopped@2026-11-20T09:00:00Z" {
		t.Errorf("action %+v, want the review check completion of stopped at its completion time", a)
	}
	// A Task with no status gives an unknown end.
	task.Status = nil
	if got := r.unfinishedReview(stopped{st.failed[0], task}); len(got) != 1 || got[0].Detail != "stopped@" {
		t.Errorf("without a status: %+v", got)
	}
}

// TestReviewNameTooLong: a review whose restart's name is too long
// restarts no more, so its unfinished check is completed.
func TestReviewNameTooLong(t *testing.T) {
	id := run.Identity{Family: run.PRReview, Workspace: strings.Repeat("w", run.MaxNameLength), Reviewer: "pr-challenger", PR: 7, HeadSHA: "0123abcd"}
	f := store.FailedRun{Name: "stopped", InboxID: 3, Project: "gordon", Identity: id}
	st := &fakeStore{failed: []store.FailedRun{f}}
	r, _ := reaper(st, []kelos.Task{stopTask("stopped", 3, map[string]string{"vikunja.spe.quebec/role": "pr-review"}, "", now.Add(-time.Hour))})
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.decisions) != 1 || st.decisions[0].mark != store.LimitNameTooLong {
		t.Fatalf("decisions %+v", st.decisions)
	}
	want := []string{"complete-review-check:github/sperano/gordon/pull/7:review/pr-challenger@0123abcd:stopped<"}
	if got := keys(st.decisions[0].fd.Actions); !slices.Equal(got, want) {
		t.Errorf("actions %v, want %v", got, want)
	}
}

func TestRestartNameTooLong(t *testing.T) {
	f := implRun("", 9, 5, 0)
	f.Identity.Project = strings.Repeat("p", run.MaxNameLength-len("grdn-5--impl-opus")-len("-retry1")+1)
	f.Name = f.Identity.Name()
	st := &fakeStore{failed: []store.FailedRun{f}}
	r, _ := reaper(st, []kelos.Task{stopTask(f.Name, 9, implLabels("5"), "", now.Add(-time.Hour))})
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.decisions) != 1 || st.decisions[0].mark != store.LimitNameTooLong || st.decisions[0].restart != nil {
		t.Errorf("decisions %+v", st.decisions)
	}
}

func TestNotALimitStop(t *testing.T) {
	plain := stopTask("grdn-5-gordon-impl-opus", 9, implLabels("5"), "", now)
	plain.Status.Results = map[string]string{kelos.ResultResponse: "tests failed"}
	foreign := stopTask("grdn-6-gordon-impl-opus", 99, implLabels("6"), "", now.Add(-time.Hour))
	st := &fakeStore{failed: []store.FailedRun{implRun(plain.Metadata.Name, 9, 5, 0), implRun(foreign.Metadata.Name, 10, 6, 0),
		implRun("grdn-7-gordon-impl-opus", 11, 7, 0)}}
	r, _ := reaper(st, []kelos.Task{plain, foreign})
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The Task not listed (gone) is left for the observer.
	var got []string
	for _, d := range st.decisions {
		got = append(got, d.name+"="+d.mark)
	}
	want := []string{plain.Metadata.Name + "=" + store.LimitNone, foreign.Metadata.Name + "=" + store.LimitNone}
	if !slices.Equal(got, want) {
		t.Errorf("decisions %v, want %v (another generation's Task is not this run's)", got, want)
	}
}

// TestShortenedFollowUpGroupsWithItsWorkspace: a task-led follow-up whose
// name carries its workspace label's code groups with the ones carrying
// the workspace; another workspace's label keeps it apart.
func TestShortenedFollowUpGroupsWithItsWorkspace(t *testing.T) {
	cases := map[string]struct {
		workspace string
		grouped   bool
	}{
		"its workspace":     {"gordon", true},
		"another workspace": {"vigie", false},
	}
	older, newer := "grdn-5-gordon-followup-7-cmt3", "grdn-5-9fe93417-followup-7-cmt4-retry1"
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			labels := map[string]string{"vikunja.spe.quebec/role": "pr-followup", "vikunja.spe.quebec/workspace": c.workspace}
			fu := func(name string, comment int64) store.FailedRun {
				return store.FailedRun{Name: name, InboxID: 9, Project: "gordon", Identity: run.Identity{Family: run.PRFollowUp,
					Workspace: "gordon", PR: 7, CommentKind: "c", CommentID: comment, GordonTaskID: 5, HeadRef: "kelos/task-5"}}
			}
			st := &fakeStore{failed: []store.FailedRun{fu(newer, 4), fu(older, 3)}}
			r, _ := reaper(st, []kelos.Task{
				stopTask(newer, 9, labels, "2026-11-20T08:00:00Z", now.Add(-time.Hour)),
				stopTask(older, 9, labels, "2026-11-20T07:00:00Z", now.Add(-time.Hour)),
			})
			if err := r.Once(context.Background()); err != nil {
				t.Fatal(err)
			}
			marks := map[string]string{}
			for _, d := range st.decisions {
				marks[d.name] = d.mark
			}
			want := map[string]string{older: store.LimitRestarted, newer: store.LimitRestarted}
			if c.grouped {
				want[older] = store.LimitSuperseded
			}
			if !maps.Equal(marks, want) {
				t.Errorf("marks %v, want %v", marks, want)
			}
		})
	}
}

func TestPullRequestRestarts(t *testing.T) {
	fuName, reviewName, conflictName := "grdn-5-gordon-followup-7-rev9", "pr-gordon-challenger-7-01234567", "pr-conflict-gordon-7"
	fu := store.FailedRun{Name: fuName, InboxID: 3, Project: "gordon", Identity: run.Identity{Family: run.PRFollowUp,
		Workspace: "gordon", PR: 7, CommentKind: "r", CommentID: 9, GordonTaskID: 5, HeadRef: "kelos/task-5"}}
	rv := store.FailedRun{Name: reviewName, InboxID: 4, Project: "gordon", Identity: run.Identity{Family: run.PRReview,
		Workspace: "gordon", Reviewer: "pr-challenger", PR: 7, HeadSHA: "0123456789"}}
	reviewLabels := map[string]string{"vikunja.spe.quebec/role": "pr-review", "vikunja.spe.quebec/workspace": "gordon",
		"vikunja.spe.quebec/reviewer": "pr-challenger", "vikunja.spe.quebec/pr": "7"}
	cf := store.FailedRun{Name: conflictName, InboxID: 5, Project: "gordon", Identity: run.Identity{Family: run.PRConflict,
		Workspace: "gordon", PR: 8}}
	st := &fakeStore{failed: []store.FailedRun{fu, rv, cf}}
	tasks := []kelos.Task{stopTask(fuName, 3, map[string]string{"vikunja.spe.quebec/role": "pr-followup"}, "", now.Add(-time.Hour)),
		stopTask(reviewName, 4, reviewLabels, "", now.Add(-time.Hour)),
		stopTask(conflictName, 5, map[string]string{"vikunja.spe.quebec/role": "pr-conflict", "vikunja.spe.quebec/pr": "8"}, "", now.Add(-time.Hour))}
	r, _ := reaper(st, tasks)
	if err := r.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, d := range st.decisions {
		got[d.name] = keys(d.fd.Actions)
	}
	fuSubmit := "submit-task:kelos/kelos-agents/" + fuName + "-retry1"
	cfRestart := cf.Identity
	cfRestart.Retry = 1
	cfSubmit := "submit-task:kelos/kelos-agents/" + cfRestart.Name()
	want := map[string][]string{
		// A pull request's restart announces nothing on it.
		conflictName: {cfSubmit + "<"},
		fuName:       {fuSubmit + "<"},
		// A review restart supersedes nothing.
		// A run named with the older pr- prefix restarts under notask-.
		reviewName: {"submit-task:kelos/kelos-agents/notask-gordon-challenger-7-01234567-retry1<"},
	}
	if !maps.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("actions %v, want %v", got, want)
	}
}

func TestPassErrors(t *testing.T) {
	name := "grdn-5-gordon-impl-opus"
	st := &fakeStore{failed: []store.FailedRun{implRun(name, 9, 5, 0)}, listErr: errors.New("store down")}
	r, _ := reaper(st, nil)
	if err := r.Once(context.Background()); err == nil || !strings.Contains(err.Error(), "store down") {
		t.Errorf("store failure: %v", err)
	}
	st = &fakeStore{failed: []store.FailedRun{implRun(name, 9, 5, 0)}}
	r, _ = reaper(st, nil)
	r.Kelos = &lister{err: errors.New("kelos down")}
	if err := r.Once(context.Background()); err == nil || !strings.Contains(err.Error(), "kelos down") || len(st.decisions) != 0 {
		t.Errorf("list failure: %v, decisions %+v", err, st.decisions)
	}
	// A failed decision does not stop the next group's; one another
	// replica took is not counted.
	other := "grdn-6-gordon-impl-opus"
	taken := "grdn-7-gordon-impl-opus"
	st = &fakeStore{failed: []store.FailedRun{implRun(name, 9, 5, 0), implRun(other, 10, 6, 0), implRun(taken, 11, 7, 0)},
		refuse: map[string]error{name: errors.New("conflict")}, decided: map[string]bool{taken: true}}
	tasks := []kelos.Task{stopTask(name, 9, implLabels("5"), "", now.Add(-time.Hour)),
		stopTask(other, 10, implLabels("6"), "", now.Add(-time.Hour)), stopTask(taken, 11, implLabels("7"), "", now.Add(-time.Hour))}
	r, _ = reaper(st, tasks)
	err := r.Once(context.Background())
	if err == nil || !strings.Contains(err.Error(), "limit stop "+name+": conflict") {
		t.Errorf("decision failure: %v", err)
	}
	if len(st.decisions) != 1 || st.decisions[0].name != other {
		t.Errorf("decisions %+v, want task 6's", st.decisions)
	}
	if n := testutil.ToFloat64(r.Metrics.LimitRestarts.WithLabelValues(store.LimitRestarted)); n != 1 {
		t.Errorf("restarted counted %v, want 1 (the taken one is not)", n)
	}
}

func TestNoFailedRunsListsNoTasks(t *testing.T) {
	st := &fakeStore{}
	r, _ := reaper(st, nil)
	r.Kelos = &lister{err: errors.New("must not be called")}
	if err := r.Once(context.Background()); err != nil {
		t.Errorf("Once: %v", err)
	}
}

// TestGroupKeyReadsEitherPrefix: a Task labelled under the new prefix
// and one labelled under the legacy prefix group together when their
// task, or review, or follow-up Workspace is the same; the new key wins
// over the legacy one.
func TestGroupKeyReadsEitherPrefix(t *testing.T) {
	labelled := func(name string, labels map[string]string) kelos.Task {
		return kelos.Task{Metadata: kelos.Metadata{Name: name, Labels: labels}}
	}
	cases := []struct {
		name          string
		newer, legacy kelos.Task
	}{
		{"task", labelled("a", map[string]string{"task.spe.quebec/project": "gordon", "task.spe.quebec/task": "5"}),
			labelled("b", implLabels("5"))},
		{"review", labelled("a", map[string]string{"task.spe.quebec/role": "pr-review", "task.spe.quebec/workspace": "gordon",
			"task.spe.quebec/reviewer": "pr-challenger", "task.spe.quebec/pr": "7"}),
			labelled("b", map[string]string{"vikunja.spe.quebec/role": "pr-review", "vikunja.spe.quebec/workspace": "gordon",
				"vikunja.spe.quebec/reviewer": "pr-challenger", "vikunja.spe.quebec/pr": "7"})},
		{"follow-up", labelled("grdn-5-gordon-followup-7-cmt3", map[string]string{"task.spe.quebec/role": "pr-followup",
			"task.spe.quebec/workspace": "gordon"}),
			labelled("grdn-5-gordon-followup-7-cmt4", map[string]string{"vikunja.spe.quebec/role": "pr-followup",
				"vikunja.spe.quebec/workspace": "gordon"})},
	}
	for _, c := range cases {
		if a, b := groupKey(c.newer), groupKey(c.legacy); a != b {
			t.Errorf("%s: groups %q and %q, want one", c.name, a, b)
		}
	}
	both := labelled("c", map[string]string{"task.spe.quebec/project": "gordon", "task.spe.quebec/task": "5",
		"vikunja.spe.quebec/project": "gordon", "vikunja.spe.quebec/task": "6"})
	if got, want := groupKey(both), groupKey(labelled("d", implLabels("5"))); got != want {
		t.Errorf("both prefixes: group %q, want the new keys' %q", got, want)
	}
}
