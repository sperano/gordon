package buildrun

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/buildtask"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/store"
)

// The observer's clock and the template's deadline.
var observeNow = time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

const observeDeadline = time.Hour

// testFlightDeadline is the TestFlight uploads' deadline, shorter than
// the images'.
const testFlightDeadline = 40 * time.Minute

type observeEnv struct {
	srv       *kelostest.Server
	builds    *fakeBuilds
	queue     *fakeQueue
	completer *fakeCompleter
	log       *bytes.Buffer
	obs       *Observer
}

func newObserveEnv(t *testing.T, builds ...store.ImageBuild) *observeEnv {
	t.Helper()
	srv, k := kelosClient(t)
	e := &observeEnv{srv: srv, builds: newBuilds(builds...), queue: &fakeQueue{states: map[string]string{}},
		completer: &fakeCompleter{}, log: &bytes.Buffer{}}
	e.obs = &Observer{Builds: e.builds, Actions: e.queue, Kelos: k, Completer: e.completer,
		Runner: Runner{Queue: e.queue, Namespace: testNamespace},
		Deadlines: map[store.BuildArtifact]time.Duration{store.BuildArtifactImage: observeDeadline,
			store.BuildArtifactTestFlight: testFlightDeadline},
		Now: func() time.Time { return observeNow }, Log: slog.New(slog.NewTextHandler(e.log, nil))}
	return e
}

// recorded is a running build of attempt 1 whose start recorded its
// Task, started at started.
func recorded(id string, started time.Time) store.ImageBuild {
	b := runningBuild(id, 1)
	b.TaskName, b.StartedAt = mustName(b), &started
	return b
}

func mustName(b store.ImageBuild) string {
	name, err := buildtask.TaskName(b)
	if err != nil {
		panic(err)
	}
	return name
}

// putTask stores b's Task, created at created, in phase with result.
func (e *observeEnv) putTask(b store.ImageBuild, created time.Time, phase, result string) {
	t := ownedTask(mustName(b), buildtask.Owner{BuildID: b.ID, Attempt: attempt(b)})
	t.Metadata.CreationTimestamp = created.Format(time.RFC3339)
	t.Status = &kelos.Status{Phase: phase}
	if result != "" {
		t.Status.Results = map[string]string{buildtask.ResultKey: result}
	}
	e.srv.Put(t)
}

func (e *observeEnv) creation(b store.ImageBuild, state string) {
	e.queue.states[e.obs.Runner.Create(b, mustName(b)).Key] = state
}

