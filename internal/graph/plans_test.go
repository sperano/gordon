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

var planAt = time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)

// planStore is a store whose task 1 has a one-task revision 1, then a
// children revision 2; task 2 has none.
func planStore() *graphtest.Store {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0), view(2, store.StatusBacklog, 0)}}
	s.Plans = map[int64]store.TaskPlan{1: {Revisions: []store.PlanRevisionRecord{
		{PlanRevision: route.PlanRevision{Revision: 1, Title: "One", Brief: "Do **it**", Outcome: "done",
			Scope: "all", Shape: route.PlanShapeTask, Rationale: "small",
			Task:        route.PlanChoices{Agent: "codex", Cores: "cores:4"},
			Exclusions:  []string{"x"},
			Acceptance:  []string{"a", "b"},
			Assumptions: nil, Questions: []string{"q?"}},
			Author: "ask-1", CreatedAt: planAt},
		{PlanRevision: route.PlanRevision{Revision: 2, Title: "Two", Brief: "Split", Shape: route.PlanShapeChildren,
			Rationale: "ignored",
			Children: []route.PlanChild{
				{Title: "A", Brief: "first", PlanChoices: route.PlanChoices{Effort: "high"}},
				{Title: "B", Brief: "second", BlockedBy: []int{0}}}},
			Author: "ask-2", CreatedAt: planAt.Add(time.Hour)},
	}}}
	return s
}

// TestPlanIsTheLatestRevisionAndRevisionsAreOldestFirst: plan answers
// the last revision, planRevisions all of them in order.
func TestPlanIsTheLatestRevisionAndRevisionsAreOldestFirst(t *testing.T) {
	wantData(t, run(t, planStore(), `{ task(id: 1) { plan { revision title } planRevisions { revision author } } }`),
		`{"task":{"plan":{"revision":2,"title":"Two"},
			"planRevisions":[{"revision":1,"author":"ask-1"},{"revision":2,"author":"ask-2"}]}}`)
}

// TestPlanOneTaskRevision: a one-task revision maps its choices (empty
// ones to null), its lists (nil to []) and its rationale; it has no
// children.
func TestPlanOneTaskRevision(t *testing.T) {
	wantData(t, run(t, planStore(), `{ task(id: 1) { planRevisions { revision title brief outcome scope exclusions
		acceptanceCriteria assumptions openQuestions shape rationale createdAt
		task { agent effort cores memory } children { position } } } }`),
		`{"task":{"planRevisions":[
		{"revision":1,"title":"One","brief":"Do **it**","outcome":"done","scope":"all","exclusions":["x"],
		 "acceptanceCriteria":["a","b"],"assumptions":[],"openQuestions":["q?"],"shape":"TASK","rationale":"small",
		 "createdAt":"2026-12-03T09:00:00Z",
		 "task":{"agent":"codex","effort":null,"cores":"cores:4","memory":null},"children":[]},
		{"revision":2,"title":"Two","brief":"Split","outcome":"","scope":"","exclusions":[],
		 "acceptanceCriteria":[],"assumptions":[],"openQuestions":[],"shape":"CHILDREN","rationale":null,
		 "createdAt":"2026-12-03T10:00:00Z","task":null,
		 "children":[{"position":0},{"position":1}]}]}}`)
}

// TestPlanChildrenRevision: a children revision lists its children with
// positions, choices (empty to null) and blockedBy positions.
func TestPlanChildrenRevision(t *testing.T) {
	wantData(t, run(t, planStore(), `{ task(id: 1) { plan { shape task { agent } rationale
		children { position title brief blockedBy choices { agent effort cores memory } } } } }`),
		`{"task":{"plan":{"shape":"CHILDREN","task":null,"rationale":null,"children":[
		{"position":0,"title":"A","brief":"first","blockedBy":[],
		 "choices":{"agent":null,"effort":"high","cores":null,"memory":null}},
		{"position":1,"title":"B","brief":"second","blockedBy":[0],
		 "choices":{"agent":null,"effort":null,"cores":null,"memory":null}}]}}}`)
}

