package apiv2

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

var (
	planProposedAt = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	planApprovedAt = time.Date(2026, 12, 28, 11, 30, 0, 0, time.UTC)
)

func TestTaskPlanWithRevisionsAndApproval(t *testing.T) {
	f := &fakeTasks{plan: store.TaskPlan{
		Revisions: []store.PlanRevisionRecord{
			{PlanRevision: route.PlanRevision{Revision: 1, Title: "T1", Brief: "B1", Shape: route.PlanShapeTask,
				Task: route.PlanChoices{Agent: "codex"}, Rationale: "why"}, Author: "claude-opus", CreatedAt: planProposedAt},
			{PlanRevision: route.PlanRevision{Revision: 2, Title: "T2", Brief: "B2", Outcome: "O", Scope: "S",
				Exclusions: []string{"x"}, Acceptance: []string{"a"}, Assumptions: []string{"s"}, Questions: []string{"q"},
				Shape: route.PlanShapeChildren, Children: []route.PlanChild{
					{Title: "C0", Brief: "c0", BlockedBy: []int{}},
					{Title: "C1", PlanChoices: route.PlanChoices{Cores: "4"}, BlockedBy: []int{0}}}},
				Author: "claude-opus", CreatedAt: planProposedAt.Add(time.Hour)},
		},
		Approval: &store.PlanApprovalRecord{Revision: 2, By: "command/task/7/k", ApprovedAt: planApprovedAt,
			Resolved: route.PlanResolved{Children: []route.PlanChoices{{Agent: "a", Effort: "high", Cores: "2", Memory: "8"},
				{Agent: "a", Effort: "high", Cores: "4", Memory: "8"}}},
			Applied: true, Original: store.OriginalIdea{Title: "Idea",
				Description: store.TaskDescription{Text: "old", Format: store.FormatMarkdown, Set: true}}},
	}}
	rec := send(tasksAPI(t, f).Handler(), http.MethodGet, "/v2/tasks/7/plan", testOwner, "")
	rev1 := `{"revision":1,"title":"T1","brief":"B1","outcome":"","scope":"","exclusions":[],"acceptance":[],` +
		`"assumptions":[],"questions":[],"shape":"task","task":{"agent":"codex","effort":"","cores":"","memory":""},` +
		`"rationale":"why","children":[],"author":"claude-opus","created_at":"2026-12-28T10:00:00Z","kept_at":null}`
	rev2 := `{"revision":2,"title":"T2","brief":"B2","outcome":"O","scope":"S","exclusions":["x"],"acceptance":["a"],` +
		`"assumptions":["s"],"questions":["q"],"shape":"children","task":{"agent":"","effort":"","cores":"","memory":""},` +
		`"rationale":"","children":[{"title":"C0","brief":"c0","agent":"","effort":"","cores":"","memory":"","blocked_by":[]},` +
		`{"title":"C1","brief":"","agent":"","effort":"","cores":"4","memory":"","blocked_by":[0]}],` +
		`"author":"claude-opus","created_at":"2026-12-28T11:00:00Z","kept_at":null}`
	check(t, rec, http.StatusOK, `{"task_id":7,"latest":`+rev2+`,"revisions":[`+rev1+`,`+rev2+`],`+
		`"approval":{"revision":2,"approved_at":"2026-12-28T11:30:00Z","resolved":{"children":[`+
		`{"agent":"a","effort":"high","cores":"2","memory":"8"},{"agent":"a","effort":"high","cores":"4","memory":"8"}]},`+
		`"applied":true,"original_title":"Idea","original_description":"old","original_format":"markdown"},`+
		`"planning":null}`+"\n")
}

func TestTaskPlanApprovalNotAppliedHasNoOriginal(t *testing.T) {
	f := &fakeTasks{plan: store.TaskPlan{
		Revisions: []store.PlanRevisionRecord{{PlanRevision: route.PlanRevision{Revision: 1, Title: "T", Shape: route.PlanShapeTask},
			Author: "a", CreatedAt: planProposedAt}},
		Approval: &store.PlanApprovalRecord{Revision: 1, ApprovedAt: planApprovedAt,
			Resolved: route.PlanResolved{Task: &route.PlanChoices{Agent: "a", Effort: "low"}}},
	}}
	rec := send(tasksAPI(t, f).Handler(), http.MethodGet, "/v2/tasks/7/plan", testOwner, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(),
		`"approval":{"revision":1,"approved_at":"2026-12-28T11:30:00Z","resolved":{"task":{"agent":"a","effort":"low","cores":"","memory":""}},`+
			`"applied":false,"original_title":null,"original_description":null,"original_format":null},`+
			`"planning":null}`) {
		t.Errorf("status %d body %s", rec.Code, rec.Body)
	}
}

