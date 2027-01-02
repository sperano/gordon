package webapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/usage"
)

const owner = "eric"

var stamp = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

func taskView(id int64, status store.TaskStatus) store.TaskView {
	return store.TaskView{ID: id, Row: store.TaskRow{ID: 2000 + id, Project: "gordon", Title: "T",
		Status: status, Mode: store.ModeDo}, CreatedAt: stamp, UpdatedAt: stamp}
}

func newAPI(s *graphtest.Store, log *slog.Logger) *API {
	return New(Config{Store: s, Owner: owner, Routing: testRouting(), Log: log})
}

// serve sends a request as user (none when "") and returns the recorder.
func serve(h http.Handler, method, target, user, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if user != "" {
		req.Header.Set(OwnerHeader, user)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// wantRefusal fails unless rec is status with body {"error": msg}.
func wantRefusal(t *testing.T, rec *httptest.ResponseRecorder, status int, msg string) {
	t.Helper()
	want := `{"error":"` + msg + `"}`
	if rec.Code != status || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("answer %d %q, want %d %s", rec.Code, rec.Body.String(), status, want)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type %q, want application/json", got)
	}
}

func query(q string) string {
	b, _ := json.Marshal(map[string]string{"query": q})
	return string(b)
}

func TestOnlyTheOwnerIsAnswered(t *testing.T) {
	h := newAPI(&graphtest.Store{}, nil).Handler()
	wantRefusal(t, serve(h, http.MethodPost, PathGraphQL, "", query("{ projects }")),
		http.StatusUnauthorized, ErrUnauthenticated)
	wantRefusal(t, serve(h, http.MethodPost, PathGraphQL, "mallory", query("{ projects }")),
		http.StatusForbidden, ErrForbidden)
	wantRefusal(t, serve(h, http.MethodGet, "/api/tasks/1/events", "mallory", ""), http.StatusForbidden, ErrForbidden)
	rec := serve(h, http.MethodPost, PathGraphQL, owner, query("{ projects }"))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"data":{"projects":["gordon"]}}` {
		t.Fatalf("owner's query = %d %q, want 200 with the projects", rec.Code, rec.Body.String())
	}
}

func TestEmptyOrRepeatedUserIsUnauthenticated(t *testing.T) {
	h := newAPI(&graphtest.Store{}, nil).Handler()
	for name, users := range map[string][]string{"empty": {""}, "repeated": {owner, owner}} {
		req := httptest.NewRequest(http.MethodPost, PathGraphQL, strings.NewReader(query("{ projects }")))
		req.Header.Set("Content-Type", "application/json")
		for _, u := range users {
			req.Header.Add(OwnerHeader, u)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s: %d, want 401", name, OwnerHeader, rec.Code)
		}
	}
}

func TestNoOwnerAnswersNobody(t *testing.T) {
	h := New(Config{Store: &graphtest.Store{}}).Handler()
	wantRefusal(t, serve(h, http.MethodPost, PathGraphQL, owner, query("{ projects }")),
		http.StatusServiceUnavailable, ErrNotConfigured)
}

func TestOffAnswersUnavailable(t *testing.T) {
	rec := serve(Off(), http.MethodPost, PathGraphQL, owner, query("{ projects }"))
	wantRefusal(t, rec, http.StatusServiceUnavailable, ErrNotConfigured)
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("X-Content-Type-Options %q, want nosniff", rec.Header().Get("X-Content-Type-Options"))
	}
}

func TestAnswersAreNotSniffed(t *testing.T) {
	h := newAPI(&graphtest.Store{}, nil).Handler()
	for _, rec := range []*httptest.ResponseRecorder{serve(h, http.MethodPost, PathGraphQL, "", ""),
		serve(h, http.MethodPost, PathGraphQL, owner, query("{ projects }"))} {
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Referrer-Policy") != "same-origin" {
			t.Errorf("headers %v, want nosniff and same-origin", rec.Header())
		}
	}
}

func TestUnknownRouteIsNotFound(t *testing.T) {
	h := newAPI(&graphtest.Store{}, nil).Handler()
	wantRefusal(t, serve(h, http.MethodGet, "/api/tasks", owner, ""), http.StatusNotFound, ErrNotFound)
}

func TestGraphQLIsPostOnly(t *testing.T) {
	h := newAPI(&graphtest.Store{}, nil).Handler()
	rec := serve(h, http.MethodGet, PathGraphQL+"?query=%7Bprojects%7D", owner, "")
	wantRefusal(t, rec, http.StatusMethodNotAllowed, ErrMethodNotAllowed)
	if rec.Header().Get("Allow") != http.MethodPost {
		t.Errorf("Allow %q, want POST", rec.Header().Get("Allow"))
	}
}

func TestGraphQLNeedsAJSONBody(t *testing.T) {
	s := &graphtest.Store{}
	h := newAPI(s, nil).Handler()
	req := httptest.NewRequest(http.MethodPost, PathGraphQL, strings.NewReader("query={projects}"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set(OwnerHeader, owner)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || s.Reads["TaskProjects"] != 0 {
		t.Fatalf("form post = %d %q with %d reads, want 400 and no read", rec.Code, rec.Body.String(), s.Reads["TaskProjects"])
	}
}

func TestGraphQLBodyIsBounded(t *testing.T) {
	s := &graphtest.Store{}
	h := newAPI(s, nil).Handler()
	big := query("{ projects }" + strings.Repeat(" ", MaxQueryBytes))
	wantRefusal(t, serve(h, http.MethodPost, PathGraphQL, owner, big), http.StatusRequestEntityTooLarge, ErrTooLarge)
	// Without a length, the body is cut at the bound and the transport
	// refuses it.
	req := httptest.NewRequest(http.MethodPost, PathGraphQL, strings.NewReader(big))
	req.ContentLength = -1
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(OwnerHeader, owner)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := gqlMessages(t, rec); len(got) != 1 || got[0] != "could not read request body: http: request body too large" {
		t.Fatalf("unsized oversized body: errors %q, want the transport's too large", got)
	}
	if s.Reads["TaskProjects"] != 0 {
		t.Fatalf("oversized bodies read the store %d times, want 0", s.Reads["TaskProjects"])
	}
}

func TestGraphQLRefusesWhenBusy(t *testing.T) {
	a := newAPI(&graphtest.Store{}, nil)
	for range maxQueries {
		a.querySlots <- struct{}{}
	}
	wantRefusal(t, serve(a.Handler(), http.MethodPost, PathGraphQL, owner, query("{ projects }")),
		http.StatusServiceUnavailable, ErrBusy)
}

// aliased repeats sel n times under aliases, as one query.
func aliased(n int, sel string) string {
	var q strings.Builder
	q.WriteString("{")
	for i := range n {
		fmt.Fprintf(&q, " a%d: %s", i, sel)
	}
	q.WriteString(" }")
	return q.String()
}

func TestGraphQLBoundsComplexity(t *testing.T) {
	// Each field counts one; transcript, inbox, board, runEvents and
	// runStreams add the rows they can read: the limit (200 by default),
	// 800 (its readyToMergePullRequests 200 more), 4000 (its pullRequests 2000,
	// queueBlockers 800 or planning 800 more), the limit (500 by default) and
	// 100, cost 200 (streams and
	// usage), projectSettings 3, apiTokens 100, notifications 50 and pods 1000 (a pod and its run each); a mutation counts
	// graph.CommandCost; newTaskOptions adds a settings row per project (1
	// here), parseQuickAdd also the relations a line may set, agentSubtasks
	// three rows per proposal it can hold, ownProposal three. Alias counts
	// are the fewest that still exceed MaxComplexity (8000): each case's
	// per-alias weight is unaffected by that bound, only how many aliases
	// it takes to cross it.
	cases := []struct {
		name, query string
		complexity  int
	}{
		{"full transcripts", aliased(8, `task(id: 1) { transcript(limit: 1000) { next } }`), 8024},
		{"default transcripts", aliased(40, `task(id: 1) { transcript { next } }`), 8120},
		{"boards", aliased(2, `board { columns { total } }`), 8006},
		{"board pull requests", aliased(2, `board { pullRequests { task } }`), 12006},
		{"board queue blockers", aliased(2, `board { queueBlockers { task } }`), 9606},
		{"board planning", aliased(2, `board { planning { task } }`), 9606},
		{"inboxes", aliased(10, `inbox { review { id } }`), 8030},
		{"ready pull requests", aliased(8, `inbox { readyToMergePullRequests { task } }`), 8024},
		{"full run event pages", aliased(8, `runEvents(taskUid: "a", limit: 1000) { next }`), 8016},
		{"default run event pages", aliased(16, `runEvents(taskUid: "a") { next }`), 8032},
		{"run streams", aliased(78, `task(id: 1) { runStreams { taskUid } }`), 8034},
		{"costs", aliased(40, `task(id: 1) { cost { status } }`), 8120},
		{"start commands", "mutation " + aliased(8, `startTask(id: 1, key: "k") { task }`), 8008},
		{"close commands", "mutation " + aliased(8, `closeTask(id: 1, key: "k") { task }`), 8008},
		{"cancel commands", "mutation " + aliased(8, `cancelTask(id: 1, key: "k") { task }`), 8008},
		{"re-reviews", "mutation " + aliased(8, `rereview(id: 1, key: "k") { task }`), 8008},
		{"chat session restarts", "mutation " + aliased(8, `restartChatSession(id: 1, key: "k") { task }`), 8008},
		{"merges when green", "mutation " + aliased(8, `mergeWhenGreen(id: 1, key: "k") { task }`), 8008},
		{"cancelled merges when green", "mutation " + aliased(8, `cancelMergeWhenGreen(id: 1, key: "k") { task }`), 8008},
		{"merges", "mutation " + aliased(8, `mergePullRequest(id: 1, key: "k") { task }`), 8008},
		{"relations", "mutation " + aliased(8, `setRelation(id: 1, key: "k", kind: RELATED, other: 2) { task }`), 8008},
		{"post-merge steps", "mutation " + aliased(8, `runSteps(id: 1, key: "k") { task }`), 8008},
		{"retracts", "mutation " + aliased(8, `retract(id: 1, key: "k") { task }`), 8008},
		{"messages", "mutation " + aliased(8, `sendMessage(id: 1, key: "k", mode: ASK, text: "x") { task }`), 8008},
		{"created tasks", "mutation " + aliased(8, `createTask(project: "gordon", key: "k", title: "T") { project }`), 8008},
		{"settings pages", aliased(1001, `projectSettings { project repository workspace projects }`), 8008},
		{"token lists", aliased(79, `apiTokens { enabled }`), 8058},
		{"settings writes", "mutation " + aliased(8, `updateProjectSettings(project: "gordon", settings: {defaultAgent: "a", defaultMode: DO, reviewers: [], concurrencySlots: 0, fixSuggestions: true}) { project }`), 8008},
		{"onboardings", "mutation " + aliased(8, `onboardProject(key: "k", project: {name: "courge"}) { project }`), 8008},
		{"token mints", "mutation " + aliased(8, `mintApiToken(name: "laptop") { secret }`), 8008},
		{"token revocations", "mutation " + aliased(8, `revokeApiToken(id: 1) { id }`), 8008},
		// Aliased agent names inside keep the query under MaxQueryBytes.
		{"new task options", aliased(276, `newTaskOptions{agents{a:name b:name c:name d:name e:name f:name g:name h:name i:name j:name k:name l:name m:name n:name o:name p:name q:name r:name s:name t:name u:name v:name w:name x:name y:name z:name}}`), 8004},
		{"quick adds", aliased(422, `parseQuickAdd(line: "T") { ok }`), 8018},
		{"agent subtasks", aliased(106, `task(id: 1) { agentSubtasks { proposals { id } } }`), 8056},
		{"own proposals", aliased(1334, `task(id: 1) { ownProposal { id } }`), 8004},
		{"approved subtasks", "mutation " + aliased(8, `approveSubtasks(id: 1, key: "k", proposals: [1]) { task }`), 8008},
		{"project favorites", "mutation " + aliased(8, `setProjectFavorite(project: "gordon", favorite: true) { name }`), 8008},
		{"project archives", "mutation " + aliased(8, `setProjectArchived(project: "gordon", archived: true) { name }`), 8008},
		{"notification lists", aliased(149, `notifications { unread items { id } }`), 8046},
		{"notification marks", "mutation " + aliased(9, `markNotificationsRead(upTo: "1")`), 9000},
		{"rejected subtasks", "mutation " + aliased(8, `rejectSubtasks(id: 1, key: "k", proposals: [1]) { task }`), 8008},
		{"pods", aliased(8, `pods { status }`), 8016},
	}
	for _, c := range cases {
		s := &graphtest.Store{Views: []store.TaskView{taskView(1, store.StatusRunning)}}
		rec := serve(newAPI(s, nil).Handler(), http.MethodPost, PathGraphQL, owner, query(c.query))
		want := fmt.Sprintf("operation has complexity %d, which exceeds the limit of %d", c.complexity, MaxComplexity)
		if got := gqlMessages(t, rec); len(got) != 1 || got[0] != want || len(s.Reads) != 0 || len(s.Commands) != 0 {
			t.Errorf("%s: errors %q with reads %v, want [%q] and no read", c.name, got, s.Reads, want)
		}
	}
}

func TestGraphQLAllowsQueriesUnderTheBound(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{taskView(1, store.StatusRunning)}}
	rec := serve(newAPI(s, nil).Handler(), http.MethodPost, PathGraphQL, owner,
		query(aliased(4, `task(id: 1) { transcript(limit: 1000) { next } }`)))
	if got := gqlMessages(t, rec); len(got) != 0 || s.Reads["TaskTranscript"] != 4 {
		t.Fatalf("errors %q with %d transcript reads, want none and 4 (complexity 4012)", got, s.Reads["TaskTranscript"])
	}
}

func TestGraphQLAllowsABoardWithItsPullRequests(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{taskView(1, store.StatusRunning)}}
	rec := serve(newAPI(s, nil).Handler(), http.MethodPost, PathGraphQL, owner,
		query(`{ board { columns { total } parents { task } pullRequests { task pullRequests { url } } } }`))
	if got := gqlMessages(t, rec); len(got) != 0 || s.Reads["PullRequestsOf"] != 1 {
		t.Fatalf("errors %q with %d pull request reads, want none and 1 (complexity 6009)", got, s.Reads["PullRequestsOf"])
	}
}

// boardPageQuery is the web board page's read (web/src/lib/board.ts's
// BOARD_QUERY), every lane and per-task field included.
const boardPageQuery = `query Board($project: String) { board(project: $project) { project
	columns { status total tasks { ...BoardTask } } needsApproval { total tasks { ...BoardTask } }
	blocked { total tasks { ...BoardTask } } parents { task parent { id title } }
	pullRequests { task pullRequests { repository number url } }
	planning { task planning { state reason requestedAt updatedAt baseRevision } } queueBlockers { task blocker { id title } } }
	projectList { name favorite archived color } }
fragment BoardTask on TaskSummary { id project title status mode agent effort cores memory local manualSteps
	origin archived createdAt updatedAt priority awaitingApproval planAwaitingApproval snoozedUntil
	snoozedUntilUnblocked openBlockers autoMerge tags { name color } }`

func TestGraphQLAllowsTheBoardPagesQuery(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{taskView(1, store.StatusRunning)}}
	rec := serve(newAPI(s, nil).Handler(), http.MethodPost, PathGraphQL, owner, query(boardPageQuery))
	if got := gqlMessages(t, rec); len(got) != 0 || s.Reads["Tasks"] != 1 {
		t.Fatalf("errors %q with %d task reads, want none and 1 (complexity 7715)", got, s.Reads["Tasks"])
	}
}

// gqlMessages decodes a GraphQL answer's error messages.
func gqlMessages(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	var a struct {
		Errors []struct{ Message string } `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
		t.Fatalf("answer %q: %v", rec.Body.String(), err)
	}
	var out []string
	for _, e := range a.Errors {
		out = append(out, e.Message)
	}
	return out
}