// TestPlanKeptAt: only the revision kept carries keptAt, on plan and
// planRevisions alike; null before any keep.
func TestPlanKeptAt(t *testing.T) {
	s := planStore()
	query := `{ task(id: 1) { plan { revision keptAt } planRevisions { revision keptAt } } }`
	wantData(t, run(t, s, query), `{"task":{"plan":{"revision":2,"keptAt":null},
		"planRevisions":[{"revision":1,"keptAt":null},{"revision":2,"keptAt":null}]}}`)

	plan := s.Plans[1]
	plan.Kept = &store.PlanKeptRecord{Revision: 2, By: "command/task/1/k", KeptAt: planAt.Add(2 * time.Hour)}
	s.Plans[1] = plan
	wantData(t, run(t, s, query), `{"task":{"plan":{"revision":2,"keptAt":"2026-12-03T11:00:00Z"},
		"planRevisions":[{"revision":1,"keptAt":null},{"revision":2,"keptAt":"2026-12-03T11:00:00Z"}]}}`)
}

// TestTaskWithoutAPlan: no plan, no revisions, no approval.
func TestTaskWithoutAPlan(t *testing.T) {
	wantData(t, run(t, planStore(), `{ task(id: 2) { plan { revision } planRevisions { revision } planApproval { revision } } }`),
		`{"task":{"plan":null,"planRevisions":[],"planApproval":null}}`)
}

// TestPlanApproval: null before approval, then the resolved choices (the
// task's, or each child's in order), and the original idea once applied.
func TestPlanApproval(t *testing.T) {
	s := planStore()
	wantData(t, run(t, s, `{ task(id: 1) { planApproval { revision } } }`), `{"task":{"planApproval":null}}`)

	plan := s.Plans[1]
	plan.Approval = &store.PlanApprovalRecord{Revision: 2, By: "web-k", ApprovedAt: planAt, Resolved: route.PlanResolved{
		Children: []route.PlanChoices{{Agent: "claude", Effort: "high", Cores: "c", Memory: "m"}, {Agent: "claude"}}}}
	s.Plans[1] = plan
	const q = `{ task(id: 1) { planApproval { revision approvedAt applied
		resolved { agent effort cores memory } originalTitle originalDescription originalDescriptionFormat } } }`
	wantData(t, run(t, s, q), `{"task":{"planApproval":{"revision":2,"approvedAt":"2026-12-03T09:00:00Z","applied":false,
		"resolved":[{"agent":"claude","effort":"high","cores":"c","memory":"m"},
		{"agent":"claude","effort":null,"cores":null,"memory":null}],
		"originalTitle":null,"originalDescription":null,"originalDescriptionFormat":null}}}`)

	plan.Approval = &store.PlanApprovalRecord{Revision: 1, ApprovedAt: planAt, Applied: true,
		Resolved: route.PlanResolved{Task: &route.PlanChoices{Agent: "codex"}},
		Original: store.OriginalIdea{Title: "Idea", Description: store.TaskDescription{
			Text: "<p>old</p>", Format: store.FormatHTML, Set: true}}}
	s.Plans[1] = plan
	wantData(t, run(t, s, q), `{"task":{"planApproval":{"revision":1,"approvedAt":"2026-12-03T09:00:00Z","applied":true,
		"resolved":[{"agent":"codex","effort":null,"cores":null,"memory":null}],
		"originalTitle":"Idea","originalDescription":"\u003cp\u003eold\u003c/p\u003e","originalDescriptionFormat":"HTML"}}}`)

	plan.Approval.Original.Description = store.TaskDescription{}
	s.Plans[1] = plan
	wantData(t, run(t, s, `{ task(id: 1) { planApproval { originalTitle originalDescription originalDescriptionFormat } } }`),
		`{"task":{"planApproval":{"originalTitle":"Idea","originalDescription":null,"originalDescriptionFormat":null}}}`)
}

