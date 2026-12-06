package lifecycle

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
)

// fakeRows are task rows by Vikunja id, with their status; err fails
// every read. Its locked read takes the executor's lock (ex.Lock) and
// reads the row under it, as the store's reads it on the lock's
// transaction.
type fakeRows struct {
	status map[int64]store.TaskStatus
	err    error
	reads  int
	ex     *Executor
	// locked counts the reads made under the lock; lockedErr fails them.
	locked    int
	lockedErr error
}

func (f *fakeRows) TaskByVikunjaID(_ context.Context, id int64) (int64, store.TaskRow, error) {
	f.reads++
	if f.err != nil {
		return 0, store.TaskRow{}, f.err
	}
	s, ok := f.status[id]
	if !ok {
		return 0, store.TaskRow{}, pgx.ErrNoRows
	}
	return id + 1000, store.TaskRow{VikunjaID: id, Status: s}, nil
}

func (f *fakeRows) WithTaskStatus(ctx context.Context, target string, id int64,
	fn func(context.Context, store.TaskStatus) error) error {
	return f.ex.Lock.WithTargetLock(ctx, target, func(ctx context.Context) error {
		f.locked++
		if f.lockedErr != nil {
			return f.lockedErr
		}
		return fn(ctx, f.status[id])
	})
}

// projector is an executor whose task rows have the given statuses.
func projector(f *fakeVikunja, status map[int64]store.TaskStatus) (*Executor, *fakeRows) {
	ex := executor(f, nil)
	rows := &fakeRows{status: status, ex: ex}
	ex.Tasks = rows
	return ex, rows
}

// rowsIn are task rows 5 and 6 in status.
func rowsIn(status store.TaskStatus) map[int64]store.TaskStatus {
	return map[int64]store.TaskStatus{5: status, 6: status}
}

// projectionLabels are the board's labels plus two status labels Gordon
// sees: gordon:running (id 20) and gordon:backlog (id 21).
func projectionFake(t *testing.T) *fakeVikunja {
	f := newFake(t)
	f.board()
	f.labels = append(f.labels, Label{ID: 20, Title: "gordon:running"}, Label{ID: 21, Title: "gordon:backlog"})
	return f
}

