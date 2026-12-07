// Package runcost sums what a task's runs cost, from the usage their
// runners reported in Gordon's stored run streams (nextgen Gordon M3.8,
// Sillage's cost view folded in as a local query). The figures are the
// runners' own (Claude Code's total_cost_usd, OpenCode's estimate); a
// runner that reports none (Codex) leaves the cost unknown, never $0.
package runcost

import (
	"encoding/json"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/store"
)

// Status says how much of a figure is known.
type Status string

// The statuses: every part known; a lower bound (some part unknown or
// still to come); nothing known.
const (
	StatusComplete Status = "complete"
	StatusPartial  Status = "partial"
	StatusUnknown  Status = "unknown"
)

// Notes say why a run's figure is not complete, in this order.
const (
	// NoteInProgress: the run's stream is still followed; more may come.
	NoteInProgress = "in-progress"
	// NoteNoUsage: an attempt reported no usage (or none is stored).
	NoteNoUsage = "no-usage-reported"
	// NoteNoCost: an attempt reported usage but no cost.
	NoteNoCost = "cost-not-reported"
	// NoteEventsDropped: an attempt summed from steps lost some of its
	// events (Gordon's caps or Lucarne's): the sum is a lower bound.
	NoteEventsDropped = "events-dropped"
)

// Sources of an attempt's figures.
const (
	SourceSession = store.UsageScopeSession
	SourceSteps   = store.UsageScopeStep
	SourceNone    = ""
)

// Attempt is one attempt's (one pod's) figures.
type Attempt struct {
	ID     string
	Status Status
	// CostUSD is a decimal string, "" when unknown.
	CostUSD string
	Tokens  store.UsageTokens
	// Source is where the figures come from: the attempt's last session
	// usage (a running total), the sum of its step usage, or nothing.
	Source string
}

// Run is one run stream's figures: the sum of its attempts.
type Run struct {
	TaskUID string
	RunName string
	// Runner is the run's runner kind as Lucarne gave it, "" before.
	Runner string
	// Final reports a stream that ended: no more usage will come.
	Final    bool
	Status   Status
	CostUSD  string
	Tokens   store.UsageTokens
	Notes    []string
	Attempts []Attempt
	Stream   store.RunStreamView
}

// Task is a task's figures: the sum of its runs.
type Task struct {
	Status  Status
	CostUSD string
	Tokens  store.UsageTokens
	// Omitted counts the task's older streams left out of the read.
	Omitted int
	Runs    []Run
}

// decimal is the form a costUSD must have to be summed.
var decimal = regexp.MustCompile(`^[0-9]{1,15}(\.[0-9]{1,20})?$`)

// usage is the part of Lucarne's Usage a session event gives.
type usage struct {
	InputTokens      *int64  `json:"inputTokens"`
	OutputTokens     *int64  `json:"outputTokens"`
	CacheReadTokens  *int64  `json:"cacheReadTokens"`
	CacheWriteTokens *int64  `json:"cacheWriteTokens"`
	ReasoningTokens  *int64  `json:"reasoningTokens"`
	CostUSD          *string `json:"costUSD"`
}

// Of sums v's usage, its runs in v.Streams' order.
func Of(v store.TaskUsageView) Task {
	byStream := map[string][]store.AttemptUsage{}
	for _, u := range v.Usage {
		byStream[u.TaskUID] = append(byStream[u.TaskUID], u)
	}
	t := Task{Runs: make([]Run, len(v.Streams)), Omitted: max(0, v.Total-len(v.Streams))}
	var sum costSum
	for i, s := range v.Streams {
		r := runOf(s, byStream[s.TaskUID])
		t.Runs[i] = r
		addTokens(&t.Tokens, r.Tokens)
		sum.add(r.CostUSD, r.Status)
	}
	t.Status, t.CostUSD = sum.result(t.Omitted > 0)
	return t
}

