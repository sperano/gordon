package worker

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// stepsMerge is task 5's merge: its first step succeeded, its second
// waits for ArgoCD application app ("" for none).
func stepsMerge(app string) route.Steps {
	return route.Steps{Merge: &route.StepsMerge{SHA: "0123456789abcdef0123456789abcdef01234567",
		Repository: "sperano/sillage", PR: 7, Steps: []route.BoundStep{
			{Step: profile.Step{Recipe: "r"}, Position: 1,
				Run: route.StepRun{Name: "s1", Attempt: 1, Finished: true, Phase: kelos.PhaseSucceeded}},
			{Step: profile.Step{Recipe: "r", AfterApp: app}, Position: 2},
		}}}
}

// fakeSteps serves each task's steps, or fails.
type fakeSteps struct {
	steps   map[int64]route.Steps
	pending []store.StepTask
	err     error
	queued  []store.Delivery
}

func (f *fakeSteps) TaskSteps(_ context.Context, task int64) (route.Steps, error) {
	return f.steps[task], f.err
}

func (f *fakeSteps) PendingStepTasks(_ context.Context, limit int) ([]store.StepTask, error) {
	if limit != MaxStepsWaitTasks {
		return nil, errors.New("unexpected limit")
	}
	return f.pending, f.err
}

func (f *fakeSteps) Enqueue(_ context.Context, ds []store.Delivery) (int, error) {
	f.queued = append(f.queued, ds...)
	return len(ds), nil
}

// fakeSyncs answers synced for one app, recording what it was asked.
type fakeSyncs struct {
	synced bool
	err    error
	asked  []string
}

func (f *fakeSyncs) Synced(_ context.Context, app, repository, sha string) (bool, error) {
	f.asked = append(f.asked, app, repository, sha)
	return f.synced, f.err
}

func updateOf(t *testing.T, task int64) event.Event {
	t.Helper()
	d, err := store.TaskUpdate(task, 136, event.Synthetic{Requeue: "test"})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body})
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func TestStateReaderReadsStepsAndTheirSync(t *testing.T) {
	steps := &fakeSteps{steps: map[int64]route.Steps{5: stepsMerge("gordon"), 6: stepsMerge("")}}
	syncs := &fakeSyncs{synced: true}
	sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), Steps: steps, Syncs: syncs}
	st, err := sr.Read(context.Background(), updateOf(t, 5), replay.Ledger{})
	if err != nil || st.Task == nil || st.Steps == nil || st.Synced == nil || !*st.Synced {
		t.Fatalf("state %+v (%v), want the steps and the sync", st, err)
	}
	want := []string{"gordon", "sperano/sillage", "0123456789abcdef0123456789abcdef01234567"}
	if !reflect.DeepEqual(syncs.asked, want) {
		t.Errorf("asked %v, want %v", syncs.asked, want)
	}
	st, err = sr.Read(context.Background(), updateOf(t, 6), replay.Ledger{})
	if err != nil || st.Steps == nil || st.Synced != nil || len(syncs.asked) != 3 {
		t.Fatalf("no app: state %+v (%v), asked %v, want no sync read", st, err, syncs.asked)
	}
	st, err = sr.Read(context.Background(), commandOn(t, 5, event.CommandRunSteps), replay.Ledger{})
	if err != nil || st.Steps == nil || st.Synced == nil {
		t.Fatalf("run-steps: state %+v (%v), want the steps and the sync", st, err)
	}
	syncs.synced = false
	st, err = sr.Read(context.Background(), updateOf(t, 5), replay.Ledger{})
	if err != nil || st.Synced == nil || *st.Synced {
		t.Fatalf("not synced yet: state %+v (%v), want the sync read as false", st, err)
	}
	none := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks()}
	st, err = none.Read(context.Background(), updateOf(t, 5), replay.Ledger{})
	if err != nil || st.Task == nil || st.Steps != nil {
		t.Fatalf("no steps reader: state %+v (%v), want no steps", st, err)
	}
}

