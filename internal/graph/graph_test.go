package graph_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/store"
)

var (
	created = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	updated = time.Date(2026, 12, 2, 11, 30, 0, 0, time.UTC)
)

// view is a task of project gordon, created and updated at the fixed
// times plus minutes.
func view(id int64, status store.TaskStatus, minutes int) store.TaskView {
	return store.TaskView{ID: id, Row: store.TaskRow{ID: id, Project: "gordon",
		Title: "Task " + string(rune('A'+id-1)), Status: status, Mode: store.ModeDo},
		CreatedAt: created, UpdatedAt: updated.Add(time.Duration(minutes) * time.Minute)}
}

// answer is a GraphQL response: its data as compact JSON, its error
// messages.
type answer struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

func (a answer) messages() []string {
	var out []string
	for _, e := range a.Errors {
		out = append(out, e.Message)
	}
	return out
}

// testRouting is the routing configuration the resolvers run with: the
// default agents, and two projects, gordon (auto-assigned to claude-opus,
// with an ask lane) and wiki (neither).
func testRouting() profile.Config {
	c := profiletest.Defaults()
	c.Projects = []profile.Project{
		{Name: "gordon", ID: 147, AutoAssignVariant: "claude-opus",
			AskSession: &profile.AskSession{Name: "ask-gordon", Variant: "claude-fable"}},
		{Name: "wiki", ID: 9},
	}
	return c
}

// run executes query against s.
func run(t *testing.T, s graph.Store, query string) answer {
	t.Helper()
	return runResolver(t, &graph.Resolver{Store: s, Routing: testRouting()}, query)
}

// runResolver executes query with r.
func runResolver(t *testing.T, r *graph.Resolver, query string) answer {
	t.Helper()
	return runCaller(t, r, graph.Caller{}, query)
}

// runCaller executes query against r's store as c.
func runCaller(t *testing.T, r *graph.Resolver, c graph.Caller, query string) answer {
	t.Helper()
	srv := handler.New(graph.NewExecutableSchema(graph.NewConfig(r)))
	srv.AddTransport(transport.POST{})
	body, _ := json.Marshal(map[string]string{"query": query})
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	req = req.WithContext(graph.WithCaller(req.Context(), c))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	var a answer
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
		t.Fatalf("answer %q: %v", rec.Body.String(), err)
	}
	return a
}

// wantData fails unless a has no error and its data is want (compacted).
func wantData(t *testing.T, a answer, want string) {
	t.Helper()
	if len(a.Errors) > 0 {
		t.Fatalf("errors %q, want none", a.messages())
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(want)); err != nil {
		t.Fatal(err)
	}
	if string(a.Data) != buf.String() {
		t.Fatalf("data\n%s\nwant\n%s", a.Data, buf.String())
	}
}

// wantError fails unless a's only error is msg and its data is data.
func wantError(t *testing.T, a answer, msg, data string) {
	t.Helper()
	if got := a.messages(); len(got) != 1 || got[0] != msg {
		t.Fatalf("errors %q, want [%q]", got, msg)
	}
	if string(a.Data) != data {
		t.Fatalf("data %s, want %s", a.Data, data)
	}
}

func TestTaskAnswersEveryField(t *testing.T) {
	task := view(1, store.StatusWaitingOnYou, 0)
	task.Row.Mode, task.Row.Agent, task.Row.Effort, task.Row.Local, task.Row.ManualSteps =
		store.ModeAWSApply, "claude-opus", "high", true, false
	s := &graphtest.Store{Views: []store.TaskView{task}}
	a := run(t, s, `{ task(id: "1") { id project title status mode agent effort local manualSteps
		createdAt updatedAt } }`)
	wantData(t, a, `{"task":{"id":"1","project":"gordon","title":"Task A",
		"status":"WAITING_ON_YOU","mode":"AWS_APPLY","agent":"claude-opus","effort":"high","local":true,
		"manualSteps":false,"createdAt":"2026-12-01T10:00:00Z","updatedAt":"2026-12-02T11:30:00Z"}}`)
}