// TestPlanReadError: a failed read is an error on the field.
func TestPlanReadError(t *testing.T) {
	s := planStore()
	s.Fail = map[string]error{"PlanOf": errors.New("connection refused")}
	wantError(t, run(t, s, `{ task(id: 1) { plan { revision } } }`), "connection refused", `{"task":{"plan":null}}`)
}

// TestPlanMutationsStoreTheirCommand: approvePlan and keepPlan store
// the command of the same name for exactly the revision, under the web key.
func TestPlanMutationsStoreTheirCommand(t *testing.T) {
	for _, c := range []struct {
		field string
		name  event.CommandName
	}{{"approvePlan", event.CommandApprovePlan}, {"keepPlan", event.CommandKeepPlan}} {
		t.Run(c.field, func(t *testing.T) {
			s := commandStore()
			wantData(t, run(t, s, `mutation { `+c.field+`(id: 1, key: "k", revision: 3) { task command duplicate } }`),
				`{"`+c.field+`":{"task":"1","command":"`+string(c.name)+`","duplicate":false}}`)
			want := []event.Command{{Key: "web-k", Task: 1, Name: c.name, Revision: 3}}
			if !reflect.DeepEqual(s.Commands, want) {
				t.Fatalf("commands %+v, want %+v", s.Commands, want)
			}
		})
	}
}

// TestApprovePlanChoices: approvePlan's agent, effort, cores and memory
// are stored as the command's plan choices, a null or empty one giving
// none (no choice at all stores none), and a malformed one is refused
// before anything is stored.
func TestApprovePlanChoices(t *testing.T) {
	for _, c := range []struct {
		name, args string
		want       *event.CommandPlanChoices
	}{
		{"every choice", `agent: "claude-sonnet", effort: "high", cores: "cores-8", memory: "16Gi"`,
			&event.CommandPlanChoices{Agent: "claude-sonnet", Effort: "high", Cores: "cores-8", Memory: "16Gi"}},
		{"only the effort", `effort: "low", memory: ""`, &event.CommandPlanChoices{Effort: "low"}},
		{"none given", `agent: "", cores: null`, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := commandStore()
			wantData(t, run(t, s, `mutation { approvePlan(id: 1, key: "k", revision: 3, `+c.args+`) { command } }`),
				`{"approvePlan":{"command":"approve-plan"}}`)
			want := []event.Command{{Key: "web-k", Task: 1, Name: event.CommandApprovePlan, Revision: 3, PlanChoices: c.want}}
			if !reflect.DeepEqual(s.Commands, want) {
				t.Fatalf("commands %+v, want %+v", s.Commands, want)
			}
		})
	}
	s := commandStore()
	wantError(t, run(t, s, `mutation { approvePlan(id: 1, key: "k", revision: 3, effort: "High!") { task } }`),
		"bad command: effort must be 1 to 32 characters of a-z 0-9 -", `null`)
	if len(s.Commands) != 0 {
		t.Errorf("commands %+v, want none", s.Commands)
	}
}

// TestPlanComplexity: a task's plan reads weigh their revisions and
// approval, and the plan mutations weigh as commands.
func TestPlanComplexity(t *testing.T) {
	cfg := graph.NewConfig(&graph.Resolver{})
	task := cfg.Complexity.Task
	for name, got := range map[string]int{
		"plan":          task.Plan(3),
		"planRevisions": task.PlanRevisions(3),
		"planApproval":  task.PlanApproval(3),
	} {
		if want := 1 + 3 + store.MaxPlanRevisionsPerTask + 1; got != want {
			t.Errorf("%s complexity = %d, want %d", name, got, want)
		}
	}
	m := cfg.Complexity.Mutation
	for name, got := range map[string]int{
		"approvePlan": m.ApprovePlan(3, 1, "k", 2, nil, nil, nil, nil),
		"keepPlan":    m.KeepPlan(3, 1, "k", 2),
	} {
		if got != 3+graph.CommandCost {
			t.Errorf("%s complexity = %d, want %d", name, got, 3+graph.CommandCost)
		}
	}
}
