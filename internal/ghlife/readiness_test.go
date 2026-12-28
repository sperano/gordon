package ghlife

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

const mergeHead = "0123456789abcdef0123456789abcdef01234567"

// mergeGitHub is a fake of the pull request a merge reads and merges.
type mergeGitHub struct {
	*httptest.Server
	mu         sync.Mutex
	state      string
	merged     bool
	head       string
	answer     int    // the merge's status; 0 merges
	answerBody string // its body when it is refused
	limited    bool   // a refusal is a rate limit
	merges     []map[string]string
	closes     []map[string]string // the PATCHes of the pull request
	tokens     []string
}

func newMergeGitHub(t *testing.T) *mergeGitHub {
	g := &mergeGitHub{state: "open", head: mergeHead}
	g.Server = httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(g.Close)
	return g
}

func (g *mergeGitHub) Token(_ context.Context, repo string, perms map[string]string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var parts []string
	for k, v := range perms {
		parts = append(parts, k+"="+v)
	}
	slices.Sort(parts)
	g.tokens = append(g.tokens, repo+":"+strings.Join(parts, ","))
	return "tok", nil
}

func (g *mergeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/repos/sperano/vigie/pulls/4":
		reply(w, map[string]any{"state": g.state, "merged": g.merged, "head": map[string]string{"sha": g.head}})
	case r.Method == http.MethodPatch && r.URL.Path == "/repos/sperano/vigie/pulls/4":
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		g.closes = append(g.closes, body)
		if g.answer != 0 {
			w.WriteHeader(g.answer)
			return
		}
		g.state = body["state"]
		reply(w, map[string]any{"state": g.state})
	case r.Method == http.MethodPut && r.URL.Path == "/repos/sperano/vigie/pulls/4/merge":
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		g.merges = append(g.merges, body)
		if g.answer == 0 {
			g.merged, g.state = true, "closed"
			reply(w, map[string]any{"merged": true})
			return
		}
		if g.limited {
			w.Header().Set("X-RateLimit-Remaining", "0")
		}
		w.WriteHeader(g.answer)
		_, _ = io.WriteString(w, g.answerBody)
	default:
		http.Error(w, "no route", http.StatusNotFound)
	}
}

// taskNotices records the notices the merge asks the task executor for.
type taskNotices struct{ posted []action.Action }

func (v *taskNotices) Execute(_ context.Context, a action.Action) error {
	v.posted = append(v.posted, a)
	return nil
}

func (v *taskNotices) Recover(context.Context, action.Action) (bool, error) { return false, nil }

func mergeExecutor(g *mergeGitHub, v *taskNotices) *Executor {
	ex := &Executor{W: &Writer{App: g, BaseURL: g.URL, HTTP: g.Client()}, Policy: profiletest.Defaults().Policy}
	if v != nil {
		ex.Tasks = v
	}
	return ex
}

func mergeAction() action.Action {
	a := action.New(action.MergePullRequest, action.PullRequest("sperano/vigie", 4), mergeHead)
	a.Detail = "5"
	return a
}

