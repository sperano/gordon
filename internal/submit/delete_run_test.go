package submit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
)

// failedName is the failed run whose Task a restart deletes.
const failedName = "grdn-5-sillage-impl-opus"

// deleteRun is the restart's deletion of failedName, generation 41.
var deleteRun = action.New(action.DeleteRunTask, action.KelosTask(route.KelosNamespace, failedName), "41")

// runTaskEnv is a Kelos server holding failedName of generation inbox
// in phase (none when inbox is ""), and the deleter on it.
func runTaskEnv(t *testing.T, inbox, phase string) (*kelostest.Server, *RunTaskDeleter) {
	t.Helper()
	srv := kelostest.New(route.KelosNamespace)
	t.Cleanup(srv.Close)
	if inbox != "" {
		srv.Put(kelos.Task{Metadata: kelos.Metadata{Name: failedName,
			Annotations: map[string]string{dispatch.InboxAnnotation: inbox}},
			Spec: kelos.Spec{Prompt: "x"}, Status: &kelos.Status{Phase: phase}})
	}
	return srv, &RunTaskDeleter{Kelos: &kelos.Client{BaseURL: srv.URL, Namespace: route.KelosNamespace, HTTP: srv.Client()}}
}

// TestRunTaskDeleterDeletesTheFailedTask: the failed Task of the
// action's generation is deleted, and the deletion is then recovered as
// applied; a Task already gone is done, deleting nothing.
func TestRunTaskDeleterDeletesTheFailedTask(t *testing.T) {
	srv, d := runTaskEnv(t, "41", kelos.PhaseFailed)
	ctx := context.Background()
	if applied, err := d.Recover(ctx, deleteRun); applied || err != nil {
		t.Fatalf("recover before: %v, %v", applied, err)
	}
	if err := d.Execute(ctx, deleteRun); err != nil {
		t.Fatal(err)
	}
	if got := srv.Deletes(); !slices.Equal(got, []string{failedName}) {
		t.Errorf("deletes %v", got)
	}
	if applied, err := d.Recover(ctx, deleteRun); !applied || err != nil {
		t.Errorf("recover after: %v, %v", applied, err)
	}
	if err := d.Execute(ctx, deleteRun); err != nil || len(srv.Deletes()) != 1 {
		t.Errorf("again: %v, deletes %v", err, srv.Deletes())
	}
}

// TestRunTaskDeleterLeavesOtherTasks: a Task of another generation under
// the name is left alone (done, recovered as applied); one of the
// generation that has not finished is refused for good.
func TestRunTaskDeleterLeavesOtherTasks(t *testing.T) {
	ctx := context.Background()
	srv, d := runTaskEnv(t, "52", kelos.PhaseRunning)
	if err := d.Execute(ctx, deleteRun); err != nil || len(srv.Deletes()) != 0 {
		t.Errorf("another generation: %v, deletes %v", err, srv.Deletes())
	}
	if applied, err := d.Recover(ctx, deleteRun); !applied || err != nil {
		t.Errorf("another generation recovered: %v, %v", applied, err)
	}
	srv, d = runTaskEnv(t, "41", kelos.PhaseRunning)
	err := d.Execute(ctx, deleteRun)
	if !outcome.IsPermanent(err) || !errors.Is(err, errRunTaskLive) || len(srv.Deletes()) != 0 {
		t.Errorf("a live Task: %v, deletes %v", err, srv.Deletes())
	}
}

// TestRunTaskDeleterMalformed: an action that names no Kelos Task or
// generation is refused for good.
func TestRunTaskDeleterMalformed(t *testing.T) {
	_, d := runTaskEnv(t, "", "")
	for _, a := range []action.Action{
		action.New(action.DeleteRunTask, action.Task(5), "41"),
		action.New(action.DeleteRunTask, action.KelosTask(route.KelosNamespace, failedName), ""),
		action.New(action.DeleteRunTask, action.KelosTask(route.KelosNamespace, "a/b"), "41"),
		action.New(action.CancelRun, action.KelosTask(route.KelosNamespace, failedName), "41"),
	} {
		if err := d.Execute(context.Background(), a); !outcome.IsPermanent(err) {
			t.Errorf("%s: %v, want permanent", a.Key, err)
		}
		if _, err := d.Recover(context.Background(), a); !outcome.IsPermanent(err) {
			t.Errorf("recover %s: %v, want permanent", a.Key, err)
		}
	}
}

