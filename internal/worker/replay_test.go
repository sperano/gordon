package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/auth"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/intake"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/tasklabel"
	"github.com/sperano/gordon/internal/upstream"
)

const replaySlots = 8

// TestReplayThroughTheService replays every fixture through the
// receiver, the store and the worker, with the fixture's fresh state
// behind fake readers and its ledger seeded in the database: the recorded
// decision must be the fixture's, exactly, as the in-memory router test
// requires. Refusals the receiver answers itself (signatures, a stored
// redelivery) are checked at the receiver, with nothing stored.
func TestReplayThroughTheService(t *testing.T) {
	fixtures, err := replay.Load("../replay/testdata")
	if err != nil {
		t.Fatal(err)
	}
	storetest.AdminURL(t)
	for _, f := range fixtures {
		t.Run(f.Name, func(t *testing.T) { replayFixture(t, f) })
	}
}

func replayFixture(t *testing.T, f replay.Fixture) {
	r := f.Router()
	e := newBareEnv(t)
	e.proc.Router = r
	e.proc.State.Config, e.proc.State.Builds = r.Config, r.Builds
	// A start reads its project's default agent: the fixtures configure
	// none, as the empty project_settings table holds none.
	e.proc.State.Defaults = e.store
	if f.State.Task != nil {
		e.tasks.tasks[f.State.Task.ID] = *f.State.Task
		e.tasks.comments[f.State.Task.ID] = f.State.Comments
	}
	for _, sub := range f.State.Subtasks {
		e.tasks.tasks[sub.ID] = sub
	}
	// The reader fetches a task's parents (auto-assign, a complete
	// chain's close) as it does its subtasks: by id.
	for _, parent := range f.State.Parents {
		e.tasks.tasks[parent.ID] = parent
	}
	if pr := f.State.PullRequest; pr != nil {
		e.prs.prs[fmt.Sprintf("%s#%d", pr.Repository, pr.Number)] = *pr
		if h := f.State.History; h != nil {
			e.prs.history[fmt.Sprintf("%s#%d", pr.Repository, pr.Number)] = *h
		}
	}
	serveReadiness(e, f.State.Readiness)
	serveLinkedTask(e, f.State.PRTask)
	e.branches.head = f.State.PushHead
	e.changes.changes = f.State.PushChanges
	seedLedger(t, e, f.Ledger, fixtureProject(r, f))
	seedLinkedRow(t, e, f.State.PRTask)
	if tk := f.State.Task; tk != nil {
		seedLinkedRow(t, e, &route.PRTask{Ref: run.GordonRef(tk.GordonID), ID: tk.ID})
	}
	for _, rd := range f.State.Readiness {
		seedLinkedRow(t, e, &route.PRTask{Ref: run.GordonRef(rd.Task.GordonID), ID: rd.Task.ID})
	}
	if !deliver(t, e, f, r.Keys) {
		return
	}
	e.tick(t)
	exp := f.Expect
	// A retry of the decision or of any one family retries the whole item
	// (needsRetry): nothing is recorded, so there is no decision to
	// compare; the router-level replay test checks the families.
	if exp.Outcome == route.Retry || slices.ContainsFunc(exp.Families, func(fd route.FamilyDecision) bool {
		return fd.Outcome == route.Retry
	}) {
		if n := e.count(t, `SELECT count(*) FROM inbox WHERE state = 'pending' AND last_error LIKE 'state-unavailable%'`); n != 1 {
			t.Fatal("retry fixture not queued for a retry")
		}
		if n := e.count(t, `SELECT count(*) FROM decisions d JOIN inbox i ON i.id = d.inbox_id
			WHERE i.delivery_key NOT LIKE 'seed/%'`); n != 0 {
			t.Fatalf("retry fixture recorded %d decisions, want none", n)
		}
		if n := e.count(t, `SELECT count(*) FROM actions`); n != 0 {
			t.Fatalf("retry fixture queued %d actions, want none", n)
		}
		return
	}
	var raw []byte
	storetest.QueryRow(t, e.dbURL, `SELECT decision FROM decisions d JOIN inbox i ON i.id = d.inbox_id
		WHERE i.delivery_key NOT LIKE 'seed/%'`, nil, &raw)
	var got route.Decision
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	// The store queues no status projection any more: Gordon's status is
	// its own, never written back to Vikunja.
	if n := e.count(t, `SELECT count(*) FROM actions WHERE kind = $1`, string(action.ProjectStatus)); n != 0 {
		t.Fatalf("decision queued %d project-status actions, want none", n)
	}
	want, _ := json.Marshal(exp)
	have, _ := json.Marshal(got)
	if !bytes.Equal(want, have) {
		t.Fatalf("recorded decision\n%s\nwant\n%s", have, want)
	}
}

