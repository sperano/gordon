package buildrun

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/sperano/gordon/internal/buildtask"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// stubTasks answers each call with its configured outcome.
type stubTasks struct {
	createErr, getErr, deleteErr error
	got                          kelos.Task
	deletedUID                   string
}

func (s *stubTasks) CreateObject(context.Context, map[string]any) (kelos.Task, error) {
	return kelos.Task{}, s.createErr
}

func (s *stubTasks) Get(context.Context, string) (kelos.Task, json.RawMessage, error) {
	return s.got, nil, s.getErr
}

func (s *stubTasks) Delete(_ context.Context, _, uid string) error {
	s.deletedUID = uid
	return s.deleteErr
}

func apiError(status int, reason string) error {
	return &kelos.Error{Op: "x", Status: status, Reason: reason, Sent: true}
}

// TestAdoptOfATaskGoneMeanwhileIsRetried: a Task deleted between the
// create's AlreadyExists and the read is created again on the retry.
func TestAdoptOfATaskGoneMeanwhileIsRetried(t *testing.T) {
	api := &stubTasks{createErr: apiError(http.StatusConflict, kelos.ReasonAlreadyExists),
		getErr: apiError(http.StatusNotFound, kelos.ReasonNotFound)}
	err := Creator{Builds: newBuilds(runningBuild("m1", 1)), Kelos: api, Template: testTemplateOf(t)}.
		Execute(context.Background(), createOf("m1", 1, testName))
	if err == nil || outcome.IsPermanent(err) || outcome.IsAmbiguous(err) {
		t.Fatalf("Execute = %v, want a plain retry", err)
	}
}

// TestAdoptReadRefusedIsPermanent: a read the API server refuses (403)
// cannot be fixed by retrying.
func TestAdoptReadRefusedIsPermanent(t *testing.T) {
	api := &stubTasks{createErr: apiError(http.StatusConflict, kelos.ReasonAlreadyExists),
		getErr: apiError(http.StatusForbidden, "Forbidden")}
	err := Creator{Builds: newBuilds(runningBuild("m1", 1)), Kelos: api, Template: testTemplateOf(t)}.
		Execute(context.Background(), createOf("m1", 1, testName))
	if !outcome.IsPermanent(err) {
		t.Fatalf("Execute = %v, want permanent", err)
	}
}

// TestDeleterDeletesTheTaskItRead: the delete is conditional on the UID
// read, and a Conflict (recreated since) is retried, never forced.
func TestDeleterDeletesTheTaskItRead(t *testing.T) {
	cancelled := runningBuild("m1", 1)
	cancelled.State = store.BuildCancelled
	task := ownedTask(testName, buildtask.Owner{BuildID: "m1", Attempt: 1})
	task.Metadata.UID = "uid-7"
	api := &stubTasks{got: task, deleteErr: apiError(http.StatusConflict, "Conflict")}
	err := Deleter{Builds: newBuilds(cancelled), Kelos: api}.Execute(context.Background(), deleteOf("m1", 1, testName))
	if api.deletedUID != "uid-7" {
		t.Fatalf("deleted with UID %q, want uid-7", api.deletedUID)
	}
	if err == nil || outcome.IsPermanent(err) || outcome.IsAmbiguous(err) || !kelos.IsConflict(err) {
		t.Fatalf("Execute = %v, want a plain retry of the conflict", err)
	}
	api.deleteErr = apiError(http.StatusInternalServerError, "InternalError")
	if err := (Deleter{Builds: newBuilds(cancelled), Kelos: api}).Execute(context.Background(), deleteOf("m1", 1, testName)); !outcome.IsAmbiguous(err) {
		t.Fatalf("Execute = %v, want ambiguous", err)
	}
	api.getErr = apiError(http.StatusForbidden, "Forbidden")
	if err := (Deleter{Builds: newBuilds(cancelled), Kelos: api}).Execute(context.Background(), deleteOf("m1", 1, testName)); !outcome.IsPermanent(err) {
		t.Fatalf("Execute = %v, want permanent", err)
	}
}

// TestRecoverReadErrorsLeaveTheOutcomeUnknown: a failed read is returned,
// so the action stays ambiguous.
func TestRecoverReadErrorsLeaveTheOutcomeUnknown(t *testing.T) {
	api := &stubTasks{getErr: apiError(http.StatusServiceUnavailable, "ServiceUnavailable")}
	if applied, err := (Creator{Kelos: api}).Recover(context.Background(), createOf("m1", 1, testName)); applied || err == nil {
		t.Fatalf("Creator.Recover = %v, %v; want an error", applied, err)
	}
	if applied, err := (Deleter{Kelos: api}).Recover(context.Background(), deleteOf("m1", 1, testName)); applied || err == nil {
		t.Fatalf("Deleter.Recover = %v, %v; want an error", applied, err)
	}
}