// doingTask is task 5 in Doing with the in-progress label.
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
	ex, _ := projector(f, rowsIn(store.StatusRunning))
	if err := ex.Execute(ctx, project("running")); err != nil {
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
	ex, _ := projector(f, rowsIn(store.StatusDone))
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
	ex, _ := projector(f, rowsIn(store.StatusDone))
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
	ex, _ := projector(f, rowsIn(store.StatusDone))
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
		// The row is running: the action of an older status is left to
		// the newer change's, whatever the labels.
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
			ex, _ := projector(f, rowsIn(store.StatusRunning))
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
	ex, _ := projector(f, rowsIn(store.StatusRunning))
	if err := ex.Execute(ctx, project("running")); err != nil {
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
	ex, _ := projector(f, rowsIn(store.StatusRunning))
	if err := ex.Execute(ctx, project("running")); err != nil {
		t.Fatal(err)
	}
	if got := labels(f.get(5)); !slices.Equal(got, []string{"in progress", "gordon:urgent", "gordon:running"}) {
		t.Fatalf("labels %v, want gordon:urgent kept beside gordon:running", got)
	}
}

// supersedeOnLock moves the task row to a newer status (done) once the
// lock is held, as a newer change committed meanwhile would, and records
// the lock's target.
type supersedeOnLock struct {
	rows    *fakeRows
	targets *[]string
}

func (l supersedeOnLock) WithTargetLock(ctx context.Context, target string, fn func(context.Context) error) error {
	*l.targets = append(*l.targets, target)
	l.rows.status[5] = store.StatusDone
	return fn(ctx)
}

// TestProjectStatusChecksAgainUnderTheTaskLock: a row status that changed
// between the first check and the task's projection lock is not written.
func TestProjectStatusChecksAgainUnderTheTaskLock(t *testing.T) {
	f := projectionFake(t)
	f.put(doingTask(f, f.labels[7]))
	var targets []string
	ex, rows := projector(f, rowsIn(store.StatusRunning))
	ex.Lock = supersedeOnLock{rows, &targets}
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

// heldFlag is a Locker recording whether its lock is held.
type heldFlag struct{ held bool }

func (l *heldFlag) WithTargetLock(ctx context.Context, _ string, fn func(context.Context) error) error {
	l.held = true
	defer func() { l.held = false }()
	return fn(ctx)
}

// poolCheckedRows are fakeRows whose pool read fails while the lock is
// held: under it, the store's pool read would need a second connection.
type poolCheckedRows struct {
	*fakeRows
	lock *heldFlag
}

func (r poolCheckedRows) TaskByVikunjaID(ctx context.Context, id int64) (int64, store.TaskRow, error) {
	if r.lock.held {
		return 0, store.TaskRow{}, errors.New("pool read under the projection lock")
	}
	return r.fakeRows.TaskByVikunjaID(ctx, id)
}

// TestProjectStatusReadsTheRowOnTheLock: under the projection lock the
// row is read on the lock's own transaction, never through the pool, and
// a failure of that read is returned before any write.
func TestProjectStatusReadsTheRowOnTheLock(t *testing.T) {
	f := projectionFake(t)
	f.put(doingTask(f, f.labels[7]))
	ex, rows := projector(f, rowsIn(store.StatusRunning))
	lock := &heldFlag{}
	ex.Lock, ex.Tasks = lock, poolCheckedRows{rows, lock}
	if err := ex.Execute(ctx, project("running")); err != nil {
		t.Fatal(err)
	}
	if rows.reads != 1 || rows.locked != 1 {
		t.Fatalf("pool reads %d, locked reads %d; want one of each", rows.reads, rows.locked)
	}
	f.put(doingTask(f, f.labels[7]))
	f.writes = nil
	boom := errors.New("boom")
	rows.lockedErr = boom
	if err := ex.Execute(ctx, project("running")); !errors.Is(err, boom) {
		t.Fatalf("Execute = %v, want the locked read's failure", err)
	}
	if len(f.writes) != 0 {
		t.Fatalf("writes %v, want none", f.writes)
	}
}

// TestProjectStatusWriteFailures: a refused removal stops before the add,
// and a refused label creation is returned wrapped with the label.
func TestProjectStatusWriteFailures(t *testing.T) {
	for _, tc := range []struct {
		name, refuse, msg string
		status            store.TaskStatus
		task              func(*fakeVikunja) Task
		writes            []string
	}{
		{"removal", "DELETE /tasks/5/labels/21", "", store.StatusRunning,
			func(f *fakeVikunja) Task { return doingTask(f, f.labels[7]) }, []string{"DELETE /tasks/5/labels/21"}},
		{"creation", "PUT /labels", `creating label "gordon:done": `, store.StatusDone,
			func(*fakeVikunja) Task { return Task{ID: 5, ProjectID: 3, Done: true} }, []string{"PUT /labels"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := projectionFake(t)
			f.put(tc.task(f))
			f.refuse[tc.refuse] = true
			ex, _ := projector(f, rowsIn(tc.status))
			err := ex.Execute(ctx, project(string(tc.status)))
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

// TestProjectStatusFollowsTheRow: the task row's status decides, never
// the card's labels or buckets: a started task with an open blocker whose
// row is running is projected running; a task without a row has nothing
// to project, and neither has a superseded action, both without a Vikunja
// read; a failed row read is retried.
func TestProjectStatusFollowsTheRow(t *testing.T) {
	f := projectionFake(t)
	task := doingTask(f)
	task.RelatedTasks = map[string][]Related{"blocked": {{ID: 9, Done: false}}}
	f.put(task)
	ex, rows := projector(f, rowsIn(store.StatusRunning))
	if applied, err := ex.Recover(ctx, project("running")); err != nil || applied {
		t.Fatalf("Recover(running) = %v, %v, want not applied", applied, err)
	}
	f.refuse["GET /tasks/5"] = true // a Vikunja read now fails
	for name, status := range map[string]map[int64]store.TaskStatus{"no row": {}, "superseded": rowsIn(store.StatusQueued)} {
		rows.status = status
		if applied, err := ex.Recover(ctx, project("running")); err != nil || !applied {
			t.Fatalf("%s: Recover(running) = %v, %v, want applied", name, applied, err)
		}
	}
	rows.err = errors.New("boom")
	if _, err := ex.Recover(ctx, project("running")); err == nil || err.Error() != "reading the task row: boom" {
		t.Fatalf("Recover = %v, want the row read's failure", err)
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