// fixtureProject is the configured project of the fixture's fresh task,
// "" for none: the project its seeded task row carries.
func fixtureProject(r route.Router, f replay.Fixture) string {
	if f.State.Task == nil {
		return ""
	}
	p, _ := r.Config.Project(f.State.Task.ProjectID)
	return p.Name
}

// serveLinkedTask puts the fixture's linked task behind the readers: its
// row's agent and fix-suggestions flag and its project's default agent,
// and its Vikunja labels unless the fixture's fresh task is that task.
func serveLinkedTask(e *env, lt *route.PRTask) {
	if lt == nil {
		return
	}
	linked(e)[lt.ID] = *lt
	if _, ok := e.tasks.tasks[lt.ID]; lt.ID != 0 && !ok {
		e.tasks.tasks[lt.ID] = event.Task{ID: lt.ID, Labels: lt.Labels}
	}
}

// linked is the env's fixture linked tasks, set up on first use.
func linked(e *env) fixtureLinked {
	f, ok := e.proc.State.Linked.(fixtureLinked)
	if !ok {
		f = fixtureLinked{}
		e.proc.State.Linked = f
	}
	return f
}

// fixtureLinked serves a fixture's linked tasks, by task id: one the
// fixture lists with an id has a row, in the project asked about.
type fixtureLinked map[int64]route.PRTask

func (f fixtureLinked) LinkedTask(_ context.Context, id int64, project string) (store.LinkedTask, error) {
	t := f[id]
	lt := store.LinkedTask{Agent: t.Agent, DefaultAgent: t.DefaultAgent, FixSuggestions: t.FixSuggestions}
	if t.ID != 0 {
		lt.Project = project
	}
	return lt, nil
}

// serveReadiness puts the fixture's readiness state behind the readers.
func serveReadiness(e *env, rds []route.Readiness) {
	if len(rds) == 0 {
		return
	}
	fr := &fixtureReadiness{byHead: map[string]route.Readiness{}}
	for _, rd := range rds {
		pr := rd.PullRequest
		key := fmt.Sprintf("%s#%d", pr.Repository, pr.Number)
		e.prs.prs[key] = pr
		e.prs.history[key] = route.PRHistory{Reviews: rd.Reviews, Comments: rd.Comments}
		e.tasks.tasks[rd.Task.ID] = rd.Task
		e.tasks.comments[rd.Task.ID] = rd.TaskComments
		linked(e)[rd.Task.ID] = route.PRTask{Ref: run.GordonRef(rd.Task.GordonID), ID: rd.Task.ID, FixSuggestions: rd.FixSuggestions}
		fr.byHead[pr.Repository+"@"+pr.HeadSHA] = rd
		fr.open = append(fr.open, upstream.ListedPR{PullRequest: pr})
		fr.now = rd.ReadAt
	}
	e.proc.State.Readiness = Readiness{GitHub: fr, Kelos: fr, Ntfy: fr, Open: fr, Now: func() time.Time { return fr.now }}
}

// fixtureReadiness serves a fixture's readiness state.
type fixtureReadiness struct {
	byHead map[string]route.Readiness
	open   []upstream.ListedPR
	now    time.Time
}

func (f *fixtureReadiness) CheckRuns(_ context.Context, repo, sha string) ([]event.CheckRun, error) {
	return f.byHead[repo+"@"+sha].CheckRuns, nil
}

func (f *fixtureReadiness) Committed(_ context.Context, repo, sha string) (time.Time, error) {
	return f.byHead[repo+"@"+sha].HeadCommitted, nil
}