func TestMergePinsTheHead(t *testing.T) {
	g := newMergeGitHub(t)
	ex := mergeExecutor(g, &taskNotices{})
	ex.Policy.Readiness.MergeMethod = "rebase"
	for range 2 {
		if err := ex.Execute(ctx, mergeAction()); err != nil {
			t.Fatal(err)
		}
	}
	want := []map[string]string{{"sha": mergeHead, "merge_method": "rebase"}}
	if len(g.merges) != 1 || !mapsEqual(g.merges[0], want[0]) {
		t.Fatalf("merges %v, want %v once", g.merges, want)
	}
	if !slices.Contains(g.tokens, "vigie:contents=write,pull_requests=write") {
		t.Errorf("tokens %v: the merge needs its own write token", g.tokens)
	}
	if done, err := ex.Recover(ctx, mergeAction()); !done || err != nil {
		t.Errorf("Recover after the merge = %v, %v", done, err)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestMergeLeavesWhatIsNotItsHead(t *testing.T) {
	for name, change := range map[string]func(*mergeGitHub){
		"merged by hand": func(g *mergeGitHub) { g.merged, g.state = true, "closed" },
		"closed":         func(g *mergeGitHub) { g.state = "closed" },
		"pushed since":   func(g *mergeGitHub) { g.head = "fedcba9876543210" },
	} {
		g := newMergeGitHub(t)
		change(g)
		if err := mergeExecutor(g, nil).Execute(ctx, mergeAction()); err != nil || len(g.merges) != 0 {
			t.Errorf("%s: %v, merges %v", name, err, g.merges)
		}
	}
	bad := mergeAction()
	bad.Value = "not-a-sha"
	if err := mergeExecutor(newMergeGitHub(t), nil).Execute(ctx, bad); !outcome.IsPermanent(err) {
		t.Errorf("bad head: %v", err)
	}
}

func TestMergeRefusalIsReported(t *testing.T) {
	g := newMergeGitHub(t)
	g.answer = http.StatusMethodNotAllowed
	g.answerBody = "{\"message\":\"Pull Request is not mergeable\",\n  \"status\":\"405\"}"
	v := &taskNotices{}
	if err := mergeExecutor(g, v).Execute(ctx, mergeAction()); err != nil {
		t.Fatal(err)
	}
	if len(v.posted) != 1 {
		t.Fatalf("notices %+v", v.posted)
	}
	n := v.posted[0]
	msg := "PUT " + g.URL + "/repos/sperano/vigie/pulls/4/merge: HTTP 405 Method Not Allowed: " +
		`{"message":"Pull Request is not mergeable", "status":"405"}`
	want := action.Notice(action.Task(5), notice.MergeRefused,
		notice.Head{Repo: "sperano/vigie", Number: 4, SHA: mergeHead, Extra: msg}.Detail())
	if n.Key != want.Key || n.Value != want.Value || n.Detail != want.Detail || n.Target != want.Target {
		t.Errorf("notice %+v, want %+v", n, want)
	}
	if err := mergeExecutor(g, nil).Execute(ctx, mergeAction()); !outcome.IsPermanent(err) ||
		err.Error() != "permanent: merge refused: no task writer to report it" {
		t.Errorf("refusal without a task writer: %v", err)
	}
	noTask := mergeAction()
	noTask.Detail = ""
	if err := mergeExecutor(g, v).Execute(ctx, noTask); !outcome.IsPermanent(err) {
		t.Errorf("refusal without a task: %v", err)
	}
}

// TestMergeNowPinsTheHeadAndReportsItsRefusal: the owner's merge is the
// same pinned merge, and GitHub's refusal of it is reported as MERGE
// REFUSED, not as an auto merge's.
func TestMergeNowPinsTheHeadAndReportsItsRefusal(t *testing.T) {
	now := func() action.Action {
		a := action.New(action.MergeNow, action.PullRequest("sperano/vigie", 4), mergeHead)
		a.Detail = "5"
		return a
	}
	g := newMergeGitHub(t)
	if err := mergeExecutor(g, &taskNotices{}).Execute(ctx, now()); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"sha": mergeHead, "merge_method": profile.DefaultMergeMethod}
	if len(g.merges) != 1 || !mapsEqual(g.merges[0], want) {
		t.Fatalf("merges %v, want %v once", g.merges, want)
	}
	refused := newMergeGitHub(t)
	refused.answer, refused.answerBody = http.StatusMethodNotAllowed, `{"message":"Pull Request is not mergeable"}`
	v := &taskNotices{}
	if err := mergeExecutor(refused, v).Execute(ctx, now()); err != nil {
		t.Fatal(err)
	}
	msg := "PUT " + refused.URL + "/repos/sperano/vigie/pulls/4/merge: HTTP 405 Method Not Allowed: " +
		`{"message":"Pull Request is not mergeable"}`
	n := action.Notice(action.Task(5), notice.MergeNowRefused,
		notice.Head{Repo: "sperano/vigie", Number: 4, SHA: mergeHead, Extra: msg}.Detail())
	if len(v.posted) != 1 || v.posted[0].Key != n.Key || v.posted[0].Detail != n.Detail {
		t.Errorf("notices %+v, want %+v", v.posted, n)
	}
}

func TestMergeRetriesWhatIsNoRefusal(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		limited bool
	}{{"server error", http.StatusBadGateway, false}, {"rate limit", http.StatusForbidden, true},
		{"not found", http.StatusNotFound, false}}
	for _, c := range cases {
		g := newMergeGitHub(t)
		g.answer, g.limited = c.status, c.limited
		v := &taskNotices{}
		if err := mergeExecutor(g, v).Execute(ctx, mergeAction()); err == nil || len(v.posted) != 0 {
			t.Errorf("%s: %v with notices %v, want the error and no refusal notice", c.name, err, v.posted)
		}
	}
	g := newMergeGitHub(t)
	g.answer = http.StatusConflict
	g.mu.Lock()
	g.head = mergeHead
	g.mu.Unlock()
	// A refusal for a PR merged meanwhile is no refusal.
	g.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			g.mu.Lock()
			g.merged = true
			g.mu.Unlock()
			w.WriteHeader(http.StatusConflict)
			return
		}
		g.serve(w, r)
	})
	v := &taskNotices{}
	if err := mergeExecutor(g, v).Execute(ctx, mergeAction()); err != nil || len(v.posted) != 0 {
		t.Errorf("merged meanwhile: %v, notices %v", err, v.posted)
	}
}

