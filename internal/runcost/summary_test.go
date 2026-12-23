package runcost

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// finalStream is an ended stream uid with attempts ids.
func finalStream(uid string, ids ...string) store.RunStreamView {
	s := store.RunStreamView{TaskUID: uid, RunName: "run-" + uid, Ended: "run_finished"}
	for _, id := range ids {
		s.Attempts = append(s.Attempts, store.RunAttempt{ID: id})
	}
	return s
}

// TestIndexSumCountsSessionAndStepsOnce: an attempt with a session total
// counts that total, never its steps besides; a step-scope attempt sums
// its steps; streams add up, a uid the index lacks is left out, and no
// stream at all is unknown.
func TestIndexSumCountsSessionAndStepsOnce(t *testing.T) {
	x := NewIndex([]store.RunStreamView{finalStream("aa", "a1"), finalStream("bb", "b1")}, []store.AttemptUsage{
		{TaskUID: "aa", Attempt: "a1", Session: json.RawMessage(`{"inputTokens":10,"costUSD":"0.4"}`),
			Steps: 2, StepsPriced: 2, StepCost: "0.1", StepTokens: store.UsageTokens{Input: 99}},
		{TaskUID: "bb", Attempt: "b1", Steps: 2, StepsPriced: 2, StepCost: "0.0309",
			StepTokens: store.UsageTokens{Input: 3530, Output: 233}},
	})
	got := x.Sum([]string{"aa", "bb", "zz"})
	if got.Status != StatusComplete || got.CostUSD != "0.4309" || len(got.Runs) != 2 ||
		got.Tokens != (store.UsageTokens{Input: 3540, Output: 233}) {
		t.Fatalf("Sum = %s %q %+v, %d runs", got.Status, got.CostUSD, got.Tokens, len(got.Runs))
	}
	if none := x.Sum(nil); none.Status != StatusUnknown || none.CostUSD != "" || len(none.Runs) != 0 {
		t.Fatalf("Sum of nothing = %+v", none)
	}
}

// part is a task figure of one run whose attempt reported usage (from
// source) or nothing (SourceNone).
func part(status Status, cost, source string, tokens store.UsageTokens) Task {
	return Task{Status: status, CostUSD: cost, Tokens: tokens,
		Runs: []Run{{Attempts: []Attempt{{Status: status, CostUSD: cost, Source: source, Tokens: tokens}}}}}
}

func TestSummarize(t *testing.T) {
	tokens := func(in, out int64) *store.UsageTokens { return &store.UsageTokens{Input: in, Output: out} }
	unknown := Task{Status: StatusUnknown}
	cases := []struct {
		name  string
		parts []Task
		want  Summary
	}{
		{"odd count: the middle cost at the largest scale", []Task{
			part(StatusComplete, "0.4182", SourceSession, store.UsageTokens{Input: 3}),
			part(StatusComplete, "0.1", SourceSession, store.UsageTokens{Input: 1}),
			part(StatusComplete, "0.3", SourceSteps, store.UsageTokens{Output: 5}),
		}, Summary{Status: StatusComplete, Priced: 3, TotalUSD: "0.8182", MedianUSD: "0.3000", Tokens: tokens(4, 5)}},
		{"even count: the mean of the middle two, one digit more", []Task{
			part(StatusComplete, "0.02", SourceSession, store.UsageTokens{}),
			part(StatusComplete, "0.01", SourceSession, store.UsageTokens{}),
		}, Summary{Status: StatusComplete, Priced: 2, TotalUSD: "0.03", MedianUSD: "0.015", Tokens: tokens(0, 0)}},
		{"even count whose mean fits the scale", []Task{
			part(StatusComplete, "1", SourceSession, store.UsageTokens{}),
			part(StatusComplete, "3", SourceSession, store.UsageTokens{}),
		}, Summary{Status: StatusComplete, Priced: 2, TotalUSD: "4", MedianUSD: "2", Tokens: tokens(0, 0)}},
		{"a run without usage: partial, the median over the priced", []Task{
			part(StatusComplete, "0.5", SourceSession, store.UsageTokens{Input: 7}),
			unknown,
		}, Summary{Status: StatusPartial, Priced: 1, TotalUSD: "0.5", MedianUSD: "0.5", Tokens: tokens(7, 0)}},
		{"usage without cost: tokens, cost unknown", []Task{
			part(StatusUnknown, "", SourceSession, store.UsageTokens{Input: 2}),
		}, Summary{Status: StatusUnknown, Tokens: tokens(2, 0)}},
		{"no usage event: unknown, no tokens", []Task{unknown, unknown},
			Summary{Status: StatusUnknown}},
		{"no part", nil, Summary{Status: StatusUnknown}},
	}
	for _, c := range cases {
		if got := Summarize(c.parts); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Summarize = %+v (tokens %+v), want %+v (tokens %+v)", c.name, got, got.Tokens, c.want,
				c.want.Tokens)
		}
	}
}