// TestTaskModeEnumHasNoPlan: the removed plan (discuss) mode is no
// TaskMode: the schema refuses PLAN where a mode is taken.
func TestTaskModeEnumHasNoPlan(t *testing.T) {
	s := commandStore()
	a := run(t, s, `mutation { createTask(project: "gordon", key: "n1", title: "T", description: "", fields: {mode: PLAN}) { project } }`)
	if got := a.messages(); len(got) != 1 || got[0] != `Value "PLAN" does not exist in "TaskMode" enum.` {
		t.Fatalf("PLAN: errors %q, want the schema's refusal", got)
	}
	if len(s.Commands) != 0 {
		t.Fatalf("commands %+v, want none", s.Commands)
	}
}

func TestTaskFlagsAreAnsweredApart(t *testing.T) {
	for _, local := range []bool{false, true} {
		task := view(1, store.StatusRunning, 0)
		task.Row.Local, task.Row.ManualSteps = local, !local
		s := &graphtest.Store{Views: []store.TaskView{task}}
		want := fmt.Sprintf(`{"task":{"local":%t,"manualSteps":%t}}`, local, !local)
		wantData(t, run(t, s, `{ task(id: 1) { local manualSteps } }`), want)
	}
}

// TestTaskAnswersAutoMerge: the task and its summary answer the stored
// auto-merge flag.
func TestTaskAnswersAutoMerge(t *testing.T) {
	for _, on := range []bool{false, true} {
		task := view(1, store.StatusReview, 0)
		task.Row.AutoMerge = on
		v, err := graph.Summary(task)
		if err != nil {
			t.Fatal(err)
		}
		if v.AutoMerge != on {
			t.Fatalf("summary autoMerge = %t, want %t", v.AutoMerge, on)
		}
		s := &graphtest.Store{Views: []store.TaskView{task}}
		wantData(t, run(t, s, `{ task(id: 1) { autoMerge } }`), fmt.Sprintf(`{"task":{"autoMerge":%t}}`, on))
	}
}

func TestTaskWithoutAgentOrEffortAnswersNull(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0)}}
	wantData(t, run(t, s, `{ task(id: 1) { status mode agent effort } }`),
		`{"task":{"status":"BACKLOG","mode":"DO","agent":null,"effort":null}}`)
}

func TestUnknownTaskIsNull(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0)}}
	wantData(t, run(t, s, `{ task(id: "2") { id } taskGraph(id: "2") { task { id } } }`),
		`{"task":null,"taskGraph":null}`)
}

func TestBadIDIsRefused(t *testing.T) {
	s := &graphtest.Store{}
	for _, id := range []string{`"abc"`, `"0"`, `"-3"`, `0`} {
		a := run(t, s, `{ task(id: `+id+`) { id } }`)
		if got := a.messages(); len(got) != 1 || !strings.Contains(got[0], graph.ErrBadID.Error()) {
			t.Errorf("id %s: errors %q, want one naming %q", id, got, graph.ErrBadID)
		}
	}
	if s.Reads["TaskView"] != 0 {
		t.Errorf("TaskView read %d times for bad ids, want 0", s.Reads["TaskView"])
	}
}

func TestStoreFailureIsAnError(t *testing.T) {
	// Each read fails alone, so a resolver answering null or empty
	// instead of its error fails the case.
	cases := []struct{ method, query, data string }{
		{"TaskProjects", `{ projects }`, `null`},
		{"TaskView", `{ task(id: 1) { id } }`, `{"task":null}`},
		{"Tasks", `{ inbox { review { id } } }`, `null`},
		{"Tasks", `{ board { project } }`, `null`},
		{"TaskView", `{ taskGraph(id: 1) { task { id } } }`, `{"taskGraph":null}`},
		{"RelatedViews", `{ taskGraph(id: 1) { task { id } } }`, `{"taskGraph":null}`},
		{"BlockedByAmong", `{ taskGraph(id: 1) { task { id } } }`, `{"taskGraph":null}`},
		{"LastMessages", `{ taskGraph(id: 1) { task { id } } }`, `{"taskGraph":null}`},
		{"RelatedViews", `{ task(id: 1) { relations { parents { id } } } }`, `{"task":null}`},
		{"TaskPullRequests", `{ task(id: 1) { pullRequests { number } } }`, `{"task":null}`},
		{"TaskRuns", `{ task(id: 1) { runs { name } } }`, `{"task":null}`},
		{"TaskTranscript", `{ task(id: 1) { transcript { next } } }`, `{"task":null}`},
	}
	for _, c := range cases {
		s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0), view(2, store.StatusBacklog, 0),
			view(3, store.StatusBacklog, 0)},
			Relations: []store.TaskRelation{{Task: 2, Kind: store.RelationParent, Other: 1},
				{Task: 3, Kind: store.RelationParent, Other: 1}},
			Fail: map[string]error{c.method: errors.New("connection refused")}}
		t.Run(c.method+" "+c.query, func(t *testing.T) {
			wantError(t, run(t, s, c.query), "connection refused", c.data)
		})
	}
}