func (e *observeEnv) once(t *testing.T) {
	t.Helper()
	if err := e.obs.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestObserverReportsAnEndedTask(t *testing.T) {
	b := recorded("m1", observeNow.Add(-time.Minute))
	e := newObserveEnv(t, b)
	e.putTask(b, observeNow.Add(-time.Minute), kelos.PhaseSucceeded, `{"status":"succeeded","reason":"pinned"}`)
	e.once(t)
	got := e.completer.results["m1"]
	if got.Status != buildqueue.StatusSucceeded || got.Reason != "pinned" || got.TaskName != b.TaskName ||
		string(got.Detail) != `{"status":"succeeded","reason":"pinned"}` {
		t.Fatalf("reported %+v", got)
	}
	if !strings.Contains(e.log.String(), `msg="image build ended" build=m1 attempt=1 status=succeeded reason=pinned`) {
		t.Fatalf("log = %q", e.log.String())
	}
	if len(e.queue.keys()) != 0 {
		t.Fatalf("queued %v", e.queue.keys())
	}
}

// TestObserverReportsTheTaskOfAStartNotRecordedYet: a row without a Task
// name reports with none, so Completed takes it.
func TestObserverReportsTheTaskOfAStartNotRecordedYet(t *testing.T) {
	b := runningBuild("m1", 1)
	b.StartedAt = ptrTime(observeNow.Add(-time.Hour))
	e := newObserveEnv(t, b)
	e.putTask(b, observeNow.Add(-time.Minute), kelos.PhaseFailed, `{"status":"failed","error":"boom"}`)
	e.once(t)
	if got := e.completer.results["m1"]; got.Status != buildqueue.StatusFailed || got.Reason != "boom" || got.TaskName != "" {
		t.Fatalf("reported %+v", got)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

func TestObserverLeavesARunningTaskBeforeItsDeadline(t *testing.T) {
	b := recorded("m1", observeNow.Add(-time.Hour))
	e := newObserveEnv(t, b)
	// Exactly the deadline plus the grace: not past it.
	e.putTask(b, observeNow.Add(-observeDeadline-buildtask.TaskGrace), kelos.PhaseRunning, "")
	e.once(t)
	if len(e.completer.ids) != 0 || len(e.queue.keys()) != 0 {
		t.Fatalf("reported %v, queued %v", e.completer.ids, e.queue.keys())
	}
}

// TestObserverTakesTheDeadlineOfTheBuildsArtifact: a TestFlight upload
// past its own template's deadline fails, though under the images'.
func TestObserverTakesTheDeadlineOfTheBuildsArtifact(t *testing.T) {
	upload := recorded("t1", observeNow.Add(-2*time.Hour))
	upload.Artifact = store.BuildArtifactTestFlight
	e := newObserveEnv(t, upload)
	e.putTask(upload, observeNow.Add(-testFlightDeadline-buildtask.TaskGrace-time.Second), kelos.PhaseRunning, "")
	e.once(t)
	if got := e.completer.results["t1"]; got.Status != buildqueue.StatusFailed || got.Reason != buildtask.ReasonDeadline {
		t.Fatalf("reported %+v, want the deadline failure", got)
	}
}

// TestObserverLeavesATaskOfAnArtifactWithoutDeadline running: its
// template was removed, so only the Task's end or loss ends the build.
func TestObserverLeavesATaskOfAnArtifactWithoutDeadline(t *testing.T) {
	upload := recorded("t1", observeNow.Add(-48*time.Hour))
	upload.Artifact = store.BuildArtifactTestFlight
	e := newObserveEnv(t, upload)
	delete(e.obs.Deadlines, store.BuildArtifactTestFlight)
	e.putTask(upload, observeNow.Add(-24*time.Hour), kelos.PhaseRunning, "")
	e.once(t)
	if len(e.completer.ids) != 0 || len(e.queue.keys()) != 0 {
		t.Fatalf("reported %v, queued %v", e.completer.ids, e.queue.keys())
	}
}

// TestObserverFailsATaskPastItsDeadline and deletes it.
func TestObserverFailsATaskPastItsDeadline(t *testing.T) {
	b := recorded("m1", observeNow.Add(-2*time.Hour))
	e := newObserveEnv(t, b)
	e.putTask(b, observeNow.Add(-observeDeadline-buildtask.TaskGrace-time.Second), kelos.PhaseRunning, "")
	e.once(t)
	if got := e.completer.results["m1"]; got.Status != buildqueue.StatusFailed || got.Reason != buildtask.ReasonDeadline ||
		got.TaskName != b.TaskName {
		t.Fatalf("reported %+v", got)
	}
	want := []string{"delete-build-task:kelos/kelos-agents/" + b.TaskName + ":m1:1"}
	if !slices.Equal(e.queue.keys(), want) {
		t.Fatalf("queued %v, want %v", e.queue.keys(), want)
	}
}

// TestObserverIgnoresAnUnreadableCreationTime: no deadline without a
// creation time.
func TestObserverIgnoresAnUnreadableCreationTime(t *testing.T) {
	b := recorded("m1", observeNow.Add(-48*time.Hour))
	e := newObserveEnv(t, b)
	task := ownedTask(b.TaskName, buildtask.Owner{BuildID: "m1", Attempt: 1})
	task.Status = &kelos.Status{Phase: kelos.PhaseRunning}
	e.srv.Put(task)
	e.once(t)
	if len(e.completer.ids) != 0 {
		t.Fatalf("reported %v", e.completer.ids)
	}
}

// TestObserverOfAMissingTask: a Task whose creation is still under way
// is waited for; one whose creation settled, or with no creation past
// the start's grace, is lost.
func TestObserverOfAMissingTask(t *testing.T) {
	unnamed := func(started time.Time) store.ImageBuild {
		b := runningBuild("m1", 1)
		b.StartedAt = &started
		return b
	}
	for name, tc := range map[string]struct {
		build    store.ImageBuild
		creation string
		lost     bool
	}{
		"creation pending":            {recorded("m1", observeNow), store.ActionPending, false},
		"creation running":            {recorded("m1", observeNow), store.ActionRunning, false},
		"creation ambiguous":          {recorded("m1", observeNow), store.ActionAmbiguous, false},
		"creation done":               {recorded("m1", observeNow), store.ActionDone, true},
		"creation dead-lettered":      {recorded("m1", observeNow), store.ActionFailed, true},
		"creation cancelled":          {recorded("m1", observeNow), store.ActionCancelled, true},
		"no creation, named":          {recorded("m1", observeNow), "", true},
		"no creation, starting":       {unnamed(observeNow.Add(-StartGrace + time.Second)), "", false},
		"no creation, past the grace": {unnamed(observeNow.Add(-StartGrace)), "", true},
		"no creation, no start time":  {runningBuild("m1", 1), "", true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newObserveEnv(t, tc.build)
			if tc.creation != "" {
				e.creation(tc.build, tc.creation)
			}
			e.once(t)
			got, reported := e.completer.results["m1"]
			if reported != tc.lost {
				t.Fatalf("reported %v (%+v), want %v", reported, got, tc.lost)
			}
			if tc.lost && (got.Status != buildqueue.StatusFailed || got.Reason != buildqueue.ReasonTaskLost ||
				got.TaskName != tc.build.TaskName) {
				t.Fatalf("reported %+v, want lost", got)
			}
		})
	}
}

// TestObserverMatchesTheTaskByNameAndLabels: a Task with the build's
// labels under another name is not its Task.
func TestObserverMatchesTheTaskByNameAndLabels(t *testing.T) {
	b := recorded("m1", observeNow)
	e := newObserveEnv(t, b)
	e.creation(b, store.ActionDone)
	other := ownedTask("img-other", buildtask.Owner{BuildID: "m1", Attempt: 1})
	other.Status = &kelos.Status{Phase: kelos.PhaseSucceeded}
	e.srv.Put(other)
	e.once(t)
	if got := e.completer.results["m1"]; got.Reason != buildqueue.ReasonTaskLost {
		t.Fatalf("reported %+v, want lost", got)
	}
}

// TestObserverIsNotShadowedByASecondLabelledTask: a Task listed after
// the build's own, with its labels under another name, does not hide it.
func TestObserverIsNotShadowedByASecondLabelledTask(t *testing.T) {
	b := recorded("m1", observeNow)
	e := newObserveEnv(t, b)
	e.creation(b, store.ActionDone)
	e.putTask(b, observeNow, kelos.PhaseSucceeded, `{"status":"succeeded","reason":"pinned"}`)
	shadow := ownedTask("zz-shadow", buildtask.Owner{BuildID: "m1", Attempt: 1})
	shadow.Status = &kelos.Status{Phase: kelos.PhaseRunning}
	e.srv.Put(shadow)
	e.once(t)
	if got := e.completer.results["m1"]; got.Status != buildqueue.StatusSucceeded || got.Reason != "pinned" {
		t.Fatalf("reported %+v, want the build's own result", got)
	}
}

// TestObserverMatchesTheLabelsOfTheNamedTask: a Task of the build's name
// whose labels name another attempt is not its Task.
func TestObserverMatchesTheLabelsOfTheNamedTask(t *testing.T) {
	b := recorded("m1", observeNow)
	e := newObserveEnv(t, b)
	e.creation(b, store.ActionDone)
	stale := ownedTask(b.TaskName, buildtask.Owner{BuildID: "m1", Attempt: 2})
	stale.Status = &kelos.Status{Phase: kelos.PhaseSucceeded}
	e.srv.Put(stale)
	e.once(t)
	if got := e.completer.results["m1"]; got.Reason != buildqueue.ReasonTaskLost {
		t.Fatalf("reported %+v, want lost", got)
	}
}

// TestObserverReportsAFinishedTaskPastItsDeadline: an ended Task reports
// its result, however old, and is not deleted.
func TestObserverReportsAFinishedTaskPastItsDeadline(t *testing.T) {
	b := recorded("m1", observeNow.Add(-3*time.Hour))
	e := newObserveEnv(t, b)
	e.putTask(b, observeNow.Add(-observeDeadline-buildtask.TaskGrace-time.Hour), kelos.PhaseSucceeded,
		`{"status":"succeeded","reason":"pinned"}`)
	e.once(t)
	if got := e.completer.results["m1"]; got.Status != buildqueue.StatusSucceeded || got.Reason != "pinned" {
		t.Fatalf("reported %+v, want the parsed result", got)
	}
	if len(e.queue.keys()) != 0 {
		t.Fatalf("queued %v", e.queue.keys())
	}
}

// TestObserverTakesABuildThatMovedOnAsNoError: Completed's ErrNotRunning
// (reported by another worker, cancelled) is no failure and logs no end.
func TestObserverTakesABuildThatMovedOnAsNoError(t *testing.T) {
	b := recorded("m1", observeNow)
	e := newObserveEnv(t, b)
	e.putTask(b, observeNow, kelos.PhaseSucceeded, `{"status":"succeeded"}`)
	e.completer.err = buildqueue.ErrNotRunning
	e.once(t)
	if strings.Contains(e.log.String(), "image build ended") {
		t.Fatalf("log = %q", e.log.String())
	}
}

func TestObserverDeletesARunningTaskNoBuildRuns(t *testing.T) {
	cancelled := recorded("m1", observeNow)
	cancelled.State = store.BuildCancelled
	retried := recorded("m2", observeNow)
	retried.Attempt, retried.State = 2, store.BuildQueued
	e := newObserveEnv(t, cancelled, retried)
	e.putTask(cancelled, observeNow, kelos.PhaseRunning, "")
	attempt1 := retried
	attempt1.Attempt = 1
	e.putTask(attempt1, observeNow, kelos.PhasePending, "")
	gone := runningBuild("m3", 1)
	e.putTask(gone, observeNow, "", "")
	// An ended Task of a finished build stays for its TTL.
	finished := recorded("m4", observeNow)
	finished.State = store.BuildSucceeded
	e.builds.rows["m4"] = finished
	e.putTask(finished, observeNow, kelos.PhaseSucceeded, `{"status":"succeeded"}`)
	e.once(t)
	want := []string{
		"delete-build-task:kelos/kelos-agents/" + mustName(cancelled) + ":m1:1",
		"delete-build-task:kelos/kelos-agents/" + mustName(attempt1) + ":m2:1",
		"delete-build-task:kelos/kelos-agents/" + mustName(gone) + ":m3:1",
	}
	if !slices.Equal(e.queue.keys(), want) {
		t.Fatalf("queued %v, want %v", e.queue.keys(), want)
	}
	if len(e.completer.ids) != 0 {
		t.Fatalf("reported %v", e.completer.ids)
	}
}

// TestObserverKeepsATaskOfAnActiveAttempt: a Task no running build
// follows is read against its build again before any deletion, and kept
// while the build is still active at its attempt (put back to queued, or
// claimed after the builds were read).
func TestObserverKeepsATaskOfAnActiveAttempt(t *testing.T) {
	queued := runningBuild("m1", 1)
	queued.State = store.BuildQueued
	e := newObserveEnv(t, queued)
	e.putTask(queued, observeNow, kelos.PhaseRunning, "")
	e.once(t)
	if len(e.queue.keys()) != 0 {
		t.Fatalf("queued %v", e.queue.keys())
	}
}

func TestObserverErrors(t *testing.T) {
	b := recorded("m1", observeNow)
	t.Run("builds", func(t *testing.T) {
		e := newObserveEnv(t, b)
		e.builds.listErr = errBoom
		if err := e.obs.Once(context.Background()); !errors.Is(err, errBoom) || err.Error() != "list builds: boom" {
			t.Fatalf("Once = %v", err)
		}
	})
	t.Run("creations", func(t *testing.T) {
		e := newObserveEnv(t, b)
		e.queue.statesErr = errBoom
		if err := e.obs.Once(context.Background()); !errors.Is(err, errBoom) || err.Error() != "read build task creations: boom" {
			t.Fatalf("Once = %v", err)
		}
	})
	t.Run("tasks", func(t *testing.T) {
		e := newObserveEnv(t, b)
		e.srv.Close()
		if err := e.obs.Once(context.Background()); err == nil || !strings.HasPrefix(err.Error(), "list build tasks: ") {
			t.Fatalf("Once = %v", err)
		}
	})
	t.Run("report", func(t *testing.T) {
		e := newObserveEnv(t, b)
		e.putTask(b, observeNow, kelos.PhaseSucceeded, `{"status":"succeeded"}`)
		e.completer.err = errBoom
		if err := e.obs.Once(context.Background()); !errors.Is(err, errBoom) || err.Error() != "build m1: boom" {
			t.Fatalf("Once = %v", err)
		}
	})
	t.Run("deadline deletion", func(t *testing.T) {
		e := newObserveEnv(t, b)
		e.putTask(b, observeNow.Add(-2*observeDeadline-buildtask.TaskGrace), kelos.PhaseRunning, "")
		e.queue.err = errBoom
		err := e.obs.Once(context.Background())
		if !errors.Is(err, errBoom) || err.Error() != "build m1: queue the deletion of "+b.TaskName+": boom" {
			t.Fatalf("Once = %v", err)
		}
		if got := e.completer.results["m1"]; got.Reason != buildtask.ReasonDeadline {
			t.Fatalf("reported %+v, want the deadline first", got)
		}
	})
	t.Run("orphan read", func(t *testing.T) {
		e := newObserveEnv(t)
		e.putTask(b, observeNow, kelos.PhaseRunning, "")
		e.builds.err = errBoom
		if err := e.obs.Once(context.Background()); !errors.Is(err, errBoom) || err.Error() != "task "+b.TaskName+": boom" {
			t.Fatalf("Once = %v", err)
		}
	})
}

// TestObserverWithNoRunningBuild reads no creation.
func TestObserverWithNoRunningBuild(t *testing.T) {
	e := newObserveEnv(t)
	e.queue.statesErr = errBoom
	e.once(t)
}