func (f *fixtureReadiness) ReviewThreads(_ context.Context, repo string, n int) ([]event.ReviewThread, error) {
	for _, rd := range f.byHead {
		if rd.PullRequest.Repository == repo && rd.PullRequest.Number == n {
			return rd.Threads, nil
		}
	}
	return nil, nil
}

// Tasks serves every fixture Task for the new-key Workspace selector,
// none for the others: the union is the fixture's list.
func (f *fixtureReadiness) Tasks(_ context.Context, selector string) ([]route.KelosTask, error) {
	if !strings.HasPrefix(selector, tasklabel.Name(tasklabel.Workspace)+" in ") {
		return nil, nil
	}
	var out []route.KelosTask
	for _, rd := range f.byHead {
		out = append(out, rd.Tasks...)
	}
	return out, nil
}

func (f *fixtureReadiness) NtfyDelivered(_ context.Context, id int64, sha string) (bool, error) {
	for _, rd := range f.byHead {
		if rd.Task.ID == id && rd.PullRequest.HeadSHA == sha {
			return rd.NtfyDelivered, nil
		}
	}
	return false, nil
}

func (f *fixtureReadiness) OpenPullRequests(context.Context, string) ([]upstream.ListedPR, error) {
	return f.open, nil
}

// deliver stores the fixture's delivery: through the receiver, or, for
// one that never passes it (replay.Fixture.Authenticated: a command, or
// a synthetic delivery the worker queues itself), as Gordon stores it,
// without the receiver's signature. False when the receiver's answer
// ends the fixture.
func deliver(t *testing.T, e *env, f replay.Fixture, keys auth.Keys) bool {
	t.Helper()
	d, err := f.Build()
	if err != nil {
		t.Fatal(err)
	}
	if f.Authenticated() {
		return !refusedAsStored(t, f.Expect, enqueueAuthenticated(t, e, d))
	}
	return !answeredByReceiver(t, e, f.Expect, post(t, e, keys, d))
}