func TestUnknownStoredStatusIsAnError(t *testing.T) {
	task := view(1, "archived", 0)
	s := &graphtest.Store{Views: []store.TaskView{task}}
	wantError(t, run(t, s, `{ task(id: 1) { id } }`), `task 1: unknown status "archived"`, `{"task":null}`)
}

func TestUnknownStoredModeIsAnError(t *testing.T) {
	task := view(1, store.StatusBacklog, 0)
	task.Row.Mode = "yolo"
	s := &graphtest.Store{Views: []store.TaskView{task}}
	wantError(t, run(t, s, `{ task(id: 1) { id } }`), `task 1: unknown mode "yolo"`, `{"task":null}`)
}

func TestUnknownStoredOriginIsAnError(t *testing.T) {
	task := view(1, store.StatusBacklog, 0)
	task.Row.Origin = "renovate"
	s := &graphtest.Store{Views: []store.TaskView{task}}
	wantError(t, run(t, s, `{ task(id: 1) { id } }`), `task 1: unknown origin "renovate"`, `{"task":null}`)
}

// TestTaskOrigin: a task's origin reads as its enum, null for none, on
// the task and on a summary.
func TestTaskOrigin(t *testing.T) {
	triaged := view(1, store.StatusBacklog, 0)
	triaged.Row.Origin = store.OriginClusterTriage
	s := &graphtest.Store{Views: []store.TaskView{triaged, view(2, store.StatusBacklog, 0)}}
	wantData(t, run(t, s, `{ a: task(id: 1) { origin } b: task(id: 2) { origin } }`),
		`{"a":{"origin":"CLUSTER_TRIAGE"},"b":{"origin":null}}`)
	wantData(t, run(t, s, `{ board { columns { tasks { id origin } } } }`),
		`{"board":{"columns":[{"tasks":[{"id":"2","origin":null},{"id":"1","origin":"CLUSTER_TRIAGE"}]}`+
			`,{"tasks":[]},{"tasks":[]},{"tasks":[]},{"tasks":[]},{"tasks":[]},{"tasks":[]},{"tasks":[]}]}}`)
}

func TestTaskRelationsByKind(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0), view(2, store.StatusBacklog, 0),
		view(3, store.StatusDone, 0), view(4, store.StatusQueued, 0), view(5, store.StatusReview, 0),
		view(6, store.StatusWontDo, 0)},
		Relations: []store.TaskRelation{{Task: 1, Kind: store.RelationParent, Other: 2},
			{Task: 3, Kind: store.RelationParent, Other: 1}, {Task: 1, Kind: store.RelationBlockedBy, Other: 4},
			{Task: 5, Kind: store.RelationBlockedBy, Other: 1}, {Task: 1, Kind: store.RelationRelated, Other: 6}}}
	a := run(t, s, `{ task(id: 1) { relations { parents { id } subtasks { id status } blockedBy { id }
		blocking { id } related { id } } } }`)
	wantData(t, a, `{"task":{"relations":{"parents":[{"id":"2"}],"subtasks":[{"id":"3","status":"DONE"}],
		"blockedBy":[{"id":"4"}],"blocking":[{"id":"5"}],"related":[{"id":"6"}]}}}`)
}

func TestTaskWithoutRelationsHasEmptyLists(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0)}}
	wantData(t, run(t, s, `{ task(id: 1) { relations { parents { id } subtasks { id } blockedBy { id }
		blocking { id } related { id } } } }`),
		`{"task":{"relations":{"parents":[],"subtasks":[],"blockedBy":[],"blocking":[],"related":[]}}}`)
}

