package submit

import (
	"context"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

type fakeStepLogs struct{ logs []store.StepLog }

func (f *fakeStepLogs) RecordStepLog(_ context.Context, l store.StepLog) error {
	f.logs = append(f.logs, l)
	return nil
}

func stepTask(log string) kelos.Task {
	return kelos.Task{Status: &kelos.Status{Phase: kelos.PhaseSucceeded,
		Results: map[string]string{kelos.ResultResponse: base64.StdEncoding.EncodeToString([]byte(log))}}}
}

func TestStepLogsRecordsAStepRun(t *testing.T) {
	fake := &fakeStepLogs{}
	s := &StepLogs{Store: fake, Projects: []profile.Project{{Name: "other", ID: 1}, {Name: "hollingsworth", ID: 7}}}
	r := store.ObservedRun{Name: "step-1", Family: run.PostMergeSteps, Project: "hollingsworth", TaskID: 42}
	if err := s.Finished(context.Background(), r, stepTask("ok\n")); err != nil {
		t.Fatal(err)
	}
	want := store.StepLog{Task: 42, Project: 7, Run: "step-1", Phase: kelos.PhaseSucceeded, Log: "ok\n",
		Command: []string{"just"}}
	if !reflect.DeepEqual(fake.logs, []store.StepLog{want}) {
		t.Fatalf("recorded %+v, want [%+v]", fake.logs, want)
	}
}

// TestStepLogsTakesTheConfiguredCommandAndLogLimit: the routing file's
// command starts the line, and its log limit cuts the log.
func TestStepLogsTakesTheConfiguredCommandAndLogLimit(t *testing.T) {
	fake := &fakeStepLogs{}
	const limit = 20
	s := &StepLogs{Store: fake, Projects: []profile.Project{{Name: "hollingsworth", ID: 7}},
		Steps: profile.PostMergeSteps{Command: []string{"make"}, Limits: profile.StepLimits{MaxLogBytes: limit}}}
	r := store.ObservedRun{Name: "step-1", Family: run.PostMergeSteps, Project: "hollingsworth", TaskID: 42}
	if err := s.Finished(context.Background(), r, stepTask("first line\nsecond line\nthird line\n")); err != nil {
		t.Fatal(err)
	}
	want := store.StepLog{Task: 42, Project: 7, Run: "step-1", Phase: kelos.PhaseSucceeded,
		Log: stepLogCut + "third line\n", Command: []string{"make"}}
	if !reflect.DeepEqual(fake.logs, []store.StepLog{want}) {
		t.Fatalf("recorded %+v, want [%+v]", fake.logs, want)
	}
}

func TestStepLogsIgnoresWhatIsNotAStepOfAKnownTask(t *testing.T) {
	cases := map[string]store.ObservedRun{
		"other family":    {Family: run.TaskImplement, Project: "hollingsworth", TaskID: 42},
		"no task":         {Family: run.PostMergeSteps, Project: "hollingsworth"},
		"unknown project": {Family: run.PostMergeSteps, Project: "elsewhere", TaskID: 42},
	}
	for name, r := range cases {
		fake := &fakeStepLogs{}
		s := &StepLogs{Store: fake, Projects: []profile.Project{{Name: "hollingsworth", ID: 7}}}
		if err := s.Finished(context.Background(), r, stepTask("x")); err != nil || len(fake.logs) != 0 {
			t.Errorf("%s: %v, recorded %+v; want ignored", name, err, fake.logs)
		}
	}
}

func TestTail(t *testing.T) {
	const max = 20
	long := "first line\nsecond line\nthird line\n"
	cases := map[string]struct{ log, want string }{
		"short":       {"short log", "short log"},
		"exactly max": {strings.Repeat("a", max), strings.Repeat("a", max)},
		// The kept 14 bytes start mid-line: the partial line is dropped.
		"cut on a line": {long, stepLogCut + "third line\n"},
		"no newline":    {strings.Repeat("a", 50), stepLogCut + strings.Repeat("a", max-len(stepLogCut))},
		// The 14-byte cut falls on the second byte of an "é": the kept
		// part starts at the next rune.
		"mid-rune": {strings.Repeat("é", 25) + "a", stepLogCut + strings.Repeat("é", 6) + "a"},
	}
	for name, c := range cases {
		if got := tail(c.log, max); got != c.want {
			t.Errorf("%s: tail = %q, want %q", name, got, c.want)
		}
	}
}

// TestTailUnderTheMarker: a max not above the cut marker's length keeps
// the marker alone instead of slicing past the log's end.
func TestTailUnderTheMarker(t *testing.T) {
	for _, max := range []int{0, 1, len(stepLogCut)} {
		if got := tail("0123456789", max); got != stepLogCut {
			t.Errorf("tail(max %d) = %q, want %q", max, got, stepLogCut)
		}
	}
}

func TestTailKeepsAtMostMaxBytes(t *testing.T) {
	log := strings.Repeat("x\n", profile.MaxStepLogBytes)
	got := tail(log, profile.MaxStepLogBytes)
	if len(got) > profile.MaxStepLogBytes || !strings.HasPrefix(got, stepLogCut) || !strings.HasSuffix(got, "x\n") {
		t.Fatalf("tail is %d bytes, starts %q", len(got), got[:len(stepLogCut)+2])
	}
}

// TestVariantLimitSkipsAModelFreeRun: a run with no variant counts against
// no limit, whatever the default.
func TestVariantLimitSkipsAModelFreeRun(t *testing.T) {
	e := &Executor{Limits: dispatch.Limits{Default: 1, Variants: map[string]int{"claude-opus": 3}}}
	for variant, want := range map[string]int{"": 0, "claude-opus": 3, "other": 1} {
		if got := e.variantLimit(store.SubmitRun{Variant: variant}); got != want {
			t.Errorf("variantLimit(%q) = %d, want %d", variant, got, want)
		}
	}
	if e.checked(store.SubmitRun{Task: &kelos.Task{}}) {
		t.Error("a model-free run without a branch is checked by admission")
	}
}