// TestTaskPlanKept: the revision kept carries when it was kept, in UTC;
// any other revision's kept_at is null.
func TestTaskPlanKept(t *testing.T) {
	la := time.FixedZone("PST", -8*60*60)
	f := &fakeTasks{plan: store.TaskPlan{
		Revisions: []store.PlanRevisionRecord{
			{PlanRevision: route.PlanRevision{Revision: 1, Title: "T1", Shape: route.PlanShapeTask}, Author: "a",
				CreatedAt: planProposedAt},
			{PlanRevision: route.PlanRevision{Revision: 2, Title: "T2", Shape: route.PlanShapeTask}, Author: "a",
				CreatedAt: planProposedAt},
		},
		Kept: &store.PlanKeptRecord{Revision: 2, By: "command/task/7/k", KeptAt: planApprovedAt.In(la)},
	}}
	rec := send(tasksAPI(t, f).Handler(), http.MethodGet, "/v2/tasks/7/plan", testOwner, "")
	rev := func(n int, keptAt string) string {
		return fmt.Sprintf(`{"revision":%d,"title":"T%d","brief":"","outcome":"","scope":"","exclusions":[],`+
			`"acceptance":[],"assumptions":[],"questions":[],"shape":"task",`+
			`"task":{"agent":"","effort":"","cores":"","memory":""},"rationale":"","children":[],"author":"a",`+
			`"created_at":"2026-12-28T10:00:00Z","kept_at":%s}`, n, n, keptAt)
	}
	rev2 := rev(2, `"2026-12-28T11:30:00Z"`)
	check(t, rec, http.StatusOK, `{"task_id":7,"latest":`+rev2+`,"revisions":[`+rev(1, "null")+`,`+rev2+`],`+
		`"approval":null,"planning":null}`+"\n")
}

func TestTaskPlanEmpty(t *testing.T) {
	rec := send(tasksAPI(t, &fakeTasks{}).Handler(), http.MethodGet, "/v2/tasks/7/plan", testOwner, "")
	check(t, rec, http.StatusOK, `{"task_id":7,"latest":null,"revisions":[],"approval":null,"planning":null}`+"\n")
}

// TestTaskPlanPlanning: the planning activity is the task's latest
// request's state, why and when, in UTC.
func TestTaskPlanPlanning(t *testing.T) {
	la := time.FixedZone("PST", -8*60*60)
	f := &fakeTasks{plan: store.TaskPlan{Planning: &store.PlanningRecord{Request: "web-r1",
		State: route.PlanningSuperseded, Reason: route.PlanningReasonCancelled,
		RequestedAt: planProposedAt.In(la), UpdatedAt: planApprovedAt}}}
	rec := send(tasksAPI(t, f).Handler(), http.MethodGet, "/v2/tasks/7/plan", testOwner, "")
	check(t, rec, http.StatusOK, `{"task_id":7,"latest":null,"revisions":[],"approval":null,"planning":`+
		`{"state":"superseded","reason":"cancelled","requested_at":"2026-12-28T10:00:00Z",`+
		`"updated_at":"2026-12-28T11:30:00Z"}}`+"\n")
}

func TestTaskPlanStoreAnswersAndMethods(t *testing.T) {
	h := tasksAPI(t, &fakeTasks{}).Handler()
	check(t, send(h, http.MethodGet, "/v2/tasks/8/plan", testOwner, ""), http.StatusNotFound, `{"error":"no such task"}`+"\n")
	check(t, send(tasksAPI(t, &fakeTasks{planErr: errors.New("down")}).Handler(), http.MethodGet, "/v2/tasks/7/plan", testOwner, ""),
		http.StatusServiceUnavailable, `{"error":"database unavailable"}`+"\n")
	check(t, send(tasksAPI(t, &fakeTasks{readErr: errors.New("down")}).Handler(), http.MethodGet, "/v2/tasks/7/plan", testOwner, ""),
		http.StatusServiceUnavailable, `{"error":"database unavailable"}`+"\n")
	rec := send(h, http.MethodPost, "/v2/tasks/7/plan", testOwner, "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST: status %d Allow %q, want 405 GET, HEAD", rec.Code, rec.Header().Get("Allow"))
	}
	if rec := send(h, http.MethodHead, "/v2/tasks/7/plan", testOwner, ""); rec.Code != http.StatusOK {
		t.Errorf("HEAD: status %d, want 200", rec.Code)
	}
}

