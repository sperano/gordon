package lifecycle

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
)

// projectionLabels are the board's labels plus two status labels Gordon
// sees: gordon:running (id 20) and gordon:backlog (id 21).
func projectionFake(t *testing.T) *fakeVikunja {
	f := newFake(t)
	f.board()
	f.labels = append(f.labels, Label{ID: 20, Title: "gordon:running"}, Label{ID: 21, Title: "gordon:backlog"})
	return f
}

// doingTask is task 5 in Doing with the in-progress label: running.
func doingTask(f *fakeVikunja, labels ...Label) Task {
	return Task{ID: 5, ProjectID: 3, Labels: append([]Label{f.labels[0]}, labels...),
		Buckets: []Bucket{{ID: 11, Title: "Doing", ViewID: 1}}}
}

func project(status string) action.Action {
	return action.New(action.ProjectStatus, action.VikunjaTask(5), status)
}

// TestProjectStatusReplacesTheOtherStatusLabels: the stale status label
// goes, the task's status label is put on, and nothing else changes.
func TestProjectStatusReplacesTheOtherStatusLabels(t *testing.T) {
	f := projectionFake(t)
	f.put(doingTask(f, f.labels[len(f.labels)-1]))
	if err := executor(f, nil).Execute(ctx, project("running")); err != nil {
		t.Fatal(err)
	}
	if got := labels(f.get(5)); !slices.Equal(got, []string{"in progress", "gordon:running"}) {
		t.Fatalf("labels %v, want in progress and gordon:running", got)
	}
	want := []string{"DELETE /tasks/5/labels/21", "PUT /tasks/5/labels"}
	if !slices.Equal(f.writes, want) {
		t.Fatalf("writes %v, want %v", f.writes, want)
	}
}

// TestProjectStatusCreatesAMissingLabel: a status label Gordon's user
// sees none of is created once, then put on.
func TestProjectStatusCreatesAMissingLabel(t *testing.T) {
	f := projectionFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Done: true})
	ex := executor(f, nil)
	if err := ex.Execute(ctx, project("done")); err != nil {
		t.Fatal(err)
	}
	if got := labels(f.get(5)); !slices.Equal(got, []string{"gordon:done"}) {
		t.Fatalf("labels %v, want gordon:done", got)
	}
	f.put(Task{ID: 6, ProjectID: 3, Done: true})
	a := action.New(action.ProjectStatus, action.VikunjaTask(6), "done")
	if err := ex.Execute(ctx, a); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(strings.Join(f.writes, "\n"), "PUT /labels"); n != 1 {
		t.Fatalf("%d label creates in %v, want 1", n, f.writes)
	}
}

// createLabelOnLock creates the label (another worker winning the race)
// before running fn under a label's lock, and records that lock's target.
type createLabelOnLock struct {
	f      *fakeVikunja
	target *string
}

func (l createLabelOnLock) WithTargetLock(ctx context.Context, target string, fn func(context.Context) error) error {
	if strings.HasPrefix(target, labelLockPrefix) {
		*l.target = target
		l.f.labels = append(l.f.labels, Label{ID: 30, Title: "gordon:done"})
	}
	return fn(ctx)
}

// TestProjectStatusLooksAgainUnderTheLabelLock: a label another worker
// created between the first lookup and the label's lock is used, not
// created twice.
func TestProjectStatusLooksAgainUnderTheLabelLock(t *testing.T) {
	f := projectionFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Done: true})
	var target string
	ex := executor(f, nil)
	ex.Lock = createLabelOnLock{f, &target}
	if err := ex.Execute(ctx, project("done")); err != nil {
		t.Fatal(err)
	}
	if target != "vikunja/label/gordon:done" {
		t.Fatalf("locked %q, want the label's lock", target)
	}
	if got := f.get(5).Labels; len(got) != 1 || got[0].ID != 30 {
		t.Fatalf("labels %+v, want the other worker's gordon:done", got)
	}
	if slices.Contains(f.writes, "PUT /labels") {
		t.Fatalf("writes %v, want no label created", f.writes)
	}
}

// flatLock is a Locker that refuses a lock taken while another is held:
// each holds a pool connection, so nesting them can exhaust the pool.
type flatLock struct {
	held    bool
	targets *[]string
}