// readsGitHub serves the readiness reads.
func readsGitHub(t *testing.T, pages map[string][]any) (*Reads, *[]string) {
	var seen []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		key := r.URL.Path
		if r.URL.Path == "/graphql" {
			var req struct {
				Variables map[string]any `json:"variables"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			key = fmt.Sprintf("graphql after=%v", req.Variables["after"])
		} else if p := r.URL.Query().Get("page"); p != "" {
			key += "?page=" + p
		}
		seen = append(seen, key)
		answers, ok := pages[key]
		if !ok || len(answers) == 0 {
			http.Error(w, "no "+key, http.StatusNotFound)
			return
		}
		reply(w, answers[0])
	}))
	t.Cleanup(srv.Close)
	g := &mergeGitHub{}
	return &Reads{W: &Writer{App: g, BaseURL: srv.URL, HTTP: srv.Client()}}, &seen
}

func TestReadsCheckRunsEveryPage(t *testing.T) {
	path := "/repos/sperano/vigie/commits/" + mergeHead + "/check-runs"
	first := make([]map[string]any, readPageSize)
	for i := range first {
		first[i] = map[string]any{"id": i + 1, "name": fmt.Sprintf("c%d", i), "status": "queued", "conclusion": nil}
	}
	r, seen := readsGitHub(t, map[string][]any{
		path + "?page=1": {map[string]any{"total_count": readPageSize + 1, "check_runs": first}},
		path + "?page=2": {map[string]any{"total_count": readPageSize + 1, "check_runs": []map[string]any{
			{"id": 900, "name": "check", "status": "completed", "conclusion": "success",
				"started_at": "2026-11-22T10:00:00Z", "completed_at": "2026-11-22T11:00:00Z",
				"html_url": "https://github.com/sperano/vigie/runs/900"}}}},
	})
	runs, err := r.CheckRuns(ctx, "sperano/vigie", mergeHead)
	if err != nil || len(runs) != readPageSize+1 || len(*seen) != 2 {
		t.Fatalf("%d runs over %v, %v", len(runs), *seen, err)
	}
	last := runs[len(runs)-1]
	want := event.CheckRun{ID: 900, Name: "check", Status: "completed", Conclusion: "success",
		StartedAt: time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC), CompletedAt: time.Date(2026, 11, 22, 11, 0, 0, 0, time.UTC),
		URL: "https://github.com/sperano/vigie/runs/900"}
	if last != want || runs[0].Conclusion != "" {
		t.Errorf("runs %+v ... %+v", runs[0], last)
	}
	if _, err := r.CheckRuns(ctx, "sperano/vigie", "../x"); !outcome.IsPermanent(err) {
		t.Errorf("bad SHA: %v", err)
	}
	if _, err := r.CheckRuns(ctx, "../vigie", mergeHead); !outcome.IsPermanent(err) {
		t.Errorf("bad repository: %v", err)
	}
}

func TestReadsCommittedAndThreads(t *testing.T) {
	r, seen := readsGitHub(t, map[string][]any{
		"/repos/sperano/vigie/commits/" + mergeHead: {map[string]any{"commit": map[string]any{
			"committer": map[string]any{"date": "2026-11-22T10:30:00Z"}}}},
		"graphql after=<nil>": {threadsPage(true, "c1", map[string]any{"isResolved": false,
			"comments": map[string]any{"nodes": []any{map[string]any{"body": "bug", "url": "u1", "author": map[string]any{"login": "gordon-cole-ai"}}}}},
			map[string]any{"isResolved": true, "comments": map[string]any{"nodes": []any{}}})},
		"graphql after=c1": {threadsPage(false, "", map[string]any{"isResolved": true,
			"comments": map[string]any{"nodes": []any{map[string]any{"body": "ok", "url": "u2", "author": nil}}}})},
	})
	at, err := r.Committed(ctx, "sperano/vigie", mergeHead)
	if err != nil || !at.Equal(time.Date(2026, 11, 22, 10, 30, 0, 0, time.UTC)) {
		t.Errorf("Committed = %v, %v", at, err)
	}
	threads, err := r.ReviewThreads(ctx, "sperano/vigie", 4)
	want := []event.ReviewThread{{Author: "gordon-cole-ai", Body: "bug", URL: "u1"}, {Resolved: true, Body: "ok", URL: "u2"}}
	if err != nil || !slices.Equal(threads, want) {
		t.Errorf("ReviewThreads = %+v, %v; want %+v", threads, err, want)
	}
	if !slices.Contains(*seen, "graphql after=c1") {
		t.Errorf("second page not read: %v", *seen)
	}
	noCursor, _ := readsGitHub(t, map[string][]any{"graphql after=<nil>": {threadsPage(true, "")}})
	if _, err := noCursor.ReviewThreads(ctx, "sperano/vigie", 4); err == nil {
		t.Error("a next page without a cursor was accepted")
	}
}

func threadsPage(next bool, cursor string, nodes ...any) map[string]any {
	if nodes == nil {
		nodes = []any{}
	}
	return map[string]any{"data": map[string]any{"repository": map[string]any{"pullRequest": map[string]any{
		"reviewThreads": map[string]any{"nodes": nodes, "pageInfo": map[string]any{"hasNextPage": next, "endCursor": cursor}}}}}}
}

func TestReadinessReconcilerQueuesCandidates(t *testing.T) {
	cfg := profiletest.Defaults()
	draft := agentPR(5, "sperano", "kelos/task-6")
	draft.Draft = true
	lister := &fakeLister{open: map[string][]upstream.ListedPR{
		"sperano/vigie": {agentPR(4, "sperano", "kelos/task-5"), draft, agentPR(6, "renovate[bot]", "kelos/task-7"),
			agentPR(7, "sperano", "feature/x")},
		"sperano/hollingsworth": {agentPR(8, "sperano", "kelos/task-9")},
	}}
	holl := &lister.open["sperano/hollingsworth"][0]
	holl.Repository, holl.HeadRepo = "sperano/hollingsworth", "sperano/hollingsworth"
	in := &fakeInbox{}
	m := metrics.New()
	at := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	rr := &ReadinessReconciler{GitHub: lister, Inbox: in, Config: cfg,
		Interval: time.Minute, Now: func() time.Time { return at }, Metrics: m, Log: slog.New(slog.DiscardHandler)}
	if err := rr.Once(ctx); err != nil {
		t.Fatal(err)
	}
	// portal shares hollingsworth's repository: it is listed once.
	window := at.Unix() / 60
	want := []string{fmt.Sprintf("github/delivery/gordon-readiness/sperano/hollingsworth/8/abc12345/%d", window),
		fmt.Sprintf("github/delivery/gordon-readiness/sperano/vigie/4/abc12345/%d", window)}
	var got []string
	var vigiePR store.Delivery
	for _, d := range in.stored {
		got = append(got, d.DeliveryKey)
		if strings.Contains(d.DeliveryKey, "/sperano/vigie/") {
			vigiePR = d
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("queued %v, want %v", got, want)
	}
	ev, err := event.Parse(event.Delivery{Source: vigiePR.Source, Headers: vigiePR.Headers, Body: vigiePR.Body})
	if err != nil || ev.Action != event.ActionReadiness || !ev.GitHub.Synthetic || ev.GitHub.PullRequest.Number != 4 ||
		ev.GitHub.PullRequest.HeadSHA != "abc12345" {
		t.Errorf("delivery %+v, %v", ev, err)
	}
	if n := testutil.ToFloat64(m.ReadinessReconcileQueued); n != float64(len(want)) {
		t.Errorf("queued metric %v", n)
	}
	// The same window queues nothing new; the next one does.
	if err := rr.Once(ctx); err != nil || len(in.stored) != len(want) {
		t.Errorf("same window: %v, %d stored", err, len(in.stored))
	}
	at = at.Add(time.Minute)
	if err := rr.Once(ctx); err != nil || len(in.stored) != 2*len(want) {
		t.Errorf("next window: %v, %d stored", err, len(in.stored))
	}
}

func TestReadinessReconcilerKeepsGoing(t *testing.T) {
	cfg := profiletest.Defaults()
	lister := &fakeLister{fail: "sperano/vigie", open: map[string][]upstream.ListedPR{
		"sperano/lucarne": {agentPR(4, "sperano", "kelos/task-5")},
	}}
	lister.open["sperano/lucarne"][0].Repository, lister.open["sperano/lucarne"][0].HeadRepo = "sperano/lucarne", "sperano/lucarne"
	in := &fakeInbox{}
	rr := &ReadinessReconciler{GitHub: lister, Inbox: in, Config: cfg,
		Interval: time.Minute, Metrics: metrics.New(), Log: slog.New(slog.DiscardHandler)}
	err := rr.Once(ctx)
	if err == nil || !strings.Contains(err.Error(), "sperano/vigie") || len(in.stored) != 1 ||
		!strings.Contains(in.stored[0].DeliveryKey, "sperano/lucarne/4/") {
		t.Errorf("err %v, stored %+v: want vigie's failure reported and lucarne still queued", err, in.stored)
	}
	if errors.Is(err, context.Canceled) {
		t.Error("unexpected cancellation")
	}
}

// TestReadsParents: a commit's parents in order, first parent first; a
// bad SHA is refused for good.
func TestReadsParents(t *testing.T) {
	r, _ := readsGitHub(t, map[string][]any{"/repos/sperano/vigie/commits/" + mergeHead: {map[string]any{
		"parents": []any{map[string]any{"sha": "aaaa"}, map[string]any{"sha": "bbbb"}}}}})
	got, err := r.Parents(ctx, "sperano/vigie", mergeHead)
	if err != nil || !slices.Equal(got, []string{"aaaa", "bbbb"}) {
		t.Errorf("Parents = %v, %v", got, err)
	}
	if _, err := r.Parents(ctx, "sperano/vigie", "../x"); !outcome.IsPermanent(err) {
		t.Errorf("bad SHA: %v", err)
	}
}