// getStatus is a Kelos API whose reads fail with an HTTP status.
type getStatus struct {
	Deleter
	status int
}

func (g getStatus) Get(context.Context, string) (kelos.Task, json.RawMessage, error) {
	return kelos.Task{}, nil, &kelos.Error{Op: "get", Status: g.status}
}

// TestRunTaskDeleterReadFailures: a read the API refuses (RBAC) is
// refused for good, a server error retried; neither deletes.
func TestRunTaskDeleterReadFailures(t *testing.T) {
	for _, c := range []struct {
		status    int
		permanent bool
	}{{http.StatusForbidden, true}, {http.StatusInternalServerError, false}} {
		status, permanent := c.status, c.permanent
		srv, d := runTaskEnv(t, "41", kelos.PhaseFailed)
		d.Kelos = getStatus{Deleter: d.Kelos, status: status}
		err := d.Execute(context.Background(), deleteRun)
		if err == nil || outcome.IsPermanent(err) != permanent || len(srv.Deletes()) != 0 {
			t.Errorf("HTTP %d: %v, want permanent %v; deletes %v", status, err, permanent, srv.Deletes())
		}
	}
}

// deleteStatus is a Kelos API whose deletes fail with an HTTP status.
type deleteStatus struct {
	Deleter
	status int
}

func (d deleteStatus) Delete(context.Context, string, string) error {
	return &kelos.Error{Op: "delete", Status: d.status}
}

// TestRunTaskDeleterDeleteFailures: a Task gone while it was deleted is
// done; one recreated since the read (a UID conflict) is read again; a
// refused delete is refused for good, a server error retried.
func TestRunTaskDeleterDeleteFailures(t *testing.T) {
	for _, c := range []struct {
		status        int
		ok, permanent bool
	}{
		{http.StatusNotFound, true, false},
		{http.StatusConflict, false, false},
		{http.StatusForbidden, false, true},
		{http.StatusInternalServerError, false, false},
	} {
		_, d := runTaskEnv(t, "41", kelos.PhaseFailed)
		d.Kelos = deleteStatus{Deleter: d.Kelos, status: c.status}
		err := d.Execute(context.Background(), deleteRun)
		if (err == nil) != c.ok || outcome.IsPermanent(err) != c.permanent {
			t.Errorf("HTTP %d: %v, want done %v, permanent %v", c.status, err, c.ok, c.permanent)
		}
	}
}

// recreateBeforeDelete is a Kelos API on which a Task of the name is
// created again, with a new UID, between the deleter's read and its
// delete.
type recreateBeforeDelete struct {
	Deleter
	srv *kelostest.Server
}

func (r recreateBeforeDelete) Delete(ctx context.Context, name, uid string) error {
	r.srv.Put(kelos.Task{Metadata: kelos.Metadata{Name: name}, Spec: kelos.Spec{Prompt: "recreated"},
		Status: &kelos.Status{Phase: kelos.PhaseRunning}})
	return r.Deleter.Delete(ctx, name, uid)
}

// TestRunTaskDeleterDeletesByUID: the delete carries the UID it read, so
// a Task created again under the name since the read survives it and the
// deletion is retried as a conflict.
func TestRunTaskDeleterDeletesByUID(t *testing.T) {
	srv, d := runTaskEnv(t, "41", kelos.PhaseFailed)
	d.Kelos = recreateBeforeDelete{Deleter: d.Kelos, srv: srv}
	err := d.Execute(context.Background(), deleteRun)
	if !kelos.IsConflict(err) || outcome.IsPermanent(err) || len(srv.Deletes()) != 0 {
		t.Fatalf("%v, deletes %v; want a retried conflict and no delete", err, srv.Deletes())
	}
	if got, ok := srv.Task(failedName); !ok || got.Spec.Prompt != "recreated" {
		t.Errorf("recreated Task %+v, present %v; want it kept", got, ok)
	}
}