func TestTaskPullRequestsAndRuns(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusReview, 0)},
		PRs: []store.PRLink{{Repository: "sperano/gordon", Number: 66, TaskID: 1},
			{Repository: "sperano/other", Number: 3, TaskID: 2}},
		Runs: map[int64][]store.RunView{1: {
			{Name: "grdn-1-impl", Family: "task-implement", Variant: "claude-opus", State: "finished",
				Phase: "Succeeded", Generation: 2, CreatedAt: created, UpdatedAt: updated},
			{Name: "grdn-1-sync", Family: "sync", State: "submitting", Generation: 1, CreatedAt: created,
				UpdatedAt: created}}}}
	a := run(t, s, `{ task(id: 1) { pullRequests { repository number url }
		runs { name family agent state phase generation createdAt updatedAt } } }`)
	wantData(t, a, `{"task":{"pullRequests":[{"repository":"sperano/gordon","number":66,
		"url":"https://github.com/sperano/gordon/pull/66"}],
		"runs":[{"name":"grdn-1-impl","family":"task-implement","agent":"claude-opus","state":"finished",
		"phase":"Succeeded","generation":2,"createdAt":"2026-12-01T10:00:00Z","updatedAt":"2026-12-02T11:30:00Z"},
		{"name":"grdn-1-sync","family":"sync","agent":null,"state":"submitting","phase":null,"generation":1,
		"createdAt":"2026-12-01T10:00:00Z","updatedAt":"2026-12-01T10:00:00Z"}]}}`)
}

func transcriptStore() *graphtest.Store {
	at := created
	return &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0)},
		Entries: map[int64][]store.TranscriptRecord{1: {
			{ID: 10, At: at, Source: store.TranscriptSource("vikunja"), Kind: store.TranscriptKind("owner_message"),
				Author: "eric", Ref: "https://vikunja.example/tasks/1001#comment-1", Body: "<p>go</p>",
				Key: "vikunja/comment/1"},
			{ID: 12, At: at.Add(time.Minute), Source: store.TranscriptSource("gordon"),
				Kind: store.TranscriptKind("run_event"), Author: "claude-opus", Detail: "started", Ref: "grdn-1"},
			{ID: 15, At: at.Add(2 * time.Minute), Source: store.TranscriptSource("github"),
				Kind: store.TranscriptKind("pr_event"), Detail: "opened"}}}}
}

func TestTranscriptPageAndNext(t *testing.T) {
	s := transcriptStore()
	a := run(t, s, `{ task(id: 1) { transcript(limit: 2) { entries { id at source kind author detail ref body }
		next } } }`)
	wantData(t, a, `{"task":{"transcript":{"entries":[
		{"id":"10","at":"2026-12-01T10:00:00Z","source":"vikunja","kind":"owner_message","author":"eric",
		"detail":"","ref":"https://vikunja.example/tasks/1001#comment-1","body":"\u003cp\u003ego\u003c/p\u003e"},
		{"id":"12","at":"2026-12-01T10:01:00Z","source":"gordon","kind":"run_event","author":"claude-opus",
		"detail":"started","ref":"grdn-1","body":""}],"next":"12"}}}`)
	wantData(t, run(t, s, `{ task(id: 1) { transcript(after: "12", limit: 2) { entries { id } next } } }`),
		`{"task":{"transcript":{"entries":[{"id":"15"}],"next":null}}}`)
	// An entry's key says which command it records; one recorded once has none.
	wantData(t, run(t, s, `{ task(id: 1) { transcript(limit: 2) { entries { id key } } } }`),
		`{"task":{"transcript":{"entries":[{"id":"10","key":"vikunja/comment/1"},{"id":"12","key":null}]}}}`)
}

// TestTranscriptEntryReviewer: an entry of a Gordon review names its
// check; any other entry has none.
func TestTranscriptEntryReviewer(t *testing.T) {
	s := transcriptStore()
	s.Entries[1] = append(s.Entries[1], store.TranscriptRecord{ID: 16, At: created, Source: store.SourceGitHub,
		Kind: store.KindAgentReply, Author: "gordon-cole-ai[bot]", Body: "**Suggestion**", Reviewer: "review/pr-challenger"})
	wantData(t, run(t, s, `{ task(id: 1) { transcript { entries { id author reviewer } } } }`),
		`{"task":{"transcript":{"entries":[{"id":"10","author":"eric","reviewer":null},
		{"id":"12","author":"claude-opus","reviewer":null},{"id":"15","author":"","reviewer":null},
		{"id":"16","author":"gordon-cole-ai[bot]","reviewer":"review/pr-challenger"}]}}}`)
}

