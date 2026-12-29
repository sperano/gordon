package submit

import (
	"context"
	"encoding/base64"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

const (
	planRunName    = "grdn-5-gordon-plan-abcd1234"
	planRunRequest = "web-x"
	planRunVariant = "claude-opus"
	planRunTask    = int64(5)
)

// planCall is one RecordPlanRunReply call.
type planCall struct {
	entry     store.TranscriptEntry
	request   string
	succeeded bool
}

// planStore records the calls and fails each with err.
type planStore struct {
	calls []planCall
	err   error
}

func (s *planStore) RecordPlanRunReply(_ context.Context, e store.TranscriptEntry, request string, succeeded bool) error {
	s.calls = append(s.calls, planCall{e, request, succeeded})
	return s.err
}

func planObserved() store.ObservedRun {
	return store.ObservedRun{Family: run.TaskPlan, TaskID: planRunTask, Name: planRunName,
		Variant: planRunVariant, PlanRequest: planRunRequest}
}

func planTask(phase string, results map[string]string) kelos.Task {
	return kelos.Task{Status: &kelos.Status{Phase: phase, Results: results}}
}

func encoded(s string) map[string]string {
	return map[string]string{kelos.ResultResponse: base64.StdEncoding.EncodeToString([]byte(s))}
}

func planEntry(detail, body string) store.TranscriptEntry {
	return store.TranscriptEntry{TaskID: planRunTask, Key: "plan-run/" + planRunName, Source: store.SourceGordon,
		Kind: store.KindAgentReply, Author: planRunVariant, Detail: detail, Ref: planRunName, Body: body}
}

// TestPlanRunsRecordTheReply: a finished plan run's response joins the
// thread, trimmed, and settles its request as succeeded or failed.
func TestPlanRunsRecordTheReply(t *testing.T) {
	cases := []struct {
		name string
		task kelos.Task
		want planCall
	}{
		{"succeeded", planTask(kelos.PhaseSucceeded, encoded("  the plan\n")),
			planCall{planEntry("ask", "the plan"), planRunRequest, true}},
		{"failed", planTask(kelos.PhaseFailed, encoded("it broke")),
			planCall{planEntry("ask failed", "it broke"), planRunRequest, false}},
		{"succeeded without a response", planTask(kelos.PhaseSucceeded, nil),
			planCall{planEntry("ask", "(no reply: the plan run "+planRunName+" ended succeeded)"), planRunRequest, true}},
		{"failed with a blank response", planTask(kelos.PhaseFailed, encoded(" \n ")),
			planCall{planEntry("ask failed", "(no reply: the plan run "+planRunName+" ended failed)"), planRunRequest, false}},
		{"stopped by a limit", planTask(kelos.PhaseFailed, map[string]string{kelos.ResultLimitType: "weekly"}),
			planCall{planEntry("ask failed", "(no reply: the plan run "+planRunName+" ended failed)"), planRunRequest, false}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &planStore{}
			if err := (&PlanRuns{Store: s}).Finished(context.Background(), planObserved(), c.task); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(s.calls, []planCall{c.want}) {
				t.Fatalf("calls %+v, want %+v", s.calls, []planCall{c.want})
			}
		})
	}
}

// TestPlanRunsLeaveOtherRunsAlone: only a plan run of a task with a
// planning request is recorded.
func TestPlanRunsLeaveOtherRunsAlone(t *testing.T) {
	cases := map[string]func(*store.ObservedRun){
		"another family":      func(r *store.ObservedRun) { r.Family = run.TaskImplement },
		"no task":             func(r *store.ObservedRun) { r.TaskID = 0 },
		"no planning request": func(r *store.ObservedRun) { r.PlanRequest = "" },
	}
	for name, mod := range cases {
		t.Run(name, func(t *testing.T) {
			s := &planStore{}
			r := planObserved()
			mod(&r)
			if err := (&PlanRuns{Store: s}).Finished(context.Background(), r, planTask(kelos.PhaseSucceeded, encoded("x"))); err != nil {
				t.Fatal(err)
			}
			if len(s.calls) != 0 {
				t.Fatalf("calls %+v, want none", s.calls)
			}
		})
	}
}

// TestPlanRunsReturnTheStoreError: a failed record is returned, not
// swallowed.
func TestPlanRunsReturnTheStoreError(t *testing.T) {
	boom := errors.New("database away")
	s := &planStore{err: boom}
	err := (&PlanRuns{Store: s}).Finished(context.Background(), planObserved(), planTask(kelos.PhaseSucceeded, encoded("x")))
	if !errors.Is(err, boom) {
		t.Fatalf("error %v, want %v", err, boom)
	}
}