// TestApprovePlanChoicesAreStored: an approve-plan's plan_choices are
// stored as sent; a malformed one, or one on a keep-plan, is refused
// with the event package's message and nothing stored.
func TestApprovePlanChoicesAreStored(t *testing.T) {
	f := &fakeTasks{}
	api := tasksAPI(t, f)
	body := `{"command":"approve-plan","revision":2,"plan_choices":{"agent":"claude-sonnet","effort":"high","cores":"cores-8","memory":"16Gi"}}`
	if rec := postCommand(api, commandsPath, "k-choices", body); rec.Code != http.StatusAccepted {
		t.Fatalf("status %d %s, want 202", rec.Code, rec.Body)
	}
	ev, err := event.Parse(event.Delivery{Source: f.accepted[0].Source, Body: f.accepted[0].Body})
	want := &event.CommandPlanChoices{Agent: "claude-sonnet", Effort: "high", Cores: "cores-8", Memory: "16Gi"}
	if err != nil || !reflect.DeepEqual(ev.Command.PlanChoices, want) {
		t.Fatalf("stored %+v, %v; want choices %+v", ev.Command, err, want)
	}
	for _, c := range []struct{ name, body, want string }{
		{"a malformed effort", `{"command":"approve-plan","revision":2,"plan_choices":{"effort":"High"}}`,
			"effort must be 1 to 32 characters of a-z 0-9 -"},
		{"choices on a keep", `{"command":"keep-plan","revision":2,"plan_choices":{"effort":"high"}}`,
			"only approve-plan takes plan choices"},
	} {
		rec := postCommand(api, commandsPath, "k-bad", c.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: status %d %s, want 400 %q", c.name, rec.Code, rec.Body, c.want)
		}
	}
	if len(f.accepted) != 1 {
		t.Errorf("%d stored, want 1", len(f.accepted))
	}
}

// TestPlanCommandsAreStoredWithTheirRevision: approve-plan and keep-plan
// store the revision exactly; without one, or on another command, the
// command is refused with the event package's message.
func TestPlanCommandsAreStoredWithTheirRevision(t *testing.T) {
	f := &fakeTasks{}
	api := tasksAPI(t, f)
	for _, c := range []struct {
		key, body string
		name      event.CommandName
		revision  int
	}{
		{"k-approve", `{"command":"approve-plan","revision":3}`, event.CommandApprovePlan, 3},
		{"k-keep", `{"command":"keep-plan","revision":1}`, event.CommandKeepPlan, 1},
	} {
		if rec := postCommand(api, commandsPath, c.key, c.body); rec.Code != http.StatusAccepted {
			t.Fatalf("%s: status %d %s, want 202", c.key, rec.Code, rec.Body)
		}
	}
	for i, want := range []event.Command{{Name: event.CommandApprovePlan, Revision: 3}, {Name: event.CommandKeepPlan, Revision: 1}} {
		ev, err := event.Parse(event.Delivery{Source: f.accepted[i].Source, Body: f.accepted[i].Body})
		if err != nil || ev.Command.Name != want.Name || ev.Command.Revision != want.Revision {
			t.Errorf("stored %+v, %v; want %s revision %d", ev.Command, err, want.Name, want.Revision)
		}
	}
	for _, c := range []struct{ name, body, want string }{
		{"approve without revision", `{"command":"approve-plan"}`, "approve-plan needs a positive plan revision"},
		{"keep with zero", `{"command":"keep-plan","revision":0}`, "keep-plan needs a positive plan revision"},
		{"revision on start", `{"command":"start","revision":2}`, "only approve-plan and keep-plan take a revision"},
	} {
		rec := postCommand(api, commandsPath, "k-bad", c.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: status %d %s, want 400 %q", c.name, rec.Code, rec.Body, c.want)
		}
	}
	if len(f.accepted) != 2 {
		t.Errorf("%d stored, want 2", len(f.accepted))
	}
}
