package metrics

import (
	"github.com/sperano/gordon/internal/action"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

func TestBound(t *testing.T) {
	if Bound("github", Sources) != "github" || Bound("../../etc", Sources) != Other || Bound("", Outcomes) != Other {
		t.Fatal("Bound kept a value outside its set or dropped one inside")
	}
	if Bound(None, Families()) != None || Bound("pr-review", Families()) != "pr-review" {
		t.Fatal("families set incomplete")
	}
}

func TestSetQueuesZeroesEmptyStates(t *testing.T) {
	m := New()
	m.SetQueues([]store.QueueStat{{Queue: store.QueueActions, State: store.ActionAmbiguous, Count: 3, OldestAge: time.Minute}})
	if v := testutil.ToFloat64(m.QueueDepth.WithLabelValues("actions", "ambiguous")); v != 3 {
		t.Fatalf("ambiguous depth = %v, want 3", v)
	}
	if v := testutil.ToFloat64(m.QueueOldest.WithLabelValues("actions", "ambiguous")); v != 60 {
		t.Fatalf("ambiguous age = %v, want 60", v)
	}
	m.SetQueues(nil)
	if v := testutil.ToFloat64(m.QueueDepth.WithLabelValues("actions", "ambiguous")); v != 0 {
		t.Fatalf("drained state depth = %v, want 0", v)
	}
	if v := testutil.ToFloat64(m.QueueOldest.WithLabelValues("actions", "ambiguous")); v != 0 {
		t.Fatalf("drained state age = %v, want 0", v)
	}
	m.SetQueues([]store.QueueStat{{Queue: "mystery", State: "x", Count: 9},
		{Queue: store.QueueInbox, State: "weird", Count: 2, OldestAge: time.Second},
		{Queue: store.QueueInbox, State: "odd", Count: 3, OldestAge: time.Minute}})
	if testutil.CollectAndCount(m.QueueDepth) != len(QueueStates[store.QueueInbox])+len(QueueStates[store.QueueActions]) {
		t.Fatal("unknown queue or state grew the series beyond the fixed set")
	}
	if v := testutil.ToFloat64(m.QueueDepth.WithLabelValues("inbox", Other)); v != 5 {
		t.Fatalf("unknown inbox states recorded as %v under other, want their sum 5", v)
	}
	if total := depthTotal(m); total != 5 {
		t.Fatalf("depth across all series = %v, want 5: the unknown queue's 9 must be dropped", total)
	}
	if v := testutil.ToFloat64(m.QueueOldest.WithLabelValues("inbox", Other)); v != 60 {
		t.Fatalf("unknown inbox states' age = %v, want the oldest, 60", v)
	}
	m.SetQueues(nil)
	if v := testutil.ToFloat64(m.QueueDepth.WithLabelValues("inbox", Other)); v != 0 {
		t.Fatalf("other depth = %v once the unknown states are gone, want 0", v)
	}
	if v := testutil.ToFloat64(m.QueueOldest.WithLabelValues("inbox", Other)); v != 0 {
		t.Fatalf("other age = %v once the unknown states are gone, want 0", v)
	}
}

// depthTotal sums the queue depth over every fixed series.
func depthTotal(m *Metrics) float64 {
	var total float64
	for q, states := range QueueStates {
		for _, st := range states {
			total += testutil.ToFloat64(m.QueueDepth.WithLabelValues(q, st))
		}
	}
	return total
}

// TestReadinessKindsAreLabelled: the readiness (the owner's merge-now among them), push-task, major-task,
// ask-session, set-fix-suggestions, mark-ready, close-pull-request, queue-image-build and
// cancel-image-build actions keep their own kind label
// instead of falling into Other.
func TestReadinessKindsAreLabelled(t *testing.T) {
	for _, k := range []action.Kind{action.Notify, action.MergePullRequest, action.MergeNow, action.CreatePushTask, action.CreateMajorTask,
		action.AskSession, action.SetFixSuggestions, action.MarkReady, action.ClosePullRequest,
		action.QueueImageBuild, action.CancelImageBuild} {
		if got := Bound(string(k), ActionKinds); got != string(k) {
			t.Errorf("Bound(%q) = %q", k, got)
		}
	}
}

// TestRunEndedBoundsItsLabels: a family or phase outside its fixed set
// is counted under other.
func TestRunEndedBoundsItsLabels(t *testing.T) {
	m := New()
	m.RunEnded(string(run.PRReview), "Failed")
	m.RunEnded("made-up", "Exploded")
	if v := testutil.ToFloat64(m.RunsEnded.WithLabelValues(string(run.PRReview), "Failed")); v != 1 {
		t.Errorf("pr-review Failed = %v, want 1", v)
	}
	if v := testutil.ToFloat64(m.RunsEnded.WithLabelValues(Other, Other)); v != 1 {
		t.Errorf("other other = %v, want 1", v)
	}
}
