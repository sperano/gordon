package runcost_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/runcost"
	"github.com/sperano/gordon/internal/store"
)

func stream(uid string, ended string, attempts ...string) store.RunStreamView {
	s := store.RunStreamView{TaskUID: uid, RunName: "run-" + uid, Ended: ended,
		Run: json.RawMessage(`{"runner":"claude-code","phase":"succeeded"}`)}
	for _, a := range attempts {
		s.Attempts = append(s.Attempts, store.RunAttempt{ID: a, Body: json.RawMessage(`{}`)})
	}
	return s
}

func session(uid, attempt, usage string) store.AttemptUsage {
	return store.AttemptUsage{TaskUID: uid, Attempt: attempt, Session: json.RawMessage(usage)}
}

// summary is a run's status, cost and notes, one string per run.
func summary(t runcost.Task) []string {
	out := []string{}
	for _, r := range t.Runs {
		s := r.TaskUID + " " + string(r.Status) + " " + r.CostUSD
		for _, n := range r.Notes {
			s += " " + n
		}
		out = append(out, s)
	}
	return out
}

func TestOfSumsCompleteRunsExactly(t *testing.T) {
	got := runcost.Of(store.TaskUsageView{
		Streams: []store.RunStreamView{stream("aa", store.StreamRunFinished, "a1", "a2"), stream("bb", store.StreamRunFinished)},
		Usage: []store.AttemptUsage{
			session("aa", "a1", `{"scope":"session","inputTokens":18,"outputTokens":202,"cacheReadTokens":48384,"cacheWriteTokens":2048,"costUSD":"0.4182"}`),
			session("aa", "a2", `{"scope":"session","inputTokens":2,"outputTokens":-1,"costUSD":"0.1"}`),
			session("bb", "b1", `{"scope":"session","reasoningTokens":7,"costUSD":"0.0000001"}`),
		},
		Total: 2,
	})
	if want := []string{"aa complete 0.5182", "bb complete 0.0000001"}; !reflect.DeepEqual(summary(got), want) {
		t.Fatalf("runs = %q, want %q", summary(got), want)
	}
	if got.Status != runcost.StatusComplete || got.CostUSD != "0.5182001" || got.Omitted != 0 {
		t.Fatalf("task = %s %q omitted %d, want complete 0.5182001", got.Status, got.CostUSD, got.Omitted)
	}
	wantTokens := store.UsageTokens{Input: 20, Output: 202, CacheRead: 48384, CacheWrite: 2048, Reasoning: 7}
	if got.Tokens != wantTokens {
		t.Fatalf("task tokens = %+v, want %+v", got.Tokens, wantTokens)
	}
	r := got.Runs[0]
	if r.Runner != "claude-code" || !r.Final || r.RunName != "run-aa" || len(r.Attempts) != 2 ||
		r.Attempts[0] != (runcost.Attempt{ID: "a1", Status: runcost.StatusComplete, CostUSD: "0.4182",
			Tokens: store.UsageTokens{Input: 18, Output: 202, CacheRead: 48384, CacheWrite: 2048}, Source: runcost.SourceSession}) {
		t.Fatalf("run aa = %+v", r)
	}
}

func TestOfNeverCountsUnknownAsZero(t *testing.T) {
	got := runcost.Of(store.TaskUsageView{
		Streams: []store.RunStreamView{
			stream("aa", store.StreamRunFinished, "a1"),
			stream("bb", store.StreamRunFinished),
			stream("cc", "", "c1"),
			stream("dd", store.StreamRunFinished, "d1", "d2"),
		},
		Usage: []store.AttemptUsage{
			session("aa", "a1", `{"scope":"session","inputTokens":4096}`),
			session("cc", "c1", `{"scope":"session","costUSD":"0.25"}`),
			session("dd", "d1", `{"scope":"session","costUSD":"1.5"}`),
		},
		Total: 4,
	})
	want := []string{
		"aa unknown  cost-not-reported",
		"bb unknown  no-usage-reported",
		"cc partial 0.25 in-progress",
		"dd partial 1.5 no-usage-reported",
	}
	if !reflect.DeepEqual(summary(got), want) {
		t.Fatalf("runs = %q, want %q", summary(got), want)
	}
	if got.Status != runcost.StatusPartial || got.CostUSD != "1.75" {
		t.Fatalf("task = %s %q, want partial 1.75", got.Status, got.CostUSD)
	}
	if a := got.Runs[0].Attempts[0]; a.Status != runcost.StatusUnknown || a.Source != runcost.SourceSession ||
		a.Tokens.Input != 4096 {
		t.Fatalf("attempt without a cost = %+v", a)
	}
	if a := got.Runs[3].Attempts[1]; a != (runcost.Attempt{ID: "d2", Status: runcost.StatusUnknown, Source: runcost.SourceNone}) {
		t.Fatalf("attempt without usage = %+v", a)
	}
}

