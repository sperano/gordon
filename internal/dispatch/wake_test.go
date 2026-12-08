package dispatch_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// wakeID is the sample's fired wake.
const wakeID = 3

// runningLedger is ledger with the sample task's row running (its
// agent waits for its subtasks).
type runningLedger struct{ ledger }

func (runningLedger) TaskStatus(int64) string { return route.StatusRunning }

// woken is Gordon's own wake of the sample task, with its fired wake
// (wake nil: none read).
func woken(t *testing.T, task event.Task, wake *route.FiredWake) sample {
	t.Helper()
	raw, err := json.Marshal(event.Command{Key: "gordon-wake-3", Task: task.ID, Name: event.CommandWake, Wake: wakeID})
	if err != nil {
		t.Fatal(err)
	}
	d := event.Delivery{Source: event.SourceCommand, Body: raw, Headers: map[string]string{event.SyntheticHeader: "wake"}}
	return sample{d, route.State{Task: &task, Wake: wake}}
}

func firedWake() *route.FiredWake {
	return &route.FiredWake{ID: wakeID, Results: []route.WakeResult{
		{Proposal: 1, Title: "Split the parser", Mode: "do", Outcome: route.OutcomeDone, TaskID: 1700, Subtask: 1625},
		{Proposal: 2, Title: "Ask about the API", Mode: "discuss", Outcome: route.OutcomeWaiting, TaskID: 1701,
			Subtask: 1626},
		{Proposal: 3, Title: "Rewrite it all", Mode: "do", Outcome: route.OutcomeRejected},
	}}
}

// prepareWake routes and prepares s with b, returning its decision.
func prepareWake(t *testing.T, b dispatch.Builder, s sample) route.Decision {
	t.Helper()
	dec := route.Router{Config: b.Routing}.DecideAuthenticated(s.delivery, s.state, runningLedger{})
	ev, err := event.Parse(s.delivery)
	if err != nil {
		t.Fatal(err)
	}
	p := dispatch.Preparer{Builder: b, Comments: fakeComments(comments), Transcripts: &fakeTranscripts{t: sampleTranscript()}}
	p.Prepare(context.Background(), inboxID, ev, s.state, &dec)
	return dec
}

// TestWakeMatchesGolden: a wake run's Task quotes what happened to each
// subtask, on the task's branch, with the follow-up's instructions.
func TestWakeMatchesGolden(t *testing.T) {
	b := dispatch.Builder{Routing: profile.Defaults(), Config: fixture(t)}
	dec := prepareWake(t, b, woken(t, vikunjaTask(gordonID), firedWake()))
	fd := familyOf(t, dec, run.VikunjaWake)
	if fd.Outcome != route.Dispatch || len(fd.Runs) != 1 || fd.Runs[0].Task == nil {
		t.Fatalf("wake %s/%s %+v", fd.Outcome, fd.Reason, fd.Runs)
	}
	task := fd.Runs[0].Task
	matchGolden(t, task, "wake")
	if !strings.Contains(task.Spec.Prompt, route.WakeText(*firedWake())) {
		t.Errorf("prompt %q lacks the results", task.Spec.Prompt)
	}
}

// TestWakeDiscussMatchesGolden: a discuss task's wake answers
// read-only (run.VikunjaWakeDiscuss), without the task's branch, under
// the same name.
func TestWakeDiscussMatchesGolden(t *testing.T) {
	b := dispatch.Builder{Routing: profile.Defaults(), Config: fixture(t)}
	dec := prepareWake(t, b, woken(t, vikunjaTask(gordonID, "discuss"), firedWake()))
	fd := familyOf(t, dec, run.VikunjaWakeDiscuss)
	if fd.Outcome != route.Dispatch || len(fd.Runs) != 1 || fd.Runs[0].Task.Spec.Branch != "" {
		t.Fatalf("discuss wake %s/%s %+v", fd.Outcome, fd.Reason, fd.Runs)
	}
	matchGolden(t, fd.Runs[0].Task, "wake-discuss")
}

// matchGolden compares task with the golden name (written to the path
// GORDON_WRITE_WAKE_GOLDEN names a directory of, when set).
func matchGolden(t *testing.T, task *kelos.Task, name string) {
	t.Helper()
	if dir := os.Getenv("GORDON_WRITE_WAKE_GOLDEN"); dir != "" {
		raw, _ := json.MarshalIndent(task, "", "  ")
		if err := os.WriteFile(filepath.Join(dir, name+".json"), append(raw, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	diff, err := kelostest.Diff(*task, golden(t, name), gordonKeys...)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff) > 0 {
		t.Fatalf("differs from the golden Task %s at %v", name, diff)
	}
}

// TestWakeWithoutTemplate: an older dispatch configuration with no
// vikunja-wake template refuses the run loudly (its reason), still
// posts the results, and leaves the task waiting on the owner rather
// than running with no run.
func TestWakeWithoutTemplate(t *testing.T) {
	cfg := fixture(t)
	delete(cfg.Families, run.VikunjaWake)
	dec := prepareWake(t, dispatch.Builder{Routing: profile.Defaults(), Config: cfg},
		woken(t, vikunjaTask(gordonID), firedWake()))
	fd := familyOf(t, dec, run.VikunjaWake)
	if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeNoTemplate || len(fd.Runs) != 0 {
		t.Errorf("wake %s/%s, want the missing template's reject", fd.Outcome, fd.Reason)
	}
	if note := familyOf(t, dec, run.TaskCommand); len(note.Actions) != 1 {
		t.Errorf("notice family %+v, want the results", note)
	}
	if c := dec.StatusChange; c == nil || c.Status != route.StatusWaitingOnYou {
		t.Errorf("status %+v, want waiting on the owner", c)
	}
}

// TestWakeNeedsItsResults: a wake whose fired wake the state lacks is
// refused, never rendered without its results.
func TestWakeNeedsItsResults(t *testing.T) {
	b := dispatch.Builder{Routing: profile.Defaults(), Config: fixture(t)}
	other := firedWake()
	other.ID = wakeID + 1
	s := woken(t, vikunjaTask(gordonID), other)
	dec := route.Router{Config: b.Routing}.DecideAuthenticated(s.delivery, s.state, runningLedger{})
	// The router read wake 4 for a command naming 3: the store never
	// answers so, but the builder must still refuse it.
	for i := range dec.Families {
		if dec.Families[i].Family == run.VikunjaWake {
			dec.Families[i].Runs[0].Identity.Wake = wakeID
		}
	}
	ev, err := event.Parse(s.delivery)
	if err != nil {
		t.Fatal(err)
	}
	dispatch.Preparer{Builder: b}.Prepare(context.Background(), inboxID, ev, s.state, &dec)
	fd := familyOf(t, dec, run.VikunjaWake)
	if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeUnknownWake {
		t.Errorf("wake %s/%s, want the unknown wake's reject", fd.Outcome, fd.Reason)
	}
}

// familyOf is dec's family f.
func familyOf(t *testing.T, dec route.Decision, f run.Family) route.FamilyDecision {
	t.Helper()
	for _, fd := range dec.Families {
		if fd.Family == f {
			return fd
		}
	}
	t.Fatalf("no %s family in %+v", f, dec)
	return route.FamilyDecision{}
}