// runOf sums stream s's attempts: those it knows (run_attempts) and
// those that reported usage, by id.
func runOf(s store.RunStreamView, usages []store.AttemptUsage) Run {
	r := Run{TaskUID: s.TaskUID, RunName: s.RunName, Runner: runnerOf(s.Run), Final: s.Ended != "", Stream: s}
	byID := map[string]store.AttemptUsage{}
	ids := []string{}
	for _, a := range s.Attempts {
		ids = append(ids, a.ID)
	}
	for _, u := range usages {
		byID[u.Attempt] = u
		if !slices.Contains(ids, u.Attempt) {
			ids = append(ids, u.Attempt)
		}
	}
	slices.Sort(ids)
	notes := map[string]bool{NoteInProgress: !r.Final}
	var sum costSum
	for _, id := range ids {
		a, why := attemptOf(id, byID[id], s.Dropped+s.SourceDropped > 0)
		notes[why] = true
		r.Attempts = append(r.Attempts, a)
		addTokens(&r.Tokens, a.Tokens)
		sum.add(a.CostUSD, a.Status)
	}
	if len(ids) == 0 {
		notes[NoteNoUsage] = true
	}
	for _, n := range []string{NoteInProgress, NoteNoUsage, NoteNoCost, NoteEventsDropped} {
		if notes[n] {
			r.Notes = append(r.Notes, n)
		}
	}
	r.Status, r.CostUSD = sum.result(len(r.Notes) > 0)
	return r
}

// attemptOf is attempt id's figures from u (zero: nothing reported),
// and the note it adds ("" for none). dropped reports a stream that lost
// events.
func attemptOf(id string, u store.AttemptUsage, dropped bool) (Attempt, string) {
	a := Attempt{ID: id, Status: StatusUnknown, Source: SourceNone}
	var session usage
	if u.Session != nil && json.Unmarshal(u.Session, &session) == nil {
		a.Source = SourceSession
		a.Tokens = tokensOf(session)
		if session.CostUSD != nil && decimal.MatchString(*session.CostUSD) {
			a.Status, a.CostUSD = StatusComplete, *session.CostUSD
			return a, ""
		}
		return a, NoteNoCost
	}
	if u.Steps == 0 {
		return a, NoteNoUsage
	}
	a.Source, a.Tokens = SourceSteps, u.StepTokens
	if u.StepsPriced == 0 || !decimal.MatchString(u.StepCost) {
		return a, NoteNoCost
	}
	a.CostUSD = u.StepCost
	switch {
	case u.StepsPriced < u.Steps:
		a.Status = StatusPartial
		return a, NoteNoCost
	case dropped:
		a.Status = StatusPartial
		return a, NoteEventsDropped
	}
	a.Status = StatusComplete
	return a, ""
}

// runnerOf is the runner kind of Lucarne's Run, "" without one.
func runnerOf(run json.RawMessage) string {
	var r struct {
		Runner string `json:"runner"`
	}
	if run == nil || json.Unmarshal(run, &r) != nil {
		return ""
	}
	return r.Runner
}

// tokensOf is u's counters, a missing or negative one as 0.
func tokensOf(u usage) store.UsageTokens {
	n := func(p *int64) int64 {
		if p == nil || *p < 0 {
			return 0
		}
		return *p
	}
	return store.UsageTokens{Input: n(u.InputTokens), Output: n(u.OutputTokens), CacheRead: n(u.CacheReadTokens),
		CacheWrite: n(u.CacheWriteTokens), Reasoning: n(u.ReasoningTokens)}
}

func addTokens(to *store.UsageTokens, t store.UsageTokens) {
	to.Input += t.Input
	to.Output += t.Output
	to.CacheRead += t.CacheRead
	to.CacheWrite += t.CacheWrite
	to.Reasoning += t.Reasoning
}

// costSum adds decimal costs exactly, remembering whether any part was
// unknown or partial.
type costSum struct {
	total   big.Rat
	scale   int
	known   int
	unknown bool
}

// add adds a part: its cost ("" unknown) and status.
func (s *costSum) add(cost string, status Status) {
	if status != StatusComplete {
		s.unknown = true
	}
	if cost == "" {
		return
	}
	var r big.Rat
	if _, ok := r.SetString(cost); !ok {
		s.unknown = true
		return
	}
	s.total.Add(&s.total, &r)
	s.known++
	if i := strings.IndexByte(cost, '.'); i >= 0 {
		s.scale = max(s.scale, len(cost)-i-1)
	}
}

// result is the sum's status and cost; incomplete marks it partial even
// when every part added was complete.
func (s *costSum) result(incomplete bool) (Status, string) {
	if s.known == 0 {
		return StatusUnknown, ""
	}
	cost := s.total.FloatString(s.scale)
	if s.unknown || incomplete {
		return StatusPartial, cost
	}
	return StatusComplete, cost
}