// enqueueAuthenticated stores a delivery the receiver never sees as
// Gordon queues it (store.GitHubSynthetic's keys, a command's), its
// signature header, if any, dropped; it returns the rows stored, 0 for a
// delivery key the inbox already holds.
func enqueueAuthenticated(t *testing.T, e *env, d event.Delivery) int {
	t.Helper()
	sig, _ := auth.Header(d.Source)
	headers := map[string]string{}
	for k, v := range d.Headers {
		if sig == "" || k != sig {
			headers[k] = v
		}
	}
	ev, err := event.Parse(event.Delivery{Source: d.Source, Headers: headers, Body: d.Body})
	if err != nil {
		t.Fatal(err)
	}
	sd := store.Delivery{Source: d.Source, DeliveryKey: ev.DeliveryKey, RequestKey: ev.RequestKey, Kind: ev.Kind,
		Scope: ev.Scope(), Headers: headers, Body: d.Body}
	n, err := e.store.Enqueue(context.Background(), []store.Delivery{sd})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// refusedAsStored checks the inbox's answer to a delivery Gordon queues
// itself; true when the fixture ends there: a redelivery of a stored
// key, which the inbox refuses before any routing.
func refusedAsStored(t *testing.T, exp route.Decision, stored int) bool {
	t.Helper()
	redelivery := exp.Outcome == route.Duplicate && exp.Reason == route.ReasonRedelivery
	switch {
	case redelivery && stored != 0:
		t.Fatalf("redelivery stored %d rows, want none", stored)
	case !redelivery && stored != 1:
		t.Fatalf("delivery stored %d rows, want 1", stored)
	}
	return redelivery
}

// answeredByReceiver checks the receiver's answer; true when the fixture
// ends there (a refusal, a stored redelivery, an unrouted event).
func answeredByReceiver(t *testing.T, e *env, exp route.Decision, status int) bool {
	t.Helper()
	switch {
	case exp.Outcome == route.Reject && exp.Status != 0:
		if status != exp.Status {
			t.Fatalf("receiver answered %d, want %d", status, exp.Status)
		}
		e.assertStored(t, 0)
		return true
	case exp.Outcome == route.Duplicate && exp.Reason == route.ReasonRedelivery:
		if status != http.StatusOK {
			t.Fatalf("receiver answered %d to a stored redelivery, want 200", status)
		}
		return true
	case exp.Outcome == route.Ignore && exp.Reason == route.ReasonUnsupported:
		if status != http.StatusAccepted {
			t.Fatalf("receiver answered %d, want 202", status)
		}
		e.assertStored(t, 0)
		return true
	}
	if status != http.StatusAccepted {
		t.Fatalf("receiver answered %d, want 202", status)
	}
	return false
}

// post sends the delivery through a receiver on the env's store.
func post(t *testing.T, e *env, keys auth.Keys, d event.Delivery) int {
	t.Helper()
	rc := &intake.Receiver{Inbox: e.store, Keys: func() auth.Keys { return keys }, Slots: intake.NewSlots(replaySlots),
		Metrics: metrics.New(), Log: logging.New(io.Discard, slog.LevelInfo), Deadline: time.Minute}
	mux := http.NewServeMux()
	mux.Handle(intake.Path, rc)
	req := httptest.NewRequest(http.MethodPost, "/webhook/"+string(d.Source), bytes.NewReader(d.Body))
	for k, v := range d.Headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Code
}

func (e *env) assertStored(t *testing.T, want int) {
	t.Helper()
	if n := e.count(t, `SELECT count(*) FROM inbox WHERE delivery_key NOT LIKE 'seed/%' AND delivery_key NOT IN ('gordon/image-builds', 'gordon/global-session', 'gordon/web-push')`); n != want {
		t.Fatalf("%d deliveries stored, want %d", n, want)
	}
}

// seedLedger writes the fixture's ledger: decided deliveries, handled
// requests and runs (attached to one seed delivery), and task rows.
func seedLedger(t *testing.T, e *env, l replay.Ledger, project string) {
	t.Helper()
	storetest.Exec(t, e.dbURL, `INSERT INTO inbox (source, delivery_key, state) VALUES ('vikunja', 'seed/ledger', 'done')`)
	for _, k := range l.Deliveries {
		storetest.Exec(t, e.dbURL, `INSERT INTO inbox (source, delivery_key, state) VALUES ('vikunja', $1, 'done')`, k)
	}
	seed := `(SELECT id FROM inbox WHERE delivery_key = 'seed/ledger')`
	for _, k := range l.Requests {
		storetest.Exec(t, e.dbURL, `INSERT INTO requests (request_key, inbox_id, outcome, executed)
			VALUES ($1, `+seed+`, 'dispatch', false)`, k)
	}
	for _, r := range l.Runs {
		state, family := "finished", string(r.Family)
		if r.Active {
			state = "active"
		}
		if family == "" {
			family = "seed"
		}
		identity, _ := json.Marshal(map[string]any{"family": family, "task_id": r.TaskID}) //nolint:errcheck // plain map
		storetest.Exec(t, e.dbURL, `INSERT INTO runs (name, family, inbox_id, identity, profile, state, task_exists)
			VALUES ($1, $2, `+seed+`, $3, '{}', $4, $5)`, r.Name, family, identity, state, r.Exists)
	}
	// A task row the fixture lists takes its id.
	for _, r := range l.Tasks {
		storetest.Exec(t, e.dbURL, `INSERT INTO tasks (id, task_key, project, title, status, mode)
			OVERRIDING SYSTEM VALUE VALUES ($1, $1::bigint + $4::bigint, $2, '', $3, 'do')`,
			r.TaskID, project, r.Status, storetest.StaleTaskKeyOffset)
	}
}

// seedLinkedRow gives the task an agent branch names (lt's ref, by
// Gordon id) its row unless the ledger seeded it: the reader reads the
// branch's task through the store.
func seedLinkedRow(t *testing.T, e *env, lt *route.PRTask) {
	t.Helper()
	if lt == nil || lt.Ref.ID == 0 || lt.ID == 0 {
		return
	}
	storetest.Exec(t, e.dbURL, `INSERT INTO tasks (id, task_key, project, title, status, mode)
		OVERRIDING SYSTEM VALUE VALUES ($1, $1::bigint + $2::bigint, '', '', 'backlog', 'do') ON CONFLICT DO NOTHING`,
		lt.Ref.ID, storetest.StaleTaskKeyOffset)
}