func TestTranscriptDefaultLimit(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0)},
		Entries: map[int64][]store.TranscriptRecord{}}
	for i := range graph.DefaultTranscriptLimit + 1 {
		s.Entries[1] = append(s.Entries[1], store.TranscriptRecord{ID: int64(i + 1), At: created})
	}
	var got struct {
		Task struct {
			Transcript struct {
				Entries []struct{ ID string }
				Next    *string
			}
		}
	}
	a := run(t, s, `{ task(id: 1) { transcript { entries { id } next } } }`)
	if err := json.Unmarshal(a.Data, &got); err != nil || len(a.Errors) > 0 {
		t.Fatalf("answer %s %q: %v", a.Data, a.messages(), err)
	}
	page := got.Task.Transcript
	if len(page.Entries) != 200 || page.Entries[199].ID != "200" || page.Next == nil || *page.Next != "200" {
		t.Fatalf("default page of %d entries, next %v; want 200 entries ending with 200, next 200",
			len(page.Entries), page.Next)
	}
}

func TestTranscriptNullLimitIsTheDefault(t *testing.T) {
	s := transcriptStore()
	wantData(t, run(t, s, `{ task(id: 1) { transcript { entries { id } next } } }`),
		`{"task":{"transcript":{"entries":[{"id":"10"},{"id":"12"},{"id":"15"}],"next":null}}}`)
	wantData(t, run(t, s, `{ task(id: 1) { transcript(limit: null) { entries { id } } } }`),
		`{"task":{"transcript":{"entries":[{"id":"10"},{"id":"12"},{"id":"15"}]}}}`)
}

func TestTranscriptLimitOutOfRangeIsRefused(t *testing.T) {
	s := transcriptStore()
	for _, limit := range []int{0, graph.MaxTranscriptLimit + 1} {
		body, _ := json.Marshal(limit)
		a := run(t, s, `{ task(id: 1) { id transcript(limit: `+string(body)+`) { next } } }`)
		wantError(t, a, graph.ErrBadLimit.Error(), `{"task":null}`)
	}
	if s.Reads["TaskTranscript"] != 0 {
		t.Errorf("TaskTranscript read %d times, want 0", s.Reads["TaskTranscript"])
	}
	wantData(t, run(t, s, `{ task(id: 1) { transcript(limit: 1000) { next } } }`),
		`{"task":{"transcript":{"next":null}}}`)
}

func TestInboxSplitsWaitingReadyAndReview(t *testing.T) {
	other := view(5, store.StatusWaitingOnYou, 9)
	other.Row.Project = "vigie"
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusWaitingOnYou, 1), view(2, store.StatusReview, 5),
		view(3, store.StatusWaitingOnYou, 3), view(4, store.StatusRunning, 7), other, view(6, store.StatusDone, 8),
		view(7, store.StatusReadyToMerge, 2), view(8, store.StatusReadyToMerge, 4)}}
	wantData(t, run(t, s, `{ inbox { waitingOnYou { id } readyToMerge { id } review { id } } }`),
		`{"inbox":{"waitingOnYou":[{"id":"5"},{"id":"3"},{"id":"1"}],"readyToMerge":[{"id":"8"},{"id":"7"}],"review":[{"id":"2"}]}}`)
}

func TestEmptyInbox(t *testing.T) {
	wantData(t, run(t, &graphtest.Store{}, `{ inbox { waitingOnYou { id } readyToMerge { id } review { id } } }`),
		`{"inbox":{"waitingOnYou":[],"readyToMerge":[],"review":[]}}`)
}