func TestStoreFailureIsHiddenAndLogged(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{ReplaceAttr: noTime}))
	s := &graphtest.Store{Err: errors.New(`ERROR: relation "tasks" does not exist`)}
	rec := serve(newAPI(s, log).Handler(), http.MethodPost, PathGraphQL, owner, query("{ projects }"))
	if got := gqlMessages(t, rec); len(got) != 1 || got[0] != ErrUnavailable {
		t.Fatalf("errors %q, want [%q]", got, ErrUnavailable)
	}
	want := `level=WARN msg="graphql request failed" error="input:1:3: projects ERROR: relation \"tasks\" does not exist"` + "\n"
	if logs.String() != want {
		t.Fatalf("log %q, want %q", logs.String(), want)
	}
}

func TestCallerMistakesAreShown(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{taskView(1, store.StatusRunning)}}
	h := newAPI(s, nil).Handler()
	cases := map[string]string{
		`{ task(id: "x") { id } }`:                                                      graph.ErrBadID.Error(),
		`{ task(id: 1) { transcript(limit: 0) { next } } }`:                             graph.ErrBadLimit.Error(),
		`{ task(id: 1) { transcript(limit: 1000000) { next } } }`:                       graph.ErrBadLimit.Error(),
		`{ runEvents(taskUid: "a", limit: 0) { next } }`:                                graph.ErrBadLimit.Error(),
		`{ board(project: "") { project } }`:                                            graph.ErrBadProject.Error(),
		`mutation { startTask(id: 1, key: "a b") { task } }`:                            "key must be 1 to 124 characters of A-Z a-z 0-9 . _ : ~ -",
		`mutation { closeTask(id: 9, key: "k") { task } }`:                              "no such task",
		`mutation { setRelation(id: 1, key: "k", kind: RELATED, other: 9) { task } }`:   "no such other task",
		`mutation { sendMessage(id: 1, key: "k", mode: ASK, text: "") { task } }`:       "bad command: text is required",
		`mutation { createTask(project: "nowhere", key: "k", title: "T") { project } }`: "no such project",
		`mutation { markChatRead(task: 1, upTo: 1) }`:                                   graph.ErrNotChat.Error(),
		`{ nope }`: `Cannot query field "nope" on type "Query".`,
	}
	for q, want := range cases {
		got := gqlMessages(t, serve(h, http.MethodPost, PathGraphQL, owner, query(q)))
		if len(got) != 1 || !strings.Contains(got[0], want) {
			t.Errorf("%s: errors %q, want one containing %q", q, got, want)
		}
	}
}

