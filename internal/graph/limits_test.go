package graph_test

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/limits"
	"github.com/sperano/gordon/internal/store"
)

const accountLimitsQuery = `{ accountLimits { credential runner state lastSuccessAt
  windows { type stoppedAt resetsAt resetKnown active } } }`

var limitsNow = time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)

func limitsResolver(s graph.Store) *graph.Resolver {
	return &graph.Resolver{Store: s, Routing: testRouting(), Now: func() time.Time { return limitsNow }}
}

func TestAccountLimitsAnswersEachConfiguredAccount(t *testing.T) {
	stopped := limitsNow.Add(-3 * time.Hour)
	success := limitsNow.Add(-4 * time.Hour)
	reset := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s := &graphtest.Store{Activity: []store.AccountActivity{{Credential: "claude-oauth", LastSuccess: &success,
		Stops: []store.LimitStop{{Type: "weekly", ResetsAt: strconv.FormatInt(reset.Unix(), 10), At: stopped}}}}}
	a := runResolver(t, limitsResolver(s), accountLimitsQuery)
	wantData(t, a, `{"accountLimits":[
		{"credential":"claude-oauth","runner":"claude-code","state":"LIMITED","lastSuccessAt":"2026-12-08T14:00:00Z",
		 "windows":[{"type":"weekly","stoppedAt":"2026-12-08T15:00:00Z","resetsAt":"2026-12-10T09:00:00Z",
		   "resetKnown":true,"active":true}]},
		{"credential":"codex-oauth","runner":"codex","state":"UNKNOWN","lastSuccessAt":null,"windows":[]}]}`)
	if want := limitsNow.Add(-limits.Lookback); !s.ActivitySince.Equal(want) {
		t.Errorf("read since %s, want %s", s.ActivitySince, want)
	}
}

func TestAccountLimitsUnknownResetThenInactiveAccount(t *testing.T) {
	stopped := limitsNow.Add(-3 * time.Hour)
	success := limitsNow.Add(-time.Hour)
	s := &graphtest.Store{Activity: []store.AccountActivity{{Credential: "codex-oauth", LastSuccess: &success,
		Stops: []store.LimitStop{{Type: "five_hour", At: stopped.Add(150 * time.Minute)}}}}}
	a := runResolver(t, limitsResolver(s), `{ accountLimits { credential state windows { resetsAt resetKnown active } } }`)
	wantData(t, a, `{"accountLimits":[
		{"credential":"claude-oauth","state":"UNKNOWN","windows":[]},
		{"credential":"codex-oauth","state":"LIMITED","windows":[{"resetsAt":"2026-12-08T18:30:00Z","resetKnown":false,"active":true}]}]}`)
	s.Activity[0].Stops[0].At = stopped
	s.Activity[0].Stops[0].ResetsAt = strconv.FormatInt(limitsNow.Add(time.Hour).Unix(), 10)
	a = runResolver(t, limitsResolver(s), `{ accountLimits { state windows { active } } }`)
	wantData(t, a, `{"accountLimits":[{"state":"UNKNOWN","windows":[]},{"state":"INACTIVE","windows":[{"active":false}]}]}`)
}

func TestAccountLimitsStoreFailureIsAnError(t *testing.T) {
	s := &graphtest.Store{Fail: map[string]error{"AccountActivitySince": errors.New("db down")}}
	a := runResolver(t, limitsResolver(s), `{ accountLimits { state } }`)
	wantError(t, a, "db down", "null")
}
