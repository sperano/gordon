package worker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/upstream"
)

var ctx = context.Background()

const (
	testTTL         = time.Minute
	testMaxAttempts = 3
	testConcurrency = 4
)

var testBackoff = outcome.Backoff{Base: time.Second, Max: time.Minute}

// fakeTasks serves tasks by id; a missing id answers not found,
// and down answers like an outage.
type fakeTasks struct {
	mu       sync.Mutex
	tasks    map[int64]event.Task
	comments map[int64][]event.TaskComment
	down     bool
	reads    int
}

func (f *fakeTasks) TaskComments(_ context.Context, id int64) ([]event.TaskComment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	if f.down {
		return nil, &upstream.Error{Provider: upstream.ProviderTask, Class: upstream.Unavailable, Status: 503}
	}
	return f.comments[id], nil
}

func (f *fakeTasks) Task(_ context.Context, id int64) (event.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	if f.down {
		return event.Task{}, &upstream.Error{Provider: upstream.ProviderTask, Class: upstream.Unavailable, Status: 503}
	}
	t, ok := f.tasks[id]
	if !ok {
		return event.Task{}, &upstream.Error{Provider: upstream.ProviderTask, Class: upstream.NotFound, Status: 404}
	}
	return t, nil
}

// fakePRs serves pull requests by repo#number.
type fakePRs struct {
	mu      sync.Mutex
	prs     map[string]event.PullRequest
	history map[string]route.PRHistory
	reads   int
}

// History serves the recorded history of repo#number, empty without one.
func (f *fakePRs) History(_ context.Context, repo string, n int) ([]event.Review, []event.IssueComment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.history[fmt.Sprintf("%s#%d", repo, n)]
	return h.Reviews, h.Comments, nil
}

func (f *fakePRs) PullRequest(_ context.Context, repo string, n int, _ bool) (event.PullRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	pr, ok := f.prs[fmt.Sprintf("%s#%d", repo, n)]
	if !ok {
		return event.PullRequest{}, &upstream.Error{Provider: upstream.ProviderGitHub, Class: upstream.NotFound, Status: 404}
	}
	return pr, nil
}

// fakeBranches serves one branch head for every catch-up read and records
// each read as repo:branch:base; no head answers like an outage.
type fakeBranches struct {
	mu    sync.Mutex
	head  *route.PushHead
	reads []string
}

func (f *fakeBranches) BranchSince(_ context.Context, repo, branch, base string) (string, []string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads = append(f.reads, repo+":"+branch+":"+base)
	if f.head == nil {
		return "", nil, false, &upstream.Error{Provider: upstream.ProviderGitHub, Class: upstream.Unavailable, Status: 503}
	}
	return f.head.SHA, f.head.Files, f.head.Truncated, nil
}

// fakeChanges serves a push's net change: changes' files, or an error
// carrying its Unknown text; nil fails as unavailable.
type fakeChanges struct {
	mu      sync.Mutex
	changes *route.PushChanges
	reads   []string
}

func (f *fakeChanges) NetChanges(_ context.Context, repo, base, head string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads = append(f.reads, repo+":"+base+"..."+head)
	switch {
	case f.changes == nil:
		return nil, &upstream.Error{Provider: upstream.ProviderGitHub, Class: upstream.Unavailable, Status: 503}
	case f.changes.Unknown != "":
		return nil, errors.New(f.changes.Unknown)
	}
	return f.changes.Files, nil
}

type env struct {
	store    *store.Store
	dbURL    string
	tasks    *fakeTasks
	prs      *fakePRs
	branches *fakeBranches
	changes  *fakeChanges
	proc     *Processor
	logs     *bytes.Buffer
	metric   *metrics.Metrics
}

// newEnv is newBareEnv with implementBody's task row queued
// (queueImplement): the start of eligible() waits there.
func newEnv(t *testing.T) *env {
	t.Helper()
	e := newBareEnv(t)
	queueImplement(t, e.dbURL)
	return e
}

// newBareEnv is a worker over a fresh database with no task row.
func newBareEnv(t *testing.T) *env {
	t.Helper()
	s, dbURL := storetest.Open(t)
	logs := &bytes.Buffer{}
	m := metrics.New()
	tasks, prs := &fakeTasks{tasks: map[int64]event.Task{}, comments: map[int64][]event.TaskComment{}}, &fakePRs{prs: map[string]event.PullRequest{},
		history: map[string]route.PRHistory{}}
	branches, changes := &fakeBranches{}, &fakeChanges{}
	cfg := profiletest.Defaults()
	proc := &Processor{
		Store: s, Router: route.Router{Config: cfg},
		State: StateReader{Config: cfg, Tasks: tasks, Thread: tasks, PRs: prs, History: prs, Branches: branches, Linked: s,
			Changes: changes, Defaults: s, Subtasks: s},
		Owner: "test-worker", Concurrency: testConcurrency, LeaseTTL: testTTL, MaxAttempts: testMaxAttempts,
		Backoff: testBackoff, Projects: &Limiter{}, DeferDelay: time.Second,
		Metrics: m, Log: logging.New(logs, slog.LevelDebug),
	}
	return &env{store: s, dbURL: dbURL, tasks: tasks, prs: prs, branches: branches, changes: changes, proc: proc, logs: logs, metric: m}
}

// storedDelivery is a stored delivery of body as the receiver would keep it.
func storedDelivery(t *testing.T, source event.Source, headers map[string]string, body string) store.Delivery {
	t.Helper()
	d := event.Delivery{Source: source, Headers: headers, Body: []byte(body)}
	ev, err := event.Parse(d)
	if err != nil {
		t.Fatalf("test delivery does not parse: %v", err)
	}
	return store.Delivery{Source: source, DeliveryKey: ev.DeliveryKey, RequestKey: ev.RequestKey,
		Kind: ev.Kind, Scope: ev.Scope(), Headers: headers, Body: []byte(body)}
}

func (e *env) accept(t *testing.T, d store.Delivery) int64 {
	t.Helper()
	id, dup, err := e.store.Accept(ctx, d)
	if err != nil || dup {
		t.Fatalf("Accept = %v, %v", dup, err)
	}
	return id
}

func (e *env) tick(t *testing.T) int {
	t.Helper()
	n, err := e.proc.Tick(ctx, ctx)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// due makes every queued row due now, standing in for the backoff passing.
func (e *env) due(t *testing.T) {
	t.Helper()
	storetest.Exec(t, e.dbURL, `UPDATE inbox SET next_attempt_at = now()`)
	storetest.Exec(t, e.dbURL, `UPDATE actions SET next_attempt_at = now()`)
}

func (e *env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	storetest.QueryRow(t, e.dbURL, sql, args, &n)
	return n
}

func (e *env) inboxRow(t *testing.T, id int64) (state string, attempts int, lastErr string) {
	t.Helper()
	storetest.QueryRow(t, e.dbURL, `SELECT state, attempts, last_error FROM inbox WHERE id = $1`, []any{id},
		&state, &attempts, &lastErr)
	return state, attempts, lastErr
}