func noTime(_ []string, a slog.Attr) slog.Attr {
	if a.Key == slog.TimeKey {
		return slog.Attr{}
	}
	return a
}

// testRouting is the default routing configuration with one project,
// gordon.
func testRouting() profile.Config {
	c := profiletest.Defaults()
	c.Projects = []profile.Project{{Name: "gordon", ID: 147}}
	return c
}

// usageReader answers report for every account.
type usageReader struct{ report usage.Report }

func (u usageReader) Read(context.Context, string, string) *usage.Report {
	r := u.report
	return &r
}

func TestGraphQLAnswersTheConfiguredUsage(t *testing.T) {
	u := usageReader{usage.Report{State: usage.Limited, ReadAt: stamp}}
	h := New(Config{Store: &graphtest.Store{}, Owner: owner, Routing: testRouting(), Usage: u}).Handler()
	rec := serve(h, http.MethodPost, PathGraphQL, owner, query("{ accountLimits { credential usage { state } } }"))
	want := `{"data":{"accountLimits":[{"credential":"claude-oauth","usage":{"state":"LIMITED"}},` +
		`{"credential":"codex-oauth","usage":{"state":"LIMITED"}}]}}`
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("answer %d %s, want 200 %s", rec.Code, rec.Body.String(), want)
	}
}