func (l *flatLock) WithTargetLock(ctx context.Context, target string, fn func(context.Context) error) error {
	if l.held {
		return errors.New("nested target lock: " + target)
	}
	*l.targets = append(*l.targets, target)
	l.held = true
	defer func() { l.held = false }()
	return fn(ctx)
}

// TestProjectStatusNeverNestsLocks: creating a missing label takes its
// lock before the task's projection lock, never inside it.
func TestProjectStatusNeverNestsLocks(t *testing.T) {
	f := projectionFake(t)
	f.put(Task{ID: 5, ProjectID: 3, Done: true})
	var targets []string
	ex := executor(f, nil)
	ex.Lock = &flatLock{targets: &targets}
	if err := ex.Execute(ctx, project("done")); err != nil {
		t.Fatal(err)
	}
	want := []string{"vikunja/label/gordon:done", "vikunja/projection/vikunja/task/5"}
	if !slices.Equal(targets, want) {
		t.Fatalf("locked %v, want %v", targets, want)
	}
	if got := labels(f.get(5)); !slices.Equal(got, []string{"gordon:done"}) {
		t.Fatalf("labels %v, want gordon:done", got)
	}
}

// TestProjectStatusApplied covers the check before the write, the
// recovery of an ambiguous one, and what Execute then leaves on the card.
func TestProjectStatusApplied(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status string
		labels []int // indexes into projectionFake's labels, after in progress
		want   bool
		after  []string // the task's labels after Execute
		writes []string
	}{
		{"shown alone", "running", []int{6}, true, []string{"in progress", "gordon:running"}, nil},
		{"missing", "running", nil, false, []string{"in progress", "gordon:running"},
			[]string{"PUT /tasks/5/labels"}},
		{"shown beside a stale one", "running", []int{6, 7}, false, []string{"in progress", "gordon:running"},
			[]string{"DELETE /tasks/5/labels/21"}},
		{"only a stale one", "running", []int{7}, false, []string{"in progress", "gordon:running"},
			[]string{"DELETE /tasks/5/labels/21", "PUT /tasks/5/labels"}},
		// The task is running: the action of an older status is left to
		// the newer decision's, whatever the labels.
		{"superseded", "backlog", []int{7}, true, []string{"in progress", "gordon:backlog"}, nil},
		{"superseded and unshown", "backlog", nil, true, []string{"in progress"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := projectionFake(t)
			var ls []Label
			for _, i := range tc.labels {
				ls = append(ls, f.labels[i])
			}
			f.put(doingTask(f, ls...))
			ex := executor(f, nil)
			applied, err := ex.Recover(ctx, project(tc.status))
			if err != nil || applied != tc.want {
				t.Fatalf("Recover = %v, %v, want %v", applied, err, tc.want)
			}
			if err := ex.Execute(ctx, project(tc.status)); err != nil {
				t.Fatal(err)
			}
			if got := labels(f.get(5)); !slices.Equal(got, tc.after) {
				t.Fatalf("labels %v, want %v", got, tc.after)
			}
			if !slices.Equal(f.writes, tc.writes) {
				t.Fatalf("writes %v, want %v", f.writes, tc.writes)
			}
		})
	}
}

// TestProjectStatusAddsTheExistingLabel: a status label Gordon's user
// sees is put on by its id, not created.
func TestProjectStatusAddsTheExistingLabel(t *testing.T) {
	f := projectionFake(t)
	f.put(doingTask(f))
	if err := executor(f, nil).Execute(ctx, project("running")); err != nil {
		t.Fatal(err)
	}
	if got := f.get(5).Labels; len(got) != 2 || got[1].ID != 20 {
		t.Fatalf("labels %+v, want gordon:running (id 20) added", got)
	}
}

// TestProjectStatusKeepsOtherGordonLabels: a gordon: label of no status
// is a person's, left on the card.
func TestProjectStatusKeepsOtherGordonLabels(t *testing.T) {
	f := projectionFake(t)
	urgent := Label{ID: 40, Title: "gordon:urgent"}
	f.labels = append(f.labels, urgent)
	f.put(doingTask(f, urgent, f.labels[7]))
	if err := executor(f, nil).Execute(ctx, project("running")); err != nil {
		t.Fatal(err)
	}
	if got := labels(f.get(5)); !slices.Equal(got, []string{"in progress", "gordon:urgent", "gordon:running"}) {
		t.Fatalf("labels %v, want gordon:urgent kept beside gordon:running", got)
	}
}