func TestOfSumsSteps(t *testing.T) {
	steps := func(uid string, n, priced int, cost string) store.AttemptUsage {
		return store.AttemptUsage{TaskUID: uid, Attempt: uid + "1", Steps: n, StepsPriced: priced, StepCost: cost,
			StepTokens: store.UsageTokens{Input: 10, Output: 1}}
	}
	dropped := stream("dd", store.StreamRunFinished)
	dropped.SourceDropped = 1
	// Gordon's own drops (past its per-stream event or byte caps) mark a step sum the same way.
	lost := stream("ee", store.StreamRunFinished)
	lost.Dropped = 2
	got := runcost.Of(store.TaskUsageView{
		Streams: []store.RunStreamView{stream("aa", store.StreamRunFinished), stream("bb", store.StreamRunFinished),
			stream("cc", store.StreamRunFinished), dropped, lost},
		Usage: []store.AttemptUsage{steps("aa", 2, 2, "0.0309"), steps("bb", 3, 1, "0.01"), steps("cc", 2, 0, ""),
			steps("dd", 1, 1, "0.5"), steps("ee", 1, 1, "0.25")},
		Total: 5,
	})
	want := []string{
		"aa complete 0.0309",
		"bb partial 0.01 cost-not-reported",
		"cc unknown  cost-not-reported",
		"dd partial 0.5 events-dropped",
		"ee partial 0.25 events-dropped",
	}
	if !reflect.DeepEqual(summary(got), want) {
		t.Fatalf("runs = %q, want %q", summary(got), want)
	}
	if a := got.Runs[0].Attempts[0]; a.Source != runcost.SourceSteps || a.Tokens != (store.UsageTokens{Input: 10, Output: 1}) {
		t.Fatalf("step attempt = %+v", a)
	}
	if got.CostUSD != "0.7909" || got.Status != runcost.StatusPartial {
		t.Fatalf("task = %s %q, want partial 0.7909", got.Status, got.CostUSD)
	}
}

func TestOfPrefersTheSessionTotalOverSteps(t *testing.T) {
	u := session("aa", "a1", `{"scope":"session","outputTokens":5,"costUSD":"2"}`)
	u.Steps, u.StepsPriced, u.StepCost = 1, 1, "9"
	got := runcost.Of(store.TaskUsageView{Streams: []store.RunStreamView{stream("aa", store.StreamRunFinished)},
		Usage: []store.AttemptUsage{u}, Total: 1})
	if a := got.Runs[0].Attempts[0]; a.Source != runcost.SourceSession || a.CostUSD != "2" || a.Tokens.Output != 5 {
		t.Fatalf("attempt = %+v, want the session's figures", a)
	}
}

func TestOfRefusesMalformedFigures(t *testing.T) {
	got := runcost.Of(store.TaskUsageView{
		Streams: []store.RunStreamView{stream("aa", store.StreamRunFinished), stream("bb", store.StreamRunFinished)},
		Usage: []store.AttemptUsage{
			session("aa", "a1", `{"scope":"session","costUSD":"1e3"}`),
			session("bb", "b1", `{"scope":"session","outputTokens":1.5,"costUSD":"1"}`),
		},
		Total: 2,
	})
	want := []string{"aa unknown  cost-not-reported", "bb unknown  no-usage-reported"}
	if !reflect.DeepEqual(summary(got), want) {
		t.Fatalf("runs = %q, want %q", summary(got), want)
	}
}

func TestOfMarksOmittedStreamsPartial(t *testing.T) {
	got := runcost.Of(store.TaskUsageView{Streams: []store.RunStreamView{stream("aa", store.StreamRunFinished)},
		Usage: []store.AttemptUsage{session("aa", "a1", `{"scope":"session","costUSD":"1"}`)}, Total: 3})
	if got.Status != runcost.StatusPartial || got.CostUSD != "1" || got.Omitted != 2 {
		t.Fatalf("task = %s %q omitted %d, want partial 1 omitted 2", got.Status, got.CostUSD, got.Omitted)
	}
}

func TestOfWithoutRuns(t *testing.T) {
	got := runcost.Of(store.TaskUsageView{})
	if got.Status != runcost.StatusUnknown || got.CostUSD != "" || len(got.Runs) != 0 {
		t.Fatalf("task without runs = %+v, want unknown with no cost", got)
	}
	run := stream("aa", store.StreamRunFinished)
	run.Run = json.RawMessage(`not json`)
	if r := runcost.Of(store.TaskUsageView{Streams: []store.RunStreamView{run}, Total: 1}).Runs[0]; r.Runner != "" {
		t.Fatalf("runner of an unreadable run = %q, want empty", r.Runner)
	}
}