func TestBoardHasAColumnPerStatus(t *testing.T) {
	other := view(4, store.StatusRunning, 0)
	other.Row.Project = "vigie"
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 1), view(2, store.StatusRunning, 2),
		view(3, store.StatusDone, 0), other, view(5, store.StatusReadyToMerge, 0)}}
	wantData(t, run(t, s, `{ board(project: "gordon") { project columns { status total tasks { id } } } }`),
		`{"board":{"project":"gordon","columns":[{"status":"BACKLOG","total":0,"tasks":[]},
		{"status":"QUEUED","total":0,"tasks":[]},{"status":"RUNNING","total":2,"tasks":[{"id":"2"},{"id":"1"}]},
		{"status":"WAITING_ON_YOU","total":0,"tasks":[]},{"status":"REVIEW","total":0,"tasks":[]},
		{"status":"READY_TO_MERGE","total":1,"tasks":[{"id":"5"}]},
		{"status":"DONE","total":1,"tasks":[{"id":"3"}]},{"status":"WONT_DO","total":0,"tasks":[]}]}}`)
	wantData(t, run(t, s, `{ board { project columns { total } } }`),
		`{"board":{"project":null,"columns":[{"total":0},{"total":0},{"total":3},{"total":0},{"total":0},
		{"total":1},{"total":1},{"total":0}]}}`)
}

func TestBoardHasEachTasksFirstParent(t *testing.T) {
	outside := view(9, store.StatusRunning, 0)
	outside.Row.Project = "vigie"
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0), view(2, store.StatusBacklog, 0),
		view(3, store.StatusDone, 0), view(4, store.StatusRunning, 0), outside},
		Relations: []store.TaskRelation{{Task: 2, Kind: store.RelationParent, Other: 9},
			{Task: 2, Kind: store.RelationParent, Other: 4}, {Task: 3, Kind: store.RelationParent, Other: 1},
			{Task: 1, Kind: store.RelationBlockedBy, Other: 4}}}
	wantData(t, run(t, s, `{ board(project: "gordon") { parents { task parent { id project } } } }`),
		`{"board":{"parents":[{"task":"2","parent":{"id":"4","project":"gordon"}},
		{"task":"3","parent":{"id":"1","project":"gordon"}}]}}`)
}

func TestEmptyBoardReadsNoParents(t *testing.T) {
	s := &graphtest.Store{}
	wantData(t, run(t, s, `{ board { parents { task } } }`), `{"board":{"parents":[]}}`)
	if s.Reads["FirstParents"] != 0 {
		t.Errorf("FirstParents read %d times, want 0", s.Reads["FirstParents"])
	}
}

func TestBoardParentFailureIsAnError(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0)},
		Fail: map[string]error{"FirstParents": errors.New("connection refused")}}
	wantError(t, run(t, s, `{ board { parents { task } } }`), "connection refused", `null`)
}

func TestBoardOfAnEmptyProjectIsRefused(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0)}}
	wantError(t, run(t, s, `{ board(project: "") { project } }`), graph.ErrBadProject.Error(), `null`)
	if s.Reads["Tasks"] != 0 {
		t.Errorf("Tasks read %d times, want 0", s.Reads["Tasks"])
	}
}

func TestBoardColumnHoldsTheMostRecent(t *testing.T) {
	s := &graphtest.Store{}
	for i := range graph.BoardColumnLimit + 1 {
		s.Views = append(s.Views, view(int64(i+1), store.StatusDone, i))
	}
	var got struct {
		Board struct {
			Columns []struct {
				Total int
				Tasks []struct{ ID string }
			}
		}
	}
	a := run(t, s, `{ board { columns { total tasks { id } } } }`)
	if err := json.Unmarshal(a.Data, &got); err != nil || len(a.Errors) > 0 {
		t.Fatalf("answer %s %q: %v", a.Data, a.messages(), err)
	}
	done := got.Board.Columns[slices.Index(graph.AllTaskStatus, graph.TaskStatusDone)]
	if done.Total != graph.BoardColumnLimit+1 || len(done.Tasks) != graph.BoardColumnLimit ||
		done.Tasks[0].ID != "201" || done.Tasks[len(done.Tasks)-1].ID != "2" {
		t.Fatalf("done column total %d, %d tasks from %v to %v; want total 201, 200 tasks from 201 to 2",
			done.Total, len(done.Tasks), done.Tasks[0], done.Tasks[len(done.Tasks)-1])
	}
}