// supersedeOnLock moves the task to a newer status (done) once the lock
// is held, as a newer projection finishing first would, and records the
// lock's target.
type supersedeOnLock struct {
	f       *fakeVikunja
	targets *[]string
}

func (l supersedeOnLock) WithTargetLock(ctx context.Context, target string, fn func(context.Context) error) error {
	*l.targets = append(*l.targets, target)
	l.f.mu.Lock()
	l.f.tasks[5].Done = true
	l.f.mu.Unlock()
	return fn(ctx)
}

// TestProjectStatusChecksAgainUnderTheTaskLock: a status that changed
// between the first check and the task's projection lock is not written.
func TestProjectStatusChecksAgainUnderTheTaskLock(t *testing.T) {
	f := projectionFake(t)
	f.put(doingTask(f, f.labels[7]))
	var targets []string
	ex := executor(f, nil)
	ex.Lock = supersedeOnLock{f, &targets}
	if err := ex.Execute(ctx, project("running")); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(targets, []string{"vikunja/projection/vikunja/task/5"}) {
		t.Fatalf("locked %v, want the task's projection lock", targets)
	}
	if len(f.writes) != 0 {
		t.Fatalf("writes %v, want none", f.writes)
	}
}

// TestProjectStatusWriteFailures: a refused removal stops before the add,
// and a refused label creation is returned wrapped with the label.
func TestProjectStatusWriteFailures(t *testing.T) {
	for _, tc := range []struct {
		name, refuse, status, msg string
		task                      func(*fakeVikunja) Task
		writes                    []string
	}{
		{"removal", "DELETE /tasks/5/labels/21", "running", "",
			func(f *fakeVikunja) Task { return doingTask(f, f.labels[7]) }, []string{"DELETE /tasks/5/labels/21"}},
		{"creation", "PUT /labels", "done", `creating label "gordon:done": `,
			func(*fakeVikunja) Task { return Task{ID: 5, ProjectID: 3, Done: true} }, []string{"PUT /labels"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := projectionFake(t)
			f.put(tc.task(f))
			f.refuse[tc.refuse] = true
			err := executor(f, nil).Execute(ctx, project(tc.status))
			var status *ErrStatus
			if !errors.As(err, &status) || status.Status != http.StatusServiceUnavailable ||
				!strings.HasPrefix(err.Error(), tc.msg) {
				t.Fatalf("Execute: %v, want HTTP %d prefixed %q", err, http.StatusServiceUnavailable, tc.msg)
			}
			if !slices.Equal(f.writes, tc.writes) {
				t.Fatalf("writes %v, want %v", f.writes, tc.writes)
			}
		})
	}
}

// TestProjectStatusSeesBlockers: a started task with an open blocker is
// queued, so a running projection is superseded; once the blocker is
// done it is running.
func TestProjectStatusSeesBlockers(t *testing.T) {
	f := projectionFake(t)
	task := doingTask(f)
	task.RelatedTasks = map[string][]Related{"blocked": {{ID: 9, Done: false}}}
	f.put(task)
	ex := executor(f, nil)
	if applied, err := ex.Recover(ctx, project("running")); err != nil || !applied {
		t.Fatalf("Recover(running) = %v, %v, want superseded by queued", applied, err)
	}
	task.RelatedTasks["blocked"][0].Done = true
	f.put(task)
	if applied, err := ex.Recover(ctx, project("running")); err != nil || applied {
		t.Fatalf("Recover(running) = %v, %v, want not applied", applied, err)
	}
}

// TestProjectStatusNeedsATaskTarget: a project-status on a comment is
// refused without a write.
func TestProjectStatusNeedsATaskTarget(t *testing.T) {
	f := projectionFake(t)
	a := action.New(action.ProjectStatus, action.VikunjaComment(5), "running")
	err := executor(f, nil).Execute(ctx, a)
	if err == nil || err.Error() != "permanent: project-status needs a task target: vikunja/comment/5" {
		t.Fatalf("err %v, want the permanent task-target refusal", err)
	}
}
