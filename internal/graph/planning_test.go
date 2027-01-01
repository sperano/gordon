package graph_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// planningStore is a store whose task 1 has a planning request in state
// with reason; task 2 was never planned.
func planningStore(state, reason string) *graphtest.Store {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0), view(2, store.StatusBacklog, 0)}}
	s.Plans = map[int64]store.TaskPlan{1: {Planning: &store.PlanningRecord{Request: "web-r1", State: state,
		Reason: reason, RequestedAt: planAt, UpdatedAt: planAt.Add(time.Minute), BaseRevision: 2}}}
	return s
}

// TestTaskPlanningStates: each stored state reads as its schema state,
// with its reason (null when empty), times and base revision.
func TestTaskPlanningStates(t *testing.T) {
	for _, c := range []struct{ state, reason, want, wantReason string }{
		{route.PlanningWaiting, "", "WAITING_FOR_SESSION", "null"},
		{route.PlanningActive, "", "PLANNING", "null"},
		{route.PlanningNeedsAnswer, "", "NEEDS_YOUR_ANSWER", "null"},
		{route.PlanningReady, "", "PLAN_READY", "null"},
		{route.PlanningSuperseded, route.PlanningReasonCancelled, "SUPERSEDED", `"cancelled"`},
		{route.PlanningFailed, route.PlanningReasonUnavailable, "FAILED", `"session-unavailable"`},
	} {
		t.Run(c.state, func(t *testing.T) {
			wantData(t, run(t, planningStore(c.state, c.reason),
				`{ task(id: 1) { planning { state reason requestedAt updatedAt baseRevision } } }`),
				`{"task":{"planning":{"state":"`+c.want+`","reason":`+c.wantReason+`,`+
					`"requestedAt":"2026-12-03T09:00:00Z","updatedAt":"2026-12-03T09:01:00Z","baseRevision":2}}}`)
		})
	}
	if len(route.PlanningStates) != len(graph.AllPlanningState) {
		t.Errorf("states %v, schema %v", route.PlanningStates, graph.AllPlanningState)
	}
}

// TestTaskNeverPlanned: a task never planned has no planning; a failed
// read is the field's error.
func TestTaskNeverPlanned(t *testing.T) {
	wantData(t, run(t, planningStore(route.PlanningWaiting, ""), `{ task(id: 2) { planning { state } } }`),
		`{"task":{"planning":null}}`)
	s := planningStore(route.PlanningWaiting, "")
	s.Fail = map[string]error{"PlanOf": errors.New("connection refused")}
	wantError(t, run(t, s, `{ task(id: 1) { planning { state } } }`), "connection refused", `{"task":{"planning":null}}`)
}

// TestPlanningMutationsStoreTheirCommand: planNow stores a plan-now,
// with its text when given, and cancelPlanning a cancel-planning, under
// the web key.
func TestPlanningMutationsStoreTheirCommand(t *testing.T) {
	for _, c := range []struct {
		name, query string
		want        event.Command
	}{
		{"planNow", `planNow(id: 1, key: "k")`, event.Command{Key: "web-k", Task: 1, Name: event.CommandPlanNow}},
		{"planNow", `planNow(id: 1, key: "k", text: "Keep the CLI in English.")`,
			event.Command{Key: "web-k", Task: 1, Name: event.CommandPlanNow, Text: "Keep the CLI in English."}},
		{"cancelPlanning", `cancelPlanning(id: 1, key: "k")`,
			event.Command{Key: "web-k", Task: 1, Name: event.CommandCancelPlanning}},
	} {
		t.Run(c.query, func(t *testing.T) {
			s := commandStore()
			wantData(t, run(t, s, `mutation { `+c.query+` { task command duplicate } }`),
				`{"`+c.name+`":{"task":"1","command":"`+string(c.want.Name)+`","duplicate":false}}`)
			if !reflect.DeepEqual(s.Commands, []event.Command{c.want}) {
				t.Fatalf("commands %+v, want %+v", s.Commands, c.want)
			}
		})
	}
}

// TestPlanNowRefusesABlankText: a blank text is refused, nothing stored.
func TestPlanNowRefusesABlankText(t *testing.T) {
	s := commandStore()
	wantError(t, run(t, s, `mutation { planNow(id: 1, key: "k", text: " ") { task } }`),
		"bad command: text is required", `null`)
	if len(s.Commands) != 0 {
		t.Errorf("commands %+v, want none", s.Commands)
	}
}

// TestCreateTaskPlanNowTakesItsText: a plan-now task takes its title and
// description as an ask-first task does, marked plan-now only.
func TestCreateTaskPlanNowTakesItsText(t *testing.T) {
	for _, c := range []struct {
		name, args string
		want       event.CommandNewTask
	}{
		{"the description only", `title: " ", description: "Translate it\n\nto *italian*", fields: {planNow: true}`,
			event.CommandNewTask{Title: "Translate it", Description: "Translate it\n\nto *italian*", PlanNow: true}},
		{"the title only", `title: "Italian", fields: {planNow: true, mode: DO}`,
			event.CommandNewTask{Title: "Italian", Description: "Italian", Mode: event.NewTaskDo, PlanNow: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := settingsStore()
			run(t, s, `mutation { createTask(project: "gordon", key: "n", `+c.args+`) { duplicate } }`)
			if len(s.Commands) != 1 || !reflect.DeepEqual(*s.Commands[0].NewTask, c.want) {
				t.Fatalf("commands %+v, want the new task %+v", s.Commands, c.want)
			}
		})
	}
}

// TestCreateTaskPlanNowRefusals: a plan-now task takes no send, no
// ask-first, no mode but do, and a project with an ask lane.
func TestCreateTaskPlanNowRefusals(t *testing.T) {
	both := "bad command: a plan-now task sends its own planning request: it takes neither send nor ask_first"
	for name, c := range map[string]struct{ project, args, want string }{
		"sent":        {"gordon", `title: "T", fields: {planNow: true, send: true}`, both},
		"ask first":   {"gordon", `title: "T", fields: {planNow: true, askFirst: true}`, both},
		"mode ask":    {"gordon", `title: "T", fields: {planNow: true, mode: ASK}`, `bad command: a plan-now task is a do task: mode "ask"`},
		"no ask lane": {"wiki", `title: "T", fields: {planNow: true}`, "bad command: project wiki has no chat lane"},
	} {
		t.Run(name, func(t *testing.T) {
			s := settingsStore()
			wantError(t, run(t, s, `mutation { createTask(project: "`+c.project+`", key: "k", `+c.args+`) { project } }`),
				c.want, `null`)
			if len(s.Commands) != 0 {
				t.Errorf("commands %+v, want none", s.Commands)
			}
		})
	}
}

// TestPlanningComplexity: the planning read weighs as the plan's, and
// the planning mutations as commands.
func TestPlanningComplexity(t *testing.T) {
	cfg := graph.NewConfig(&graph.Resolver{})
	if got, want := cfg.Complexity.Task.Planning(3), 1+3+store.MaxPlanRevisionsPerTask+1; got != want {
		t.Errorf("planning complexity = %d, want %d", got, want)
	}
	text := "t"
	m := cfg.Complexity.Mutation
	for name, got := range map[string]int{"planNow": m.PlanNow(3, 1, "k", &text), "cancelPlanning": m.CancelPlanning(3, 1, "k")} {
		if got != 3+graph.CommandCost {
			t.Errorf("%s complexity = %d, want %d", name, got, 3+graph.CommandCost)
		}
	}
}