func TestTaskGraphHasSubtasksAndTheirEdges(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0), view(2, store.StatusDone, 0),
		view(3, store.StatusQueued, 0), view(4, store.StatusBacklog, 0), view(5, store.StatusBacklog, 0)},
		Relations: []store.TaskRelation{{Task: 2, Kind: store.RelationParent, Other: 1},
			{Task: 3, Kind: store.RelationParent, Other: 1}, {Task: 4, Kind: store.RelationParent, Other: 1},
			{Task: 3, Kind: store.RelationBlockedBy, Other: 2}, {Task: 4, Kind: store.RelationBlockedBy, Other: 3},
			{Task: 4, Kind: store.RelationBlockedBy, Other: 5}, {Task: 1, Kind: store.RelationBlockedBy, Other: 5}}}
	wantData(t, run(t, s, `{ taskGraph(id: 1) { task { id } subtasks { id status } edges { task blockedBy } } }`),
		`{"taskGraph":{"task":{"id":"1"},"subtasks":[{"id":"2","status":"DONE"},{"id":"3","status":"QUEUED"},
		{"id":"4","status":"BACKLOG"}],"edges":[{"task":"3","blockedBy":"2"},{"task":"4","blockedBy":"3"}]}}`)
}

func TestTaskGraphWithOneSubtaskReadsNoEdges(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0), view(2, store.StatusDone, 0)},
		Relations: []store.TaskRelation{{Task: 2, Kind: store.RelationParent, Other: 1}}}
	wantData(t, run(t, s, `{ taskGraph(id: 1) { subtasks { id } edges { task } } }`),
		`{"taskGraph":{"subtasks":[{"id":"2"}],"edges":[]}}`)
	if s.Reads["BlockedByAmong"] != 0 {
		t.Errorf("BlockedByAmong read %d times, want 0", s.Reads["BlockedByAmong"])
	}
}

func TestProjects(t *testing.T) {
	other := view(2, store.StatusBacklog, 0)
	other.Row.Project = "courge"
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusBacklog, 0), other, view(3, store.StatusDone, 0)}}
	wantData(t, run(t, s, `{ projects }`), `{"projects":["courge","gordon","wiki"]}`)
}

func TestTaskGraphHasEachSubtasksLastMessage(t *testing.T) {
	at := func(m int) time.Time { return updated.Add(time.Duration(m) * time.Minute) }
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0), view(2, store.StatusDone, 0),
		view(3, store.StatusQueued, 0), view(4, store.StatusBacklog, 0)},
		Relations: []store.TaskRelation{{Task: 2, Kind: store.RelationParent, Other: 1},
			{Task: 3, Kind: store.RelationParent, Other: 1}, {Task: 4, Kind: store.RelationParent, Other: 1}},
		Entries: map[int64][]store.TranscriptRecord{
			1: {{ID: 1, At: at(1), Source: store.SourceImported, Kind: store.KindOwnerMessage, Body: "parent"}},
			2: {{ID: 2, At: at(2), Source: store.SourceImported, Kind: store.KindOwnerMessage, Author: "eric", Body: "<p>go</p>"},
				{ID: 5, At: at(5), Source: store.SourceImported, Kind: store.KindAgentReply, Author: "claude-opus",
					Body: "<p>done</p>"},
				{ID: 6, At: at(6), Source: store.SourceGordon, Kind: store.KindRunEvent, Detail: "succeeded"}},
			3: {{ID: 3, At: at(3), Source: store.SourceGordon, Kind: store.KindNotice}},
			4: {{ID: 4, At: at(4), Source: store.SourceGitHub, Kind: store.KindComment, Author: "octo", Body: "lgtm"}}}}
	wantData(t, run(t, s, `{ taskGraph(id: 1) { lastMessages { task entry { id at source kind author body } } } }`),
		`{"taskGraph":{"lastMessages":[
		{"task":"2","entry":{"id":"5","at":"2026-12-02T11:35:00Z","source":"vikunja","kind":"agent_reply",
			"author":"claude-opus","body":"\u003cp\u003edone\u003c/p\u003e"}},
		{"task":"4","entry":{"id":"4","at":"2026-12-02T11:34:00Z","source":"github","kind":"comment",
			"author":"octo","body":"lgtm"}}]}}`)
}

func TestTaskGraphWithoutSubtasksReadsNoMessages(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(1, store.StatusRunning, 0)}}
	wantData(t, run(t, s, `{ taskGraph(id: 1) { subtasks { id } edges { task } lastMessages { task } } }`),
		`{"taskGraph":{"subtasks":[],"edges":[],"lastMessages":[]}}`)
	if s.Reads["LastMessages"] != 0 {
		t.Errorf("LastMessages read %d times, want 0", s.Reads["LastMessages"])
	}
}