// TestStateReaderStepFailures: a failed steps read leaves the task
// unread; a failed or impossible sync read leaves only the sync unread.
func TestStateReaderStepFailures(t *testing.T) {
	down := errors.New("down")
	sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), Steps: &fakeSteps{err: down}}
	st, err := sr.Read(context.Background(), updateOf(t, 5), replay.Ledger{})
	if !errors.Is(err, down) || st.Task != nil || st.Steps != nil {
		t.Fatalf("steps read failure: state %+v (%v), want nothing read", st, err)
	}
	steps := &fakeSteps{steps: map[int64]route.Steps{5: stepsMerge("gordon")}}
	for name, syncs := range map[string]SyncReader{"sync read": &fakeSyncs{err: down}, "no ArgoCD reader": nil} {
		sr := StateReader{Config: profiletest.Defaults(), Tasks: commandTasks(), Steps: steps, Syncs: syncs}
		st, err := sr.Read(context.Background(), updateOf(t, 5), replay.Ledger{})
		if err == nil || st.Task == nil || st.Steps == nil || st.Synced != nil {
			t.Errorf("%s: state %+v (%v), want the steps without the sync", name, st, err)
		}
	}
}

// appSyncs answers per Application: synced, not yet, or unreadable.
type appSyncs map[string]error

var errNotSynced = errors.New("not synced")

func (a appSyncs) Synced(_ context.Context, app, _, _ string) (bool, error) {
	err, ok := a[app]
	switch {
	case !ok:
		return false, errors.New("unknown application")
	case errors.Is(err, errNotSynced):
		return false, nil
	}
	return err == nil, err
}

// failedSecond is stepsMerge(app) with its second step failed: it waits
// for the owner's go, not for a sync.
func failedSecond(app string) route.Steps {
	st := stepsMerge(app)
	st.Merge.Steps[1].Run = route.StepRun{Name: "s2", Attempt: 1, Finished: true, Phase: kelos.PhaseFailed}
	return st
}

func TestStepsWaitRequeuesTasksWhoseSyncHappened(t *testing.T) {
	steps := &fakeSteps{
		steps: map[int64]route.Steps{5: stepsMerge("synced"), 6: stepsMerge(""), 7: stepsMerge("pending"),
			8: stepsMerge("broken"), 9: stepsMerge("synced"), 10: failedSecond("synced")},
		pending: []store.StepTask{{Task: 5, Project: "sillage"}, {Task: 6, Project: "sillage"},
			{Task: 7, Project: "sillage"}, {Task: 8, Project: "sillage"}, {Task: 9, Project: "not-configured"},
			{Task: 10, Project: "sillage"}},
	}
	syncs := appSyncs{"synced": nil, "pending": errNotSynced, "broken": errors.New("forbidden")}
	now := time.Date(2026, 12, 6, 10, 7, 30, 0, time.UTC)
	var logs strings.Builder
	w := &StepsWait{Store: steps, Syncs: syncs, Config: profiletest.Defaults(), Interval: 5 * time.Minute,
		Now: func() time.Time { return now }, Log: slog.New(slog.NewTextHandler(&logs, nil))}
	if err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	slot := time.Date(2026, 12, 6, 10, 5, 0, 0, time.UTC).Unix()
	want, err := store.TaskUpdate(5, 136, event.Synthetic{Requeue: "steps-wait/5/" + strconv.FormatInt(slot, 10)})
	if err != nil {
		t.Fatal(err)
	}
	if len(steps.queued) != 1 || steps.queued[0].DeliveryKey != want.DeliveryKey {
		t.Fatalf("queued %+v, want task 5's requeue %s", steps.queued, want.DeliveryKey)
	}
	if !strings.Contains(logs.String(), "task=8 application=broken error=forbidden") {
		t.Errorf("logs %q, want the unreadable sync of task 8", logs.String())
	}
	w.Syncs = nil
	if err := w.Once(context.Background()); err != nil || len(steps.queued) != 1 {
		t.Errorf("without ArgoCD reads: queued %+v (%v), want nothing more", steps.queued, err)
	}
	steps.err = errors.New("down")
	w.Syncs = syncs
	if err := w.Once(context.Background()); !errors.Is(err, steps.err) {
		t.Errorf("a failed read: %v", err)
	}
}
