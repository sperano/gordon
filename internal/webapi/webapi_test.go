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
	// 800 (its readyToMergePullRequests 200 more), 3600 (its pullRequests 1800,
	// queueBlockers 200 or planning 400 more), the limit (500 by default) and
	// 100, cost 200 (streams and
	// usage), projectSettings 3, apiTokens 100, notifications 50 and pods 1000 (a pod and its run each); a mutation counts
	// graph.CommandCost; newTaskOptions adds a settings row per project (1
	// here), parseQuickAdd also the relations a line may set, agentSubtasks
	// three rows per proposal it can hold, ownProposal three. Alias counts
	// are the fewest that still exceed MaxComplexity (6600): each case's
	// per-alias weight is unaffected by that bound, only how many aliases
	// it takes to cross it.
	cases := []struct {
		name, query string
		complexity  int
	}{
		{"full transcripts", aliased(7, `task(id: 1) { transcript(limit: 1000) { next } }`), 7021},
		{"default transcripts", aliased(33, `task(id: 1) { transcript { next } }`), 6699},
		{"boards", aliased(2, `board { columns { total } }`), 7206},
		{"board pull requests", aliased(2, `board { pullRequests { task } }`), 10806},
		{"board queue blockers", aliased(2, `board { queueBlockers { task } }`), 7606},
		{"board planning", aliased(2, `board { planning { task } }`), 8006},
		{"inboxes", aliased(9, `inbox { review { id } }`), 7227},
		{"ready pull requests", aliased(7, `inbox { readyToMergePullRequests { task } }`), 7021},
		{"full run event pages", aliased(7, `runEvents(taskUid: "a", limit: 1000) { next }`), 7014},
		{"default run event pages", aliased(14, `runEvents(taskUid: "a") { next }`), 7028},
		{"run streams", aliased(65, `task(id: 1) { runStreams { taskUid } }`), 6695},
		{"costs", aliased(33, `task(id: 1) { cost { status } }`), 6699},
		{"start commands", "mutation " + aliased(7, `startTask(id: 1, key: "k") { task }`), 7007},
		{"close commands", "mutation " + aliased(7, `closeTask(id: 1, key: "k") { task }`), 7007},
		{"cancel commands", "mutation " + aliased(7, `cancelTask(id: 1, key: "k") { task }`), 7007},
		{"re-reviews", "mutation " + aliased(7, `rereview(id: 1, key: "k") { task }`), 7007},
		{"merges when green", "mutation " + aliased(7, `mergeWhenGreen(id: 1, key: "k") { task }`), 7007},
		{"cancelled merges when green", "mutation " + aliased(7, `cancelMergeWhenGreen(id: 1, key: "k") { task }`), 7007},
		{"merges", "mutation " + aliased(7, `mergePullRequest(id: 1, key: "k") { task }`), 7007},
		{"relations", "mutation " + aliased(7, `setRelation(id: 1, key: "k", kind: RELATED, other: 2) { task }`), 7007},
		{"post-merge steps", "mutation " + aliased(7, `runSteps(id: 1, key: "k") { task }`), 7007},
		{"retracts", "mutation " + aliased(7, `retract(id: 1, key: "k") { task }`), 7007},
		{"messages", "mutation " + aliased(7, `sendMessage(id: 1, key: "k", mode: ASK, text: "x") { task }`), 7007},
		{"created tasks", "mutation " + aliased(7, `createTask(project: "gordon", key: "k", title: "T") { project }`), 7007},
		{"settings pages", aliased(826, `projectSettings { project repository workspace projects }`), 6608},
		{"token lists", aliased(65, `apiTokens { enabled }`), 6630},
		{"settings writes", "mutation " + aliased(7, `updateProjectSettings(project: "gordon", settings: {defaultAgent: "a", defaultMode: DO, reviewers: [], concurrencySlots: 0, fixSuggestions: true}) { project }`), 7007},
		{"onboardings", "mutation " + aliased(7, `onboardProject(key: "k", project: {name: "courge"}) { project }`), 7007},
		{"token mints", "mutation " + aliased(7, `mintApiToken(name: "laptop") { secret }`), 7007},
		{"token revocations", "mutation " + aliased(7, `revokeApiToken(id: 1) { id }`), 7007},
		// Aliased modes inside keep the query under MaxQueryBytes.
		{"new task options", aliased(301, `newTaskOptions{a:modes b:modes c:modes d:modes e:modes f:modes g:modes h:modes i:modes j:modes k:modes l:modes m:modes n:modes o:modes p:modes q:modes r:modes s:modes t:modes}`), 6622},
		{"quick adds", aliased(348, `parseQuickAdd(line: "T") { ok }`), 6612},
		{"agent subtasks", aliased(87, `task(id: 1) { agentSubtasks { proposals { id } } }`), 6612},
		{"own proposals", aliased(1101, `task(id: 1) { ownProposal { id } }`), 6606},
		{"approved subtasks", "mutation " + aliased(7, `approveSubtasks(id: 1, key: "k", proposals: [1]) { task }`), 7007},
		{"project favorites", "mutation " + aliased(7, `setProjectFavorite(project: "gordon", favorite: true) { name }`), 7007},
		{"project archives", "mutation " + aliased(7, `setProjectArchived(project: "gordon", archived: true) { name }`), 7007},
		{"notification lists", aliased(123, `notifications { unread items { id } }`), 6642},
		{"notification marks", "mutation " + aliased(7, `markNotificationsRead(upTo: "1")`), 7000},
		{"rejected subtasks", "mutation " + aliased(7, `rejectSubtasks(id: 1, key: "k", proposals: [1]) { task }`), 7007},
		{"pods", aliased(7, `pods { status }`), 7014},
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
		t.Fatalf("errors %q with %d pull request reads, want none and 1 (complexity 5409)", got, s.Reads["PullRequestsOf"])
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
